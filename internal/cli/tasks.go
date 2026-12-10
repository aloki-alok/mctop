package cli

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/aloki-alok/mctop/internal/eval"
	"github.com/aloki-alok/mctop/internal/spec"
)

const (
	tasksUsage       = "usage: mctop tasks <claude-session.jsonl> --server NAME --target <url or command> [-o tasks.yaml]"
	defaultTasksPath = "mctop.tasks.yaml"
)

type tasksArgs struct {
	session string
	server  string
	target  string
	out     string
}

func parseTasksArgs(args []string) (tasksArgs, error) {
	a := tasksArgs{out: defaultTasksPath}
	for i := 0; i < len(args); i++ {
		switch flag := args[i]; flag {
		case "--server", "--target", "-o", "--out":
			if i+1 >= len(args) {
				return a, fmt.Errorf("%s needs a value", flag)
			}
			i++
			switch flag {
			case "--server":
				a.server = args[i]
			case "--target":
				a.target = args[i]
			default:
				a.out = args[i]
			}
		default:
			if a.session != "" {
				return a, fmt.Errorf("unexpected argument %q", flag)
			}
			a.session = flag
		}
	}
	if a.session == "" || a.server == "" || a.target == "" {
		return a, fmt.Errorf("%s", tasksUsage)
	}
	return a, nil
}

func Tasks(args []string) int {
	a, err := parseTasksArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	if _, err := os.Stat(a.out); err == nil {
		fmt.Fprintf(os.Stderr, "mctop: %s already exists; pick another with -o\n", a.out)
		return 2
	}
	f, err := os.Open(a.session)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	defer f.Close()

	tasks, err := eval.TasksFromClaudeSession(f, a.server)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	if len(tasks) == 0 {
		fmt.Fprintf(os.Stderr, "mctop: no prompt in %s called a tool on the MCP server %q\n", a.session, a.server)
		return 1
	}
	data, err := yaml.Marshal(eval.Suite{Server: spec.ServerFor(a.target, false), Tasks: tasks})
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	if err := os.WriteFile(a.out, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	fmt.Printf("wrote %d tasks to %s. run: mctop eval %s --model openai:gpt-4.1-mini\n", len(tasks), a.out, a.out)
	return 0
}
