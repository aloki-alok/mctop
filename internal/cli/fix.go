package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/aloki-alok/mctop/internal/eval"
	"github.com/aloki-alok/mctop/internal/fix"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
)

const fixUsage = "usage: mctop fix <tasks.yaml> --model provider:name [--proposer provider:name | --patch patch.json] [--runs N] [--out patch.json] [--report json]"

type fixArgs struct {
	path, model, proposer, out, patchFile string
	runs                                  int
	asJSON                                bool
}

func parseFixArgs(args []string) (fixArgs, error) {
	var a fixArgs
	for i := 0; i < len(args); i++ {
		flag := args[i]
		switch flag {
		case "--model", "-m", "--proposer", "--patch", "--runs", "--out", "--report":
			if i+1 >= len(args) {
				return a, fmt.Errorf("%s needs a value", flag)
			}
			i++
			val := args[i]
			switch flag {
			case "--model", "-m":
				if a.model != "" {
					return a, fmt.Errorf("mctop fix takes one --model, the agent it improves the tools for")
				}
				a.model = val
			case "--proposer":
				a.proposer = val
			case "--patch":
				a.patchFile = val
			case "--runs":
				n, err := strconv.Atoi(val)
				if err != nil || n < 1 {
					return a, fmt.Errorf("--runs must be a positive number")
				}
				a.runs = n
			case "--out":
				a.out = val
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
	case a.model == "":
		return a, fmt.Errorf("pick a model with --model, such as openai:gpt-4.1-mini")
	}
	if a.patchFile != "" && a.proposer != "" {
		return a, fmt.Errorf("give --patch or --proposer, not both")
	}
	if a.proposer == "" {
		a.proposer = a.model
	}
	return a, nil
}

type patchFile string

func (p patchFile) Name() string { return "file:" + string(p) }

func (p patchFile) Next(context.Context, []eval.Message, []eval.ToolDef) (eval.Turn, error) {
	data, err := os.ReadFile(string(p))
	return eval.Turn{Text: string(data)}, err
}

func fixSuite(ctx context.Context, path, model string, writer eval.Model, runs, maxRuns int) (fix.Result, error) {
	suite, err := eval.Load(path)
	if err != nil {
		return fix.Result{}, err
	}
	if runs > 0 {
		suite.Runs = runs
	}
	if maxRuns > 0 && suite.Runs > maxRuns {
		return fix.Result{}, fmt.Errorf("%d runs per task, at most %d per call keeps model spend bounded", suite.Runs, maxRuns)
	}
	for _, t := range suite.Tasks {
		if t.Expect.Check != nil {
			return fix.Result{}, fmt.Errorf("task %s uses expect.check, which needs a clean server per run; mctop fix reuses one connection, so run it on tasks without checks", t.Name)
		}
	}
	agent, err := eval.ParseModel(model)
	if err != nil {
		return fix.Result{}, err
	}
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	client, err := dial(dialCtx, suite.Server.Target(), mcpclient.Options{Headers: suite.Server.Headers, SSE: suite.Server.SSE})
	if err != nil {
		return fix.Result{}, err
	}
	defer client.Close()
	return fix.Run(ctx, client, suite.Tasks, agent, writer, suite.Runs)
}

func Fix(args []string) int {
	a, err := parseFixArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		fmt.Fprintln(os.Stderr, fixUsage)
		return 2
	}
	fmt.Fprintln(os.Stderr, "running the tasks before and after a proposed patch...")
	var writer eval.Model = patchFile(a.patchFile)
	if a.patchFile == "" {
		if writer, err = eval.ParseModel(a.proposer); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 2
		}
	}
	res, err := fixSuite(context.Background(), a.path, a.model, writer, a.runs, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	patch, _ := json.MarshalIndent(res.Patch, "", "  ")
	if a.out != "" && res.Accepted {
		if err := os.WriteFile(a.out, append(patch, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
	}
	if a.asJSON {
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))
	} else {
		printFix(res, string(patch), a.out)
	}
	if !res.Accepted {
		return 1
	}
	return 0
}

func printFix(res fix.Result, patch, out string) {
	s := ui.For(os.Stdout)
	fmt.Printf("patch:\n%s\n\n", patch)
	fmt.Printf("before  %d/%d  %3.0f%%  95%% range %.0f-%.0f%%\n", res.Before.Passes, res.Before.Runs, res.Before.Rate*100, res.Before.Low*100, res.Before.High*100)
	fmt.Printf("after   %d/%d  %3.0f%%  95%% range %.0f-%.0f%%\n\n", res.After.Passes, res.After.Runs, res.After.Rate*100, res.After.Low*100, res.After.High*100)
	if !res.Accepted {
		fmt.Println(s.Red("rejected: the after range does not clear the before range, so the change may be noise. Try more --runs, or a stronger --proposer."))
		return
	}
	msg := "accepted: the after range is wholly above the before range."
	if out != "" {
		msg += " Saved to " + out + "."
	}
	fmt.Println(s.Green(msg))
}
