package eval

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type addIn struct {
	A float64 `json:"a"`
	B float64 `json:"b"`
}

func connectAddServer(t *testing.T) *mcpclient.Client {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "math.add", Description: "Add two numbers."},
		func(_ context.Context, _ *sdk.CallToolRequest, in addIn) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: formatSum(in.A + in.B)}}}, nil, nil
		})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(ts.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := mcpclient.Connect(ctx, ts.URL, mcpclient.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func formatSum(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

type scripted struct {
	turns []Turn
	seen  [][]Message
	tools []ToolDef
}

func (s *scripted) Name() string { return "fake:scripted" }

func (s *scripted) Next(_ context.Context, msgs []Message, tools []ToolDef) (Turn, error) {
	s.seen = append(s.seen, append([]Message(nil), msgs...))
	s.tools = tools
	if len(s.seen) > len(s.turns) {
		return Turn{Text: "I give up."}, nil
	}
	return s.turns[len(s.seen)-1], nil
}

var addTask = Task{Name: "add", Prompt: "What is 2 + 40?", Expect: Expect{Tools: []string{"math.add"}, AnswerContains: "42"}, MaxSteps: 4}

func callAdd(args map[string]any) Turn {
	return Turn{Calls: []ToolCall{{ID: "c1", Name: "math_add", Args: args}}, Usage: Usage{InputTokens: 10, OutputTokens: 5}}
}

func TestRunTaskPassesWhenTheAgentUsesTheToolAndAnswers(t *testing.T) {
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{callAdd(map[string]any{"a": 2, "b": 40}), {Text: "The sum is 42.", Usage: Usage{InputTokens: 20, OutputTokens: 6}}}}

	run := RunTask(context.Background(), c, m, addTask, 0)
	if !run.Pass {
		t.Fatalf("run failed: %+v", run.Failure)
	}
	if len(m.tools) != 1 || m.tools[0].Name != "math_add" {
		t.Fatalf("tools offered to the model = %+v, want one named math_add", m.tools)
	}
	toolMsg := m.seen[1][2]
	if toolMsg.Role != RoleTool || toolMsg.CallID != "c1" || !strings.Contains(toolMsg.Text, "42") {
		t.Fatalf("second turn should carry the tool result, got %+v", toolMsg)
	}
	if run.Steps != 2 || run.Usage.InputTokens != 30 || run.Usage.OutputTokens != 11 {
		t.Fatalf("steps %d usage %+v, want 2 steps and summed usage", run.Steps, run.Usage)
	}
}

func TestRunTaskNamesTheStepEachFailedRunBrokeAt(t *testing.T) {
	c := connectAddServer(t)
	good := callAdd(map[string]any{"a": 2, "b": 40})
	bad := callAdd(map[string]any{"a": "two"})
	wrong := Turn{Calls: []ToolCall{{ID: "x", Name: "subtract"}}}
	cases := []struct {
		name  string
		turns []Turn
		kind  FailKind
		step  int
	}{
		{"answers without the tool", []Turn{{Text: "42"}}, GaveUp, 1},
		{"calls a tool that does not exist", []Turn{wrong, {Text: "42"}}, WrongTool, 1},
		{"bad arguments then answers", []Turn{bad, {Text: "42"}}, ToolError, 1},
		{"bad arguments on the second try", []Turn{{Calls: []ToolCall{{ID: "e", Name: "echo_missing"}}}, bad, bad, {Text: "42"}}, ToolError, 2},
		{"retries bad arguments", []Turn{bad, bad, {Text: "42"}}, ToolError, 1},
		{"wrong answer", []Turn{callAdd(map[string]any{"a": 2, "b": 41}), {Text: "43"}}, WrongAnswer, 2},
		{"never stops calling", []Turn{good, good, good, good}, StepLimit, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := RunTask(context.Background(), c, &scripted{turns: tc.turns}, addTask, 0)
			if run.Pass || run.Failure == nil {
				t.Fatalf("run passed or has no failure: %+v", run)
			}
			if run.Failure.Kind != tc.kind || run.Failure.Step != tc.step {
				t.Fatalf("failure = %+v, want %s at step %d", *run.Failure, tc.kind, tc.step)
			}
			if run.Failure.Detail == "" {
				t.Fatal("failure has no detail")
			}
		})
	}
}

func TestRunTaskPassHasNoFailure(t *testing.T) {
	c := connectAddServer(t)
	run := RunTask(context.Background(), c, &scripted{turns: []Turn{callAdd(map[string]any{"a": 2, "b": 40}), {Text: "42"}}}, addTask, 0)
	if !run.Pass || run.Failure != nil {
		t.Fatalf("pass=%v failure=%+v", run.Pass, run.Failure)
	}
}

func TestSummarizeGivesPassRateAndSpread(t *testing.T) {
	runs := []Run{
		{Task: "add", Model: "m", Pass: true}, {Task: "add", Model: "m", Pass: true}, {Task: "add", Model: "m", Pass: true},
		{Task: "add", Model: "m"}, {Task: "add", Model: "m"},
		{Task: "echo", Model: "m", Pass: true},
	}
	rep := Summarize(runs, nil)
	if len(rep.Stats) != 2 {
		t.Fatalf("stats = %+v, want one per task", rep.Stats)
	}
	add := rep.Stats[0]
	if add.Runs != 5 || add.Passes != 3 || add.Rate != 0.6 {
		t.Fatalf("add = %+v, want 3 of 5", add)
	}
	if math.Abs(add.Low-0.2307) > 0.001 || math.Abs(add.High-0.8824) > 0.001 {
		t.Fatalf("95%% interval = %.4f..%.4f, want 0.2307..0.8824", add.Low, add.High)
	}
}

func TestToolDefsMakeNamesAPISafeAndUnique(t *testing.T) {
	long := strings.Repeat("x", 70)
	defs, toMCP := toolDefs([]*sdk.Tool{{Name: "fs.read"}, {Name: "fs/read"}, {Name: long}})
	got := []string{defs[0].Name, defs[1].Name, defs[2].Name}
	if got[0] != "fs_read" || got[1] != "fs_read_2" || got[2] != strings.Repeat("x", 64) {
		t.Fatalf("names = %v", got)
	}
	if toMCP["fs_read"] != "fs.read" || toMCP["fs_read_2"] != "fs/read" || toMCP[got[2]] != long {
		t.Fatalf("mapping back = %v", toMCP)
	}
}

func TestSummarizeAveragesTokensCostAndTime(t *testing.T) {
	prices := map[string]Price{"m": {Input: 1, Output: 4}}
	runs := []Run{
		{Task: "add", Model: "m", Pass: true, Usage: Usage{InputTokens: 1000, OutputTokens: 100}, Duration: 2 * time.Second},
		{Task: "add", Model: "m", Usage: Usage{InputTokens: 3000, OutputTokens: 300}, Duration: 4 * time.Second},
		{Task: "add", Model: "unpriced", Pass: true, Usage: Usage{InputTokens: 10}, Duration: time.Second},
	}
	rep := Summarize(runs, prices)
	m := rep.Stats[0]
	if m.AvgInputTokens != 2000 || m.AvgOutputTokens != 200 || m.AvgSeconds != 3 {
		t.Fatalf("averages = %+v", m)
	}
	if m.AvgCostUSD == nil || math.Abs(*m.AvgCostUSD-0.0028) > 1e-9 {
		t.Fatalf("cost = %v, want 0.0028 (2000 in at $1/M + 200 out at $4/M)", m.AvgCostUSD)
	}
	if rep.Stats[1].AvgCostUSD != nil {
		t.Fatalf("unpriced model cost = %v, want unknown", *rep.Stats[1].AvgCostUSD)
	}
}
