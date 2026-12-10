package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/aloki-alok/mctop/internal/lint"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
)

const lintUsage = "usage: mctop lint <target> [--min-score N] [--report json] [--sse] [-H \"Name: value\"]"

type lintArgs struct {
	target   string
	conn     mcpclient.Options
	minScore int
	json     bool
}

func parseLintArgs(args []string) (lintArgs, error) {
	conn, rest, err := extractConn(args)
	if err != nil {
		return lintArgs{}, err
	}
	a := lintArgs{conn: conn}
	var target []string
	for i := 0; i < len(rest); i++ {
		switch flag := rest[i]; flag {
		case "--min-score", "--report":
			if i+1 >= len(rest) {
				return lintArgs{}, fmt.Errorf("%s needs a value", flag)
			}
			i++
			if err := a.set(flag, rest[i]); err != nil {
				return lintArgs{}, err
			}
		default:
			target = append(target, flag)
		}
	}
	if len(target) == 0 {
		return lintArgs{}, fmt.Errorf("%s", lintUsage)
	}
	a.target = strings.Join(target, " ")
	return a, nil
}

func (a *lintArgs) set(flag, value string) error {
	if flag == "--report" {
		if value != "json" {
			return fmt.Errorf("--report takes json, got %q", value)
		}
		a.json = true
		return nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n > 100 {
		return fmt.Errorf("--min-score takes 0 to 100, got %q", value)
	}
	a.minScore = n
	return nil
}

func Lint(args []string) int {
	a, err := parseLintArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	a.conn.Headers = withAuth(ctx, a.target, a.conn.Headers)
	client, err := mcpclient.Connect(ctx, a.target, a.conn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		hintLogin(a.target, err)
		return 1
	}
	defer client.Close()

	tools, err := client.Tools(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop: list tools:", err)
		return 1
	}
	report := lint.Lint(lint.Server{ProtocolVersion: client.ProtocolVersion(), Tools: tools})

	if a.json {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
	} else {
		name, version := client.Server()
		printLint(os.Stdout, ui.For(os.Stdout), name+" "+version, client.ProtocolVersion(), len(tools), report)
	}
	if report.Score < a.minScore {
		return 1
	}
	return 0
}

func printLint(w io.Writer, s ui.Style, server, protocol string, tools int, r lint.Report) {
	fmt.Fprintf(w, "%s %s\n", s.Bold(strings.TrimSpace(server)), s.Dim("· MCP "+protocol))
	fmt.Fprintf(w, "score %s · %d tools · about %d tokens per agent turn\n", s.Bold(fmt.Sprintf("%d/100", r.Score)), tools, r.Tokens)
	if len(r.Findings) == 0 {
		fmt.Fprintln(w, "\nno findings")
		return
	}
	group := "\x00"
	for _, f := range r.Findings {
		if f.Tool != group {
			group = f.Tool
			label := group
			if label == "" {
				label = "server"
			}
			fmt.Fprintf(w, "\n%s\n", s.Accent(label))
		}
		fmt.Fprintf(w, "  %-6s  %-21s  %s\n", f.Severity, f.Rule, f.Message)
		fmt.Fprintf(w, "  %-6s  %-21s  %s\n", "", "", s.Dim("fix: "+f.Fix))
	}
}
