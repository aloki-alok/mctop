package eval

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aloki-alok/mctop/internal/trace"
	"github.com/aloki-alok/mctop/internal/trace/tracetest"
)

func TestEachRunIsOneTraceWithASpanPerToolCall(t *testing.T) {
	col := &tracetest.Collector{}
	ts := httptest.NewServer(col)
	defer ts.Close()
	tr := trace.New(ts.URL, nil)
	ctx := trace.With(context.Background(), tr)
	c := connectAddServer(t)

	for i := range 2 {
		m := &scripted{turns: []Turn{callAdd(map[string]any{"a": 2, "b": 40}), callAdd(map[string]any{"a": 1, "b": 1}), {Text: "42"}}}
		RunTask(ctx, c, m, addTask, i)
	}
	m := &scripted{turns: []Turn{callAdd(map[string]any{"a": 2, "b": 40}), callAdd(map[string]any{"a": 2, "b": 40}), {Text: "42"}}}
	RunTaskWithFault(ctx, c, m, addTask, 2, FaultTimeout)
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	traces := col.Traces()
	if len(traces) != 3 {
		t.Fatalf("got %d traces, want one per run (3)", len(traces))
	}
	faults := 0
	for id, spans := range traces {
		var root *tracetest.Received
		calls := 0
		for i, s := range spans {
			switch {
			case s.ParentSpanID == "":
				root = &spans[i]
			case s.Name == "tools/call math.add" && s.Attrs["gen_ai.tool.name"] == "math.add":
				calls++
			}
		}
		if root == nil || root.Name != "eval add" || root.Attrs["mctop.eval.task"] != "add" || root.Attrs["mctop.eval.model"] != "fake:scripted" || root.Attrs["mctop.eval.pass"] != true {
			t.Fatalf("trace %s root = %+v", id, root)
		}
		if calls != 2 {
			t.Fatalf("trace %s has %d tool call spans, want 2: %+v", id, calls, spans)
		}
		if root.Attrs["mctop.eval.fault"] == "timeout" {
			faults++
		}
	}
	if faults != 1 {
		t.Fatalf("%d traces carry the chaos fault, want 1", faults)
	}
}

func TestSpansCarryNoToolOutput(t *testing.T) {
	col := &tracetest.Collector{}
	ts := httptest.NewServer(col)
	defer ts.Close()
	tr := trace.New(ts.URL, nil)
	c := connectAddServer(t)
	m := &scripted{turns: []Turn{callAdd(map[string]any{"a": "sk-secret-in-args"}), {Text: "no idea"}}}
	RunTask(trace.With(context.Background(), tr), c, m, addTask, 0)
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	spans := col.Received()
	if len(spans) != 2 {
		t.Fatalf("spans = %+v", spans)
	}
	for _, s := range spans {
		if s.Status != 2 || strings.Contains(s.StatusMessage, "sk-secret") || strings.Contains(s.StatusMessage, "invalid") {
			t.Fatalf("span %s status %d %q leaks tool output", s.Name, s.Status, s.StatusMessage)
		}
	}
}
