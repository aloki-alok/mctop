package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/aloki-alok/mctop/internal/eval"
	"github.com/aloki-alok/mctop/internal/spec"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
)

const evalUsage = "usage: mctop eval <tasks.yaml> --model provider:name [--model ...] [--runs N] [--mode tools,code] [--chaos FAULTS] [--transcripts DIR] [--report json] [--badge FILE]\n       [--save-baseline FILE] [--baseline FILE [--max-drop PCT] [--max-cost-rise PCT]]"

const (
	defaultTranscriptDir = ".mctop/eval"
	defaultMaxDropPct    = 20
	defaultMaxCostPct    = 25
)

type evalArgs struct {
	path         string
	models       []string
	runs         int
	asJSON       bool
	transcripts  string
	baseline     string
	saveBaseline string
	badge        string
	limits       eval.Limits
	chaos        []eval.Fault
	modes        []eval.Mode
}

func parseEvalArgs(args []string) (evalArgs, error) {
	a := evalArgs{transcripts: defaultTranscriptDir, limits: eval.Limits{MaxDrop: defaultMaxDropPct / 100.0, MaxCostRise: defaultMaxCostPct / 100.0}}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		switch flag {
		case "--model", "-m", "--runs", "--mode", "--chaos", "--report", "--transcripts", "--baseline", "--save-baseline", "--badge", "--max-drop", "--max-cost-rise":
			if i+1 >= len(args) {
				return a, fmt.Errorf("%s needs a value", flag)
			}
			i++
			val := args[i]
			switch flag {
			case "--model", "-m":
				a.models = append(a.models, val)
			case "--runs":
				n, err := strconv.Atoi(val)
				if err != nil || n < 1 {
					return a, fmt.Errorf("--runs must be a positive number")
				}
				a.runs = n
			case "--mode":
				modes, err := eval.ParseModes(val)
				if err != nil {
					return a, err
				}
				a.modes = modes
			case "--chaos":
				faults, err := eval.ParseFaults(val)
				if err != nil {
					return a, err
				}
				a.chaos = faults
			case "--transcripts":
				a.transcripts = val
			case "--baseline":
				a.baseline = val
			case "--save-baseline":
				a.saveBaseline = val
			case "--badge":
				a.badge = val
			case "--max-drop", "--max-cost-rise":
				pct, err := strconv.ParseFloat(val, 64)
				if err != nil || pct < 0 {
					return a, fmt.Errorf("%s takes a percentage, such as 20", flag)
				}
				if flag == "--max-drop" {
					a.limits.MaxDrop = pct / 100
				} else {
					a.limits.MaxCostRise = pct / 100
				}
			case "--report":
				if val != "json" {
					return a, fmt.Errorf("--report only supports json")
				}
				a.asJSON = true
			}
		default:
			if a.path != "" {
				return a, fmt.Errorf("unexpected argument %q", flag)
			}
			a.path = flag
		}
	}
	switch {
	case a.path == "":
		return a, fmt.Errorf("missing tasks file")
	case len(a.models) == 0:
		return a, fmt.Errorf("pick a model with --model, such as openai:gpt-4.1-mini")
	}
	return a, nil
}

func Eval(args []string) int {
	a, err := parseEvalArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		fmt.Fprintln(os.Stderr, evalUsage)
		return 2
	}
	var baseline []eval.Stat
	if a.baseline != "" {
		if baseline, err = eval.LoadBaseline(a.baseline); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 2
		}
	}
	suite, err := eval.Load(a.path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	if a.runs > 0 {
		suite.Runs = a.runs
	}
	models, err := parseModels(a.models)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	runs, err := evaluate(context.Background(), suite, models, conditions(a.chaos, a.modes), os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}

	saved := map[int]string{}
	for i, r := range runs {
		if r.Pass {
			continue
		}
		path, err := eval.SaveTranscript(a.transcripts, r)
		if err != nil {
			fmt.Fprintln(os.Stderr, "mctop: save transcript:", err)
			continue
		}
		saved[i] = path
	}

	rep := eval.Summarize(runs, suite.Prices)
	if a.badge != "" {
		if err := os.WriteFile(a.badge, []byte(eval.Badge(runs)), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "badge written to %s; add it to your README with ![agent-ready](%s)\n", a.badge, a.badge)
	}
	if a.saveBaseline != "" {
		if err := eval.SaveBaseline(a.saveBaseline, rep.Stats); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
	}
	var regs []eval.Regression
	if a.baseline != "" {
		regs = eval.Compare(baseline, rep.Stats, a.limits)
	}

	if a.asJSON {
		out, _ := json.MarshalIndent(struct {
			eval.Report
			Regressions []eval.Regression `json:"regressions,omitempty"`
		}{rep, regs}, "", "  ")
		fmt.Println(string(out))
	} else {
		printEval(rep, saved)
		printRegressions(regs, a.baseline)
	}
	if len(regs) > 0 {
		return 1
	}
	return 0
}

func parseModels(refs []string) ([]eval.Model, error) {
	models := make([]eval.Model, len(refs))
	for i, ref := range refs {
		m, err := eval.ParseModel(ref)
		if err != nil {
			return nil, err
		}
		models[i] = m
	}
	return models, nil
}

func conditions(faults []eval.Fault, modes []eval.Mode) []eval.Options {
	if len(modes) == 0 {
		modes = []eval.Mode{eval.ModeTools}
	}
	var out []eval.Options
	for _, mode := range modes {
		for _, fault := range append([]eval.Fault{""}, faults...) {
			out = append(out, eval.Options{Fault: fault, Mode: mode})
		}
	}
	return out
}

func evaluate(ctx context.Context, suite *eval.Suite, models []eval.Model, conds []eval.Options, progress io.Writer) ([]eval.Run, error) {
	ctx, flush := withTraces(ctx)
	defer flush()
	var runs []eval.Run
	for _, task := range suite.Tasks {
		for _, model := range models {
			for _, cond := range conds {
				for i := range suite.Runs {
					fmt.Fprintf(progress, "%s  %s%s%s  run %d/%d\n", task.Name, model.Name(), modeLabel(cond.Mode, "  "), faultLabel(cond.Fault, "  "), i+1, suite.Runs)
					run, err := runFresh(ctx, suite.Server, model, task, i, cond)
					if err != nil {
						return nil, err
					}
					runs = append(runs, run)
				}
			}
		}
	}
	return runs, nil
}

func modeLabel(m eval.Mode, prefix string) string {
	if m == eval.ModeTools {
		return ""
	}
	return prefix + m.Label()
}

func faultLabel(f eval.Fault, prefix string) string {
	if f == "" {
		return ""
	}
	return prefix + string(f)
}

func runFresh(ctx context.Context, server spec.Server, model eval.Model, task eval.Task, index int, cond eval.Options) (eval.Run, error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	client, err := dial(dialCtx, server.Target(), mcpclient.Options{Headers: server.Headers, SSE: server.SSE})
	if err != nil {
		return eval.Run{}, err
	}
	defer client.Close()
	return eval.RunTaskWith(ctx, client, model, task, index, cond), nil
}

func printRegressions(regs []eval.Regression, baseline string) {
	if baseline == "" {
		return
	}
	s := ui.For(os.Stdout)
	if len(regs) == 0 {
		fmt.Printf("\n%s\n", s.Green("no regressions against "+baseline))
		return
	}
	fmt.Printf("\n%s\n", s.Red(fmt.Sprintf("%d regression(s) against %s:", len(regs), baseline)))
	for _, r := range regs {
		fmt.Printf("  %s  %s\n", s.Red("REGRESSED"), r)
	}
}

func printEval(rep eval.Report, saved map[int]string) {
	s := ui.For(os.Stdout)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	chaos := slices.ContainsFunc(rep.Stats, func(st eval.Stat) bool { return st.Fault != "" })
	modes := slices.ContainsFunc(rep.Stats, func(st eval.Stat) bool { return st.Mode != eval.ModeTools })
	header := "\ntask\tmodel\tpassed\trate\t95% range\tpolls\ttokens in/out\tcost\ttime"
	if chaos {
		header = "\ntask\tmodel\tfault\tpassed\trate\t95% range\twrote twice\tpolls\ttokens in/out\tcost\ttime"
	}
	if modes {
		header = strings.Replace(header, "model\t", "model\tmode\t", 1)
	}
	fmt.Fprintln(w, header)
	for _, st := range rep.Stats {
		cost := "-"
		if st.AvgCostUSD != nil {
			cost = fmt.Sprintf("$%.6f", *st.AvgCostUSD)
		}
		pass := fmt.Sprintf("%d/%d\t%3.0f%%\t%.0f-%.0f%%", st.Passes, st.Runs, st.Rate*100, st.Low*100, st.High*100)
		if chaos {
			fault, twice := "none", "-"
			if st.Fault != "" {
				fault = string(st.Fault)
			}
			if st.Fault == eval.FaultDuplicate {
				twice = fmt.Sprintf("%d/%d", st.DuplicateWrites, st.Runs)
			}
			pass = fmt.Sprintf("%s\t%s\t%s", fault, pass, twice)
		}
		model := st.Model
		if modes {
			model += "\t" + st.Mode.Label()
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%.1f\t%.0f/%.0f\t%s\t%.1fs\n",
			st.Task, model, pass, st.AvgPolls, st.AvgInputTokens, st.AvgOutputTokens, cost, st.AvgSeconds)
	}
	_ = w.Flush()

	for i, r := range rep.Runs {
		if r.Pass {
			continue
		}
		f := r.Failure
		fmt.Printf("  %s  %s  %s%s run %d: %s at step %d: %s\n", s.Red("FAIL"), r.Task, r.Model, modeLabel(r.Mode, " ")+faultLabel(r.Fault, " "), r.Index+1, f.Kind, f.Step, f.Detail)
		if path, ok := saved[i]; ok {
			fmt.Printf("        %s\n", s.Dim("transcript: "+path))
		}
	}
}
