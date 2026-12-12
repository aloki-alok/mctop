package cli

import (
	"bytes"
	"strings"
	"testing"
)

func runCapture(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	code := Main("v9.9.9", args, &out, &errw)
	return code, out.String(), errw.String()
}

func TestEveryCommandHasHelpAndAnExample(t *testing.T) {
	for _, c := range commands {
		if c.summary == "" || c.usage == "" || len(c.examples) == 0 {
			t.Errorf("%s: summary, usage and an example are all required", c.name)
		}
		if !strings.HasPrefix(strings.TrimPrefix(c.usage, "usage: "), "mctop "+c.name) {
			t.Errorf("%s: usage %q does not start with the command", c.name, c.usage)
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	code, out, _ := runCapture("help")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, c := range commands {
		if !strings.Contains(out, "\n  mctop "+c.name) {
			t.Errorf("mctop help does not list %s", c.name)
		}
	}
}

func TestHelpForOneCommand(t *testing.T) {
	for _, args := range [][]string{{"help", "test"}, {"test", "--help"}, {"test", "-h"}, {"test", "x.yaml", "--help"}} {
		code, out, errw := runCapture(args...)
		if code != 0 {
			t.Errorf("%v: exit %d, stderr %q", args, code, errw)
		}
		if !strings.Contains(out, "mctop test <spec.yaml>") || !strings.Contains(out, "mctop test examples/time.yaml") {
			t.Errorf("%v: want the test usage and an example, got %q", args, out)
		}
		if strings.Contains(out, "mctop lint") {
			t.Errorf("%v: printed help for other commands too", args)
		}
	}
}

func TestHelpForUnknownCommand(t *testing.T) {
	code, _, errw := runCapture("help", "tset")
	if code != 2 || !strings.Contains(errw, `did you mean "mctop test"`) {
		t.Fatalf("exit %d, stderr %q", code, errw)
	}
}

func TestTypoSuggestsTheCommand(t *testing.T) {
	code, out, errw := runCapture("tets", "x.yaml")
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(errw, `did you mean "mctop test"`) {
		t.Errorf("stderr %q", errw)
	}
	if out != "" {
		t.Errorf("stdout %q, want empty", out)
	}
}

func TestMissingProgramIsNamed(t *testing.T) {
	code, _, errw := runCapture("zzq-no-such-server", "--flag")
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	for _, want := range []string{`"zzq-no-such-server"`, "not a mctop command", "PATH", "mctop help"} {
		if !strings.Contains(errw, want) {
			t.Errorf("stderr %q, want %q", errw, want)
		}
	}
}

func TestTargetCheck(t *testing.T) {
	ok := [][]string{
		{"https://example.com/mcp"},
		{"http://localhost:8080/mcp"},
		{"sh -c true"},
		{"sh", "-c", "true"},
		{"./server"},
		{"/usr/bin/env node server.js"},
		{"-H", "X: y", "https://example.com/mcp"},
		{"--sse", "https://example.com/mcp"},
		{"--header", "X: y", "sh -c true"},
	}
	for _, args := range ok {
		if msg := targetProblem(args); msg != "" {
			t.Errorf("%v: unexpected problem %q", args, msg)
		}
	}
	for _, args := range [][]string{{"tets"}, {"zzq-no-such-server arg"}, {"lnt", "x"}} {
		if msg := targetProblem(args); msg == "" {
			t.Errorf("%v: want a problem", args)
		}
	}
}

func TestSuggest(t *testing.T) {
	cases := map[string]string{"tset": "test", "lnit": "lint", "clinets": "clients", "lgoin": "login", "upgrad": "upgrade", "zzzzzz": ""}
	for in, want := range cases {
		if got := suggest(in); got != want {
			t.Errorf("suggest(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVersionAndWelcome(t *testing.T) {
	_, out, _ := runCapture("version")
	if strings.TrimSpace(out) != "mctop v9.9.9" {
		t.Errorf("version printed %q", out)
	}
	code, out, _ := runCapture()
	if code != 0 || !strings.Contains(out, "v9.9.9") || !strings.Contains(out, "mctop help") {
		t.Errorf("welcome exit %d, out %q", code, out)
	}
}
