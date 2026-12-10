package eval

import (
	"context"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPollsCountRepeatedIdenticalCalls(t *testing.T) {
	c := connectAddServer(t)
	poller := &scripted{turns: []Turn{
		callAdd(map[string]any{"a": 2, "b": 40}),
		callAdd(map[string]any{"a": 2, "b": 40}),
		callAdd(map[string]any{"a": 2, "b": 40}),
		callAdd(map[string]any{"a": 1, "b": 1}),
		{Text: "42"},
	}}
	run := RunTask(context.Background(), c, poller, Task{Name: "add", Prompt: "p", MaxSteps: 6, Expect: Expect{AnswerContains: "42"}}, 0)
	if run.Polls != 2 {
		t.Fatalf("polls = %d, want 2 repeats of the same call", run.Polls)
	}
	stats := Summarize([]Run{run, {Task: "add", Model: run.Model}}, nil).Stats
	if stats[0].AvgPolls != 1 {
		t.Fatalf("avg polls = %v, want 1", stats[0].AvgPolls)
	}
}

type statusServer struct{ replies []string }

func (s *statusServer) Tools(context.Context) ([]*sdk.Tool, error) {
	return []*sdk.Tool{{Name: "status", InputSchema: map[string]any{"type": "object"}}}, nil
}

func (s *statusServer) Call(context.Context, string, map[string]any) (*sdk.CallToolResult, error) {
	text := s.replies[0]
	s.replies = s.replies[1:]
	return &sdk.CallToolResult{IsError: text == "error", Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil
}

func TestOnlyRepeatsOfAnUnchangedSuccessArePolls(t *testing.T) {
	call := Turn{Calls: []ToolCall{{ID: "1", Name: "status"}}}
	srv := &statusServer{replies: []string{"error", "running", "running", "done"}}
	m := &scripted{turns: []Turn{call, call, call, call, {Text: "done"}}}
	run := RunTask(context.Background(), srv, m, Task{Name: "s", Prompt: "p", MaxSteps: 6, Expect: Expect{AnswerContains: "done"}}, 0)
	if run.Polls != 1 {
		t.Fatalf("polls = %d, want 1: only the second running", run.Polls)
	}
}
