package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/aloki-alok/mctop/internal/eval"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
)

const evalUsage = "usage: mctop eval <tasks.yaml> --model provider:name [--model ...] [--runs N] [--transcripts DIR] [--report json]"

const defaultTranscriptDir = ".mctop/eval"

type evalArgs struct {
	path        string
	models      []string
	runs        int
	asJSON      bool
	transcripts string
}

func parseEvalArgs(args []string) (evalArgs, error) {
	a := evalArgs{transcripts: defaultTranscriptDir}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		switch flag {
		case "--model", "-m", "--runs", "--report", "--transcripts":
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
			case "--transcripts":
				a.transcripts = val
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
	suite, err := eval.Load(a.path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	if a.runs > 0 {
		suite.Runs = a.runs
	}
	models := make([]eval.Model, len(a.models))
	for i, ref := range a.models {
		if models[i], err = eval.ParseModel(ref); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 2
		}
	}

	ctx := context.Background()
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	target := suite.Server.Target()
	client, err := mcpclient.Connect(dialCtx, target, mcpclient.Options{Headers: withAuth(dialCtx, target, suite.Server.Headers), SSE: suite.Server.SSE})
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	defer client.Close()

	var runs []eval.Run
	for _, task := range suite.Tasks {
		for _, model := range models {
			for i := range suite.Runs {
				fmt.Fprintf(os.Stderr, "%s  %s  run %d/%d\n", task.Name, model.Name(), i+1, suite.Runs)
				runs = append(runs, eval.RunTask(ctx, client, model, task, i))
			}
		}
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
	if a.asJSON {
		out, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	printEval(rep, saved)
	return 0
}

func printEval(rep eval.Report, saved map[int]string) {
	s := ui.For(os.Stdout)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "\ntask\tmodel\tpassed\trate\t95% range\ttokens in/out\tcost\ttime")
	for _, st := range rep.Stats {
		cost := "-"
		if st.AvgCostUSD != nil {
			cost = fmt.Sprintf("$%.6f", *st.AvgCostUSD)
		}
		fmt.Fprintf(w, "%s\t%s\t%d/%d\t%3.0f%%\t%.0f-%.0f%%\t%.0f/%.0f\t%s\t%.1fs\n",
			st.Task, st.Model, st.Passes, st.Runs, st.Rate*100, st.Low*100, st.High*100,
			st.AvgInputTokens, st.AvgOutputTokens, cost, st.AvgSeconds)
	}
	_ = w.Flush()

	for i, r := range rep.Runs {
		if r.Pass {
			continue
		}
		f := r.Failure
		fmt.Printf("  %s  %s  %s run %d: %s at step %d: %s\n", s.Red("FAIL"), r.Task, r.Model, r.Index+1, f.Kind, f.Step, f.Detail)
		if path, ok := saved[i]; ok {
			fmt.Printf("        %s\n", s.Dim("transcript: "+path))
		}
	}
}
