package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aloki-alok/mctop/internal/eval"
)

const cliSession = `{"type":"user","message":{"role":"user","content":"Add 19 and 23 with the add tool."}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"mcp__demo__add","input":{"a":19,"b":23}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"42"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"19 + 23 = 42"}]}}
`

func TestTasksWritesASuiteEvalLoads(t *testing.T) {
	dir := t.TempDir()
	session := filepath.Join(dir, "s.jsonl")
	if err := os.WriteFile(session, []byte(cliSession), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "tasks.yaml")

	if code := Tasks([]string{session, "--server", "demo", "--target", "http://localhost:18080/mcp", "-o", out}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	suite, err := eval.Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if suite.Server.URL != "http://localhost:18080/mcp" || len(suite.Tasks) != 1 {
		t.Fatalf("suite = %+v", suite)
	}
	if task := suite.Tasks[0]; task.Prompt != "Add 19 and 23 with the add tool." || task.Expect.AnswerContains != "42" {
		t.Fatalf("task = %+v", task)
	}

	if code := Tasks([]string{session, "--server", "demo", "--target", "x", "-o", out}); code != 2 {
		t.Fatalf("an existing file should be refused with exit 2, got %d", code)
	}
	if code := Tasks([]string{session, "--server", "nope", "--target", "x", "-o", filepath.Join(dir, "none.yaml")}); code != 1 {
		t.Fatalf("a session with no calls to the server should exit 1, got %d", code)
	}
}

func TestParseTasksArgs(t *testing.T) {
	for _, bad := range [][]string{
		{},
		{"s.jsonl"},
		{"s.jsonl", "--server", "demo"},
		{"s.jsonl", "--server"},
		{"s.jsonl", "--server", "demo", "--target", "u", "extra"},
	} {
		if _, err := parseTasksArgs(bad); err == nil {
			t.Errorf("parseTasksArgs(%q) should fail", strings.Join(bad, " "))
		}
	}
}
