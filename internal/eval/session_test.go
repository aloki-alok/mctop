package eval

import (
	"reflect"
	"strings"
	"testing"
)

const sessionFixture = `{"type":"session-owner","sessionId":"s"}
{"type":"user","isSidechain":false,"message":{"role":"user","content":"Add 19 and 23 with the add tool, then echo it."}}
{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"thinking","thinking":"..."},{"type":"tool_use","id":"t1","name":"mcp__demo__add","input":{"a":19,"b":23}}]}}
{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"42"}]}}
{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"mcp__demo__echo","input":{"text":"42"}},{"type":"tool_use","id":"t3","name":"Bash","input":{"command":"ls"}}]}}
{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"42"}]},{"type":"tool_result","tool_use_id":"t3","content":"a b"}]}}
{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"tool_use","id":"s1","name":"mcp__demo__delete","input":{}}]}}
{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"text","text":"The sum is 42, and I echoed it."}]}}
{"type":"user","isSidechain":false,"message":{"role":"user","content":"List my files."}}
{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"tool_use","id":"t4","name":"mcp__other__ls","input":{}}]}}
{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t4","content":"x"}]}}
{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"text","text":"What time is it in Tokyo?"}]}}
{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"tool_use","id":"t5","name":"mcp__demo__now","input":{"tz":"Asia/Tokyo"}}]}}
{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t5","content":"18:00 JST"}]}}
{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"text","text":"It is 6 pm in Tokyo."}]}}
`

func TestTasksFromClaudeSession(t *testing.T) {
	tasks, err := TasksFromClaudeSession(strings.NewReader(sessionFixture), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("got %d tasks, want 2 (the other-server turn is skipped): %+v", len(tasks), tasks)
	}

	first := tasks[0]
	if first.Prompt != "Add 19 and 23 with the add tool, then echo it." {
		t.Errorf("prompt = %q", first.Prompt)
	}
	if !reflect.DeepEqual(first.Expect.Tools, []string{"add", "echo"}) {
		t.Errorf("tools = %v, want [add echo] with no sidechain or non-MCP tools", first.Expect.Tools)
	}
	if first.Expect.AnswerContains != "42" {
		t.Errorf("answer_contains = %q, want the last result the answer repeated", first.Expect.AnswerContains)
	}
	if first.Name == "" || first.Name == tasks[1].Name {
		t.Errorf("names %q and %q should be set and distinct", first.Name, tasks[1].Name)
	}

	second := tasks[1]
	if second.Prompt != "What time is it in Tokyo?" || !reflect.DeepEqual(second.Expect.Tools, []string{"now"}) {
		t.Errorf("second task = %+v", second)
	}
	if second.Expect.AnswerContains != "" {
		t.Errorf("answer_contains = %q, want empty when the answer does not repeat the result", second.Expect.AnswerContains)
	}
}

func TestTasksFromClaudeSessionNoCalls(t *testing.T) {
	tasks, err := TasksFromClaudeSession(strings.NewReader(sessionFixture), "absent")
	if err != nil || len(tasks) != 0 {
		t.Fatalf("tasks %v, err %v, want none", tasks, err)
	}
}

func TestTasksFromClaudeSessionBadLine(t *testing.T) {
	if _, err := TasksFromClaudeSession(strings.NewReader("{not json\n"), "demo"); err == nil {
		t.Fatal("a broken line should be an error that names the line")
	}
}

func TestAnswerSnippetFromStructuredResult(t *testing.T) {
	session := `{"type":"user","message":{"role":"user","content":"Add 19 and 23."}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"mcp__demo__add","input":{"a":19,"b":23}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"{\"sum\":42,\"unit\":\"\",\"ok\":true}"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"The add tool returned 42."}]}}
`
	tasks, err := TasksFromClaudeSession(strings.NewReader(session), "demo")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks %v, err %v", tasks, err)
	}
	if got := tasks[0].Expect.AnswerContains; got != "42" {
		t.Fatalf("answer_contains = %q, want the JSON value the answer repeated", got)
	}
}
