package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFixArgs(t *testing.T) {
	a, err := parseFixArgs([]string{"t.yaml", "--model", "openai:a", "--runs", "6", "--out", "p.json"})
	if err != nil || a.path != "t.yaml" || a.model != "openai:a" || a.proposer != "openai:a" || a.runs != 6 || a.out != "p.json" {
		t.Fatalf("got %+v, %v", a, err)
	}
	if a, _ := parseFixArgs([]string{"t.yaml", "-m", "openai:a", "--proposer", "anthropic:b"}); a.proposer != "anthropic:b" {
		t.Fatalf("proposer = %q", a.proposer)
	}
	patch := filepath.Join(t.TempDir(), "p.json")
	if err := os.WriteFile(patch, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, _ := parseFixArgs([]string{"t.yaml", "-m", "openai:a", "--patch", patch}); a.patchFile != patch {
		t.Fatalf("patch file = %q", a.patchFile)
	}
	if _, err := parseFixArgs([]string{"t.yaml", "-m", "openai:a", "--patch", patch + ".missing"}); err == nil {
		t.Fatal("a missing patch file should be refused before any run")
	}
	for _, bad := range [][]string{{}, {"t.yaml"}, {"t.yaml", "-m", "openai:a", "--runs", "0"}, {"t.yaml", "-m", "openai:a", "--model", "openai:b"}, {"t.yaml", "-m", "openai:a", "--patch", patch, "--proposer", "openai:b"}} {
		if _, err := parseFixArgs(bad); err == nil {
			t.Errorf("%v should be refused", bad)
		}
	}
}

func TestFixCapsEveryAgentRunNotOnlyRunsPerTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.yaml")
	yaml := "server: {command: \"true\"}\nruns: 4\ntasks:\n"
	for _, n := range []string{"a", "b", "c"} {
		yaml += "  - {name: " + n + ", prompt: p, expect: {answer_contains: x}}\n"
	}
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := fixSuite(context.Background(), path, "openai:a", patchFile("p.json"), 0, maxEvalRuns)
	if err == nil || !strings.Contains(err.Error(), "24") {
		t.Fatalf("err = %v; 4 runs x 3 tasks x before and after is 24 agent runs, over the cap", err)
	}
}
