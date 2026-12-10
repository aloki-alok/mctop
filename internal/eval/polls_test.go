package eval

import (
	"context"
	"testing"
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
