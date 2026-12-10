package eval

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func runCodeTurn(code string) Turn {
	return Turn{Calls: []ToolCall{{ID: "c1", Name: "run_code", Args: map[string]any{"code": code}}}}
}

func TestCodeModeOffersOneToolWithTypedDeclarations(t *testing.T) {
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{{Text: "nothing"}}}
	RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode})
	if len(m.tools) != 1 || m.tools[0].Name != "run_code" {
		t.Fatalf("offered %+v, want only run_code", m.tools)
	}
	if d := m.tools[0].Description; !strings.Contains(d, "- math_add({a: number; b: number}) returns string") || !strings.Contains(d, "Add two numbers.") {
		t.Fatalf("declarations missing from:\n%s", d)
	}
}

func TestCodeModePassesWhenTheCodeCallsTheTool(t *testing.T) {
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{runCodeTurn("const r = math_add({a: 2, b: 40}); console.log('sum', r)"), {Text: "It is 42."}}}
	run := RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode})
	if !run.Pass || run.Mode != ModeCode {
		t.Fatalf("run %+v failed: %+v", run, run.Failure)
	}
	if got := m.seen[1][len(m.seen[1])-1]; got.Role != RoleTool || !strings.Contains(got.Text, "sum 42") || got.IsError {
		t.Fatalf("code output = %+v", got)
	}
}

func TestCodeModeWithoutTheToolFailsTheExpectation(t *testing.T) {
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{runCodeTurn("console.log(2 + 40)"), {Text: "42"}}}
	if run := RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode}); run.Pass || run.Failure.Kind != GaveUp {
		t.Fatalf("run = %+v, want gave up: the code never called math.add", run.Failure)
	}
}

func TestAThrowingToolOrScriptIsAnErrorResult(t *testing.T) {
	c := connectAddServer(t)
	for code, want := range map[string]string{"math_add({a: 'x'})": "math_add", "throw new Error('boom')": "boom", "require('fs')": "require is not defined", "this is not code": "SyntaxError"} {
		m := &scripted{turns: []Turn{runCodeTurn(code), {Text: "done"}}}
		RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode})
		if got := m.seen[1][len(m.seen[1])-1]; !got.IsError || !strings.Contains(got.Text, want) {
			t.Errorf("%q gave %+v, want an error result naming %q", code, got, want)
		}
	}
}

func TestRunawayCodeIsStopped(t *testing.T) {
	defer func(d time.Duration) { codeTimeout = d }(codeTimeout)
	codeTimeout = 100 * time.Millisecond
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{runCodeTurn("while (true) {}"), {Text: "done"}}}
	start := time.Now()
	RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode})
	if got := m.seen[1][len(m.seen[1])-1]; !got.IsError || !strings.Contains(got.Text, "stopped") || time.Since(start) > 5*time.Second {
		t.Fatalf("result %+v after %v", got, time.Since(start))
	}
}

func TestModesAreSeparateRowsAndBaselines(t *testing.T) {
	runs := []Run{{Task: "a", Model: "m", Pass: true}, {Task: "a", Model: "m", Mode: ModeCode}}
	stats := Summarize(runs, nil).Stats
	if len(stats) != 2 || stats[1].Mode != ModeCode || stats[1].Passes != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if regs := Compare(stats, []Stat{{Task: "a", Model: "m", Mode: ModeCode, Rate: 0}}, Limits{}); len(regs) != 0 {
		t.Fatalf("code mode was compared with tool mode: %+v", regs)
	}
}

func TestACatastrophicRegexIsStopped(t *testing.T) {
	defer func(d time.Duration) { codeTimeout = d }(codeTimeout)
	codeTimeout = 200 * time.Millisecond
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{runCodeTurn("/(a+)+$/.test('a'.repeat(40) + '!')"), {Text: "done"}}}
	start := time.Now()
	RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode})
	if got := m.seen[1][len(m.seen[1])-1]; !got.IsError || time.Since(start) > 10*time.Second {
		t.Fatalf("result %+v after %v; want an error within the time limit", got, time.Since(start))
	}
}

func TestCodeNamesAreValidIdentifiersThatShadowNoGlobal(t *testing.T) {
	names := codeNames([]ToolDef{{Name: "get-user"}, {Name: "console"}, {Name: "2fa"}, {Name: "get_user"}, {Name: "enum"}, {Name: "await"}, {Name: "BigInt"}})
	want := []string{"get_user", "console_tool", "_2fa", "get_user_2", "enum_tool", "await_tool", "BigInt_tool"}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
}

func TestArgumentsFollowJSONStringify(t *testing.T) {
	c := connectAddServer(t)
	for code, want := range map[string]string{
		"math_add({a: 2, b: 40, c: undefined})":           "42",
		"const o = {a: 1, b: 2}; o.self = o; math_add(o)": "plain JSON",
		"math_add(function () {})":                        "not a JSON object",
	} {
		m := &scripted{turns: []Turn{runCodeTurn(code), {Text: "done"}}}
		RunTaskWith(context.Background(), c, m, addTask, 0, Options{Mode: ModeCode})
		if got := m.seen[1][len(m.seen[1])-1]; !strings.Contains(got.Text, want) {
			t.Errorf("%q gave %q, want it to contain %q", code, got.Text, want)
		}
	}
}

func TestTSTypeCoversUnionsAndQuotedNames(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"user-id": map[string]any{"type": "string"},
		"limit":   map[string]any{"type": []any{"integer", "null"}},
		"target":  map[string]any{"anyOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "number"}}},
	}, "required": []any{"user-id"}}
	if got, want := tsType(schema), `{limit?: number | null; target?: string | number; "user-id": string}`; got != want {
		t.Fatalf("tsType = %s\nwant      %s", got, want)
	}
}
