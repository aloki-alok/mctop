package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/aloki-alok/mctop/internal/cli"
	"github.com/aloki-alok/mctop/internal/ui"
)

var version = "0.0.0-dev"

func main() {
	version = resolveVersion()
	os.Exit(run(os.Args[1:]))
}

func resolveVersion() string {
	if version != "0.0.0-dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func run(args []string) int {
	if len(args) == 0 {
		welcome(os.Stdout)
		return 0
	}

	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("mctop", version)
		return 0
	case "help", "--help", "-h":
		usage(os.Stdout)
		return 0
	case "ls":
		return cli.LS(args[1:])
	case "call":
		return cli.Call(args[1:])
	case "test":
		return cli.Test(args[1:])
	case "login":
		return cli.Login(args[1:])
	case "auth":
		return cli.Auth(args[1:])
	case "logout":
		return cli.Logout(args[1:])
	case "upgrade":
		return cli.Upgrade(version)
	case "record":
		return cli.Record(args[1:])
	case "fix":
		return cli.Fix(args[1:])
	case "eval":
		return cli.Eval(args[1:])
	case "lint":
		return cli.Lint(args[1:])
	case "clients":
		return cli.Clients(args[1:])
	case "mcp":
		return cli.MCP(version)
	case "tasks":
		return cli.Tasks(args[1:])
	case "guard":
		return cli.Guard(args[1:])
	case "gen":
		return cli.Gen(version, args[1:])
	case "wait":
		return cli.Wait(args[1:])
	default:
		return cli.TUI(args)
	}
}

func welcome(w *os.File) {
	s := ui.For(w)
	fmt.Fprintln(w, s.Banner())
	fmt.Fprintf(w, "\n%s  %s  %s\n\n", s.Dim("a terminal client for MCP servers"), s.Dim("·"), s.Dim(version))
	fmt.Fprintln(w, s.Accent("quickstart"))
	fmt.Fprintln(w, quickstart(s, "mctop ls uvx mcp-server-time", "explore a server"))
	fmt.Fprintln(w, quickstart(s, "mctop login <url>", "log in to an OAuth server"))
	fmt.Fprintln(w, quickstart(s, "mctop call <url> <tool> k=v", "call a tool"))
	fmt.Fprintln(w, quickstart(s, "mctop test spec.yaml", "gate a server in CI"))
	fmt.Fprintf(w, "\nrun %s for all commands.\n", s.Bold("mctop help"))
}

func quickstart(s ui.Style, command, desc string) string {
	const width = 30
	gap := width - len(command)
	if gap < 1 {
		gap = 1
	}
	return "  " + s.Bold(command) + strings.Repeat(" ", gap) + s.Dim(desc)
}

func usage(w *os.File) {
	s := ui.For(w)
	fmt.Fprintln(w, s.Banner())
	fmt.Fprint(w, `
Usage:
  mctop <target>              open the TUI against a server
  mctop ls <target>           list tools, resources, and prompts
  mctop lint <target>         score the tool list for agents, no API key needed
  mctop clients <target>      which MCP clients the server works in, and why not
  mctop call <target> <tool>  call one tool and print the result
  mctop test <spec.yaml>      run a contract, exit 0 on pass, 1 on fail
  mctop record <target>       browse a server and save the calls as a spec (-o spec.yaml)
  mctop eval <tasks.yaml>     run real agents on tasks, report pass rate (--model openai:NAME)
  mctop fix <tasks.yaml>      propose clearer tool descriptions, keep them only if agents pass more
  mctop tasks <session.jsonl> turn a Claude Code session into eval tasks (--server NAME --target T)
  mctop guard <target>        proxy a server with a spend budget, dry runs and once-only writes (--config F)
  mctop gen <openapi.yaml>    serve an OpenAPI spec as an MCP server (--shape endpoint|task)
  mctop wait <target>         add a wait_for_event tool that wakes on a webhook or server change
  mctop mcp                   serve mctop's checks as MCP tools over stdio, for agents
  mctop auth <url>            check what a client needs to sign in, claude.ai included
  mctop login <url>           log in to an OAuth-protected server
  mctop logout <url>          forget a server's cached token
  mctop upgrade               update mctop to the latest release

A target is a command to spawn ("uvx mcp-server-time") or an http(s):// URL.
`)
}
