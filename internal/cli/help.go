package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/aloki-alok/mctop/internal/ui"
)

const (
	callUsage   = "usage: mctop call <target> <tool> [key=value ...] | --json '<object>' [--sse] [-H \"Name: value\"]"
	loginUsage  = "usage: mctop login <http(s) url>"
	logoutUsage = "usage: mctop logout <http(s) url>"
	authUsage   = "usage: mctop auth <http(s) url> [--report json]"
	recordUsage = "usage: mctop record <target> [-o spec.yaml]"
	lsUsage     = "usage: mctop ls <target> [--sse] [-H \"Name: value\"]"
	testUsage   = "usage: mctop test <spec.yaml> [--report json]"
)

type command struct {
	name     string
	group    string
	args     string
	summary  string
	usage    string
	examples []string
	run      func(version string, args []string) int
}

var groups = []string{"Explore", "Check", "Test in CI", "Agents", "Sign in", "mctop"}

var commands = []command{
	{name: "ls", group: "Explore", args: "<target>", summary: "list tools, resources, and prompts", usage: lsUsage,
		examples: []string{`mctop ls "uvx mcp-server-time"`, "mctop ls https://mcp.deepwiki.com/mcp"},
		run:      func(_ string, a []string) int { return LS(a) }},
	{name: "call", group: "Explore", args: "<target> <tool>", summary: "call one tool and print the result", usage: callUsage,
		examples: []string{`mctop call "uvx mcp-server-time" get_current_time timezone=UTC`, `mctop call "uvx mcp-server-time" convert_time --json '{"source_timezone":"UTC","time":"12:00","target_timezone":"Asia/Tokyo"}'`},
		run:      func(_ string, a []string) int { return Call(a) }},
	{name: "lint", group: "Check", args: "<target>", summary: "score the tool list for agents, no API key needed", usage: lintUsage,
		examples: []string{`mctop lint "uvx mcp-server-time"`, "mctop lint https://mcp.deepwiki.com/mcp --min-score 80"},
		run:      func(_ string, a []string) int { return Lint(a) }},
	{name: "try", group: "Check", args: "<target>", summary: "run your own Claude Code against the server and name the step that breaks", usage: tryUsage,
		examples: []string{"mctop try https://mcp.deepwiki.com/mcp", `mctop try "uvx mcp-server-time"`},
		run:      func(_ string, a []string) int { return Try(a) }},
	{name: "clients", group: "Check", args: "<target>", summary: "which MCP clients the server works in, and why not", usage: clientsUsage,
		examples: []string{"mctop clients https://mcp.deepwiki.com/mcp"},
		run:      func(_ string, a []string) int { return Clients(a) }},
	{name: "auth", group: "Check", args: "<url>", summary: "check that clients can sign in, claude.ai included", usage: authUsage,
		examples: []string{"mctop auth https://mcp.linear.app/mcp", "mctop auth https://mcp.linear.app/mcp --report json"},
		run:      func(_ string, a []string) int { return Auth(a) }},
	{name: "test", group: "Test in CI", args: "<spec.yaml>", summary: "run a contract, exit 0 on pass, 1 on fail", usage: testUsage,
		examples: []string{"mctop test examples/time.yaml", "mctop test spec.yaml --report json"},
		run:      func(_ string, a []string) int { return Test(a) }},
	{name: "record", group: "Test in CI", args: "<target>", summary: "browse a server and save the calls as a spec", usage: recordUsage,
		examples: []string{`mctop record "uvx mcp-server-time" -o time.yaml`},
		run:      func(_ string, a []string) int { return Record(a) }},
	{name: "eval", group: "Agents", args: "<tasks.yaml>", summary: "run real agents on tasks, report the pass rate", usage: evalUsage,
		examples: []string{"mctop eval examples/tasks.yaml --model openai:gpt-4.1-mini", "mctop eval tasks.yaml --model openai:gpt-4.1-mini --runs 3 --baseline base.json"},
		run:      func(_ string, a []string) int { return Eval(a) }},
	{name: "fix", group: "Agents", args: "<tasks.yaml>", summary: "propose clearer tool descriptions, keep them only if agents pass more", usage: fixUsage,
		examples: []string{"mctop fix examples/tasks.yaml --model openai:gpt-4.1-mini --out patch.json"},
		run:      func(_ string, a []string) int { return Fix(a) }},
	{name: "tasks", group: "Agents", args: "<session.jsonl>", summary: "turn a Claude Code session into eval tasks", usage: tasksUsage,
		examples: []string{`mctop tasks session.jsonl --server time --target "uvx mcp-server-time" -o tasks.yaml`},
		run:      func(_ string, a []string) int { return Tasks(a) }},
	{name: "guard", group: "Agents", args: "<target>", summary: "proxy a server with a spend budget, dry runs and once-only writes", usage: guardUsage,
		examples: []string{`mctop guard "npx -y some-mcp-server" --config guard.yaml`},
		run:      func(_ string, a []string) int { return Guard(a) }},
	{name: "gen", group: "Agents", args: "<openapi.yaml>", summary: "serve an OpenAPI spec as an MCP server", usage: genUsage,
		examples: []string{"mctop gen ./openapi.yaml --read-only", "claude mcp add petstore -- mctop gen ./openapi.yaml"},
		run:      func(v string, a []string) int { return Gen(v, a) }},
	{name: "wait", group: "Agents", args: "<target>", summary: "add a wait_for_event tool that wakes on a webhook or server change", usage: waitUsage,
		examples: []string{`mctop wait "uvx mcp-server-time" --webhook :8090`},
		run:      func(_ string, a []string) int { return Wait(a) }},
	{name: "mcp", group: "Agents", summary: "serve mctop's checks as MCP tools over stdio", usage: "usage: mctop mcp",
		examples: []string{"claude mcp add mctop -- mctop mcp"},
		run:      func(v string, _ []string) int { return MCP(v) }},
	{name: "login", group: "Sign in", args: "<url>", summary: "sign in to an OAuth server; other commands reuse the token", usage: loginUsage,
		examples: []string{"mctop login https://mcp.linear.app/mcp"},
		run:      func(_ string, a []string) int { return Login(a) }},
	{name: "logout", group: "Sign in", args: "<url>", summary: "forget a server's cached token", usage: logoutUsage,
		examples: []string{"mctop logout https://mcp.linear.app/mcp"},
		run:      func(_ string, a []string) int { return Logout(a) }},
	{name: "upgrade", group: "mctop", summary: "update mctop to the latest release", usage: "usage: mctop upgrade",
		examples: []string{"mctop upgrade"},
		run:      func(v string, _ []string) int { return Upgrade(v) }},
	{name: "version", group: "mctop", summary: "print the version", usage: "usage: mctop version",
		examples: []string{"mctop version"}},
	{name: "help", group: "mctop", args: "[command]", summary: "show every command, or one command's flags and examples", usage: "usage: mctop help [command]",
		examples: []string{"mctop help", "mctop help test", "mctop test --help"}},
	{name: "completion", group: "mctop", args: "<shell>", summary: "print a shell completion script for bash, zsh, or fish", usage: "usage: mctop completion <bash|zsh|fish>",
		examples: []string{
			`mctop completion bash > ~/.local/share/bash-completion/completions/mctop`,
			`mctop completion zsh > ~/.zfunc/_mctop   # with fpath+=~/.zfunc before compinit in ~/.zshrc`,
			`mctop completion fish > ~/.config/fish/completions/mctop.fish`,
		},
		run: func(_ string, _ []string) int { return 2 }},
}

func lookup(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

func Main(version string, args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		welcome(out, version)
		return 0
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintln(out, "mctop", version)
		return 0
	case "help", "--help", "-h":
		if len(args) == 1 {
			listCommands(out)
			return 0
		}
		return helpFor(args[1], out, errw)
	}
	c, ok := lookup(args[0])
	if !ok {
		if msg := targetProblem(args); msg != "" {
			fmt.Fprintln(errw, "mctop:", msg)
			return 2
		}
		return TUI(args)
	}
	if wantsHelp(args[1:]) {
		return helpFor(c.name, out, errw)
	}
	if c.name == "completion" {
		return Completion(args[1:])
	}
	return c.run(version, args[1:])
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func helpFor(name string, out, errw io.Writer) int {
	c, ok := lookup(name)
	if !ok {
		fmt.Fprintln(errw, "mctop:", unknownCommand(name))
		return 2
	}
	s := styleFor(out)
	fmt.Fprintf(out, "%s\n\n%s\n", c.summary, strings.TrimPrefix(c.usage, "usage: "))
	fmt.Fprintf(out, "\n%s\n", s.Accent("examples"))
	for _, e := range c.examples {
		fmt.Fprintln(out, "  "+e)
	}
	fmt.Fprintf(out, "\nmore: https://mctop.org/docs/\n")
	return 0
}

func listCommands(out io.Writer) {
	s := styleFor(out)
	fmt.Fprintln(out, s.Banner())
	fmt.Fprintf(out, "\n  %-30s%s\n", "mctop <target>", s.Dim("open the interactive client against a server"))
	for _, g := range groups {
		fmt.Fprintf(out, "\n%s\n", s.Accent(strings.ToLower(g)))
		for _, c := range commands {
			if c.group != g {
				continue
			}
			fmt.Fprintf(out, "  %-30s%s\n", strings.TrimSpace("mctop "+c.name+" "+c.args), s.Dim(c.summary))
		}
	}
	fmt.Fprintf(out, "\nA target is a command to spawn (\"uvx mcp-server-time\") or an http(s):// URL.\n")
	fmt.Fprintf(out, "Run %s for one command's flags and examples.\n", s.Bold("mctop help <command>"))
}

func welcome(out io.Writer, version string) {
	s := styleFor(out)
	fmt.Fprintln(out, s.Banner())
	fmt.Fprintf(out, "\n%s  %s  %s\n\n", s.Dim("a terminal client for MCP servers"), s.Dim("·"), s.Dim(version))
	fmt.Fprintln(out, s.Accent("try"))
	for _, l := range [][2]string{
		{`mctop "uvx mcp-server-time"`, "explore a server"},
		{"mctop lint <target>", "score its tools for agents"},
		{"mctop auth <url>", "check that clients can sign in"},
		{"mctop test spec.yaml", "gate a server in CI"},
	} {
		fmt.Fprintf(out, "  %s%s%s\n", s.Bold(l[0]), strings.Repeat(" ", max(1, 30-len(l[0]))), s.Dim(l[1]))
	}
	fmt.Fprintf(out, "\nRun %s for every command.\n", s.Bold("mctop help"))
}

func styleFor(w io.Writer) ui.Style {
	if f, ok := w.(*os.File); ok {
		return ui.For(f)
	}
	return ui.Style{}
}

func targetProblem(args []string) string {
	_, rest, err := extractConn(args)
	if err != nil {
		return ""
	}
	target := strings.Join(rest, " ")
	if isHTTP(target) {
		return ""
	}
	fields := strings.Fields(target)
	if len(fields) == 0 {
		return ""
	}
	program := fields[0]
	if strings.ContainsRune(program, '/') {
		return ""
	}
	if _, err := exec.LookPath(program); err == nil {
		return ""
	}
	return unknownCommand(program)
}

func unknownCommand(name string) string {
	if s := suggest(name); s != "" {
		return fmt.Sprintf("%q is not a mctop command: did you mean \"mctop %s\"?", name, s)
	}
	return fmt.Sprintf("%q is not a mctop command, and no program by that name is on your PATH. Run mctop help for the commands.", name)
}

func suggest(word string) string {
	best, bestD := "", 3
	for _, c := range commands {
		if d := editDistance(word, c.name); d < bestD && d < len(word) {
			best, bestD = c.name, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}
