package eval

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/internal/spec"
	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type bookIn struct {
	Slot string `json:"slot"`
}

func connectBookingServer(t *testing.T, keepWrites bool) *mcpclient.Client {
	t.Helper()
	var mu sync.Mutex
	var booked []string
	srv := sdk.NewServer(&sdk.Implementation{Name: "bookings", Version: "1"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "book", Description: "Book a slot."},
		func(_ context.Context, _ *sdk.CallToolRequest, in bookIn) (*sdk.CallToolResult, any, error) {
			if keepWrites {
				mu.Lock()
				booked = append(booked, in.Slot)
				mu.Unlock()
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "booked " + in.Slot}}}, nil, nil
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "list_bookings", Description: "List booked slots."},
		func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			mu.Lock()
			defer mu.Unlock()
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "slots: " + strings.Join(booked, ",")}}}, nil, nil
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

var bookTask = Task{
	Name: "book", Prompt: "Book the 15:00 slot.", MaxSteps: 4,
	Expect: Expect{Tools: []string{"book"}, Check: &spec.Call{Tool: "list_bookings", Assert: spec.Assert{Contains: "15:00"}}},
}

func bookingAgent() *scripted {
	return &scripted{turns: []Turn{
		{Calls: []ToolCall{{ID: "c1", Name: "book", Args: map[string]any{"slot": "15:00"}}}},
		{Text: "Done, the 15:00 slot is booked."},
	}}
}

func TestCheckFailsAClaimedSuccessOnAServerThatDropsWrites(t *testing.T) {
	run := RunTask(context.Background(), connectBookingServer(t, false), bookingAgent(), bookTask, 0)
	if run.Pass || run.Failure == nil || run.Failure.Kind != ClaimedSuccess {
		t.Fatalf("run = %+v, want a claimed success failure", run.Failure)
	}
	if !strings.Contains(run.Failure.Detail, "list_bookings") {
		t.Fatalf("detail %q should name the check tool", run.Failure.Detail)
	}
}

func TestCheckPassesWhenTheServerKeptTheWrite(t *testing.T) {
	run := RunTask(context.Background(), connectBookingServer(t, true), bookingAgent(), bookTask, 0)
	if !run.Pass {
		t.Fatalf("run failed: %+v", run.Failure)
	}
}

func TestCheckRunsOnlyAfterTheAgentPasses(t *testing.T) {
	quitter := &scripted{turns: []Turn{{Text: "I cannot book that."}}}
	run := RunTask(context.Background(), connectBookingServer(t, true), quitter, bookTask, 0)
	if run.Failure == nil || run.Failure.Kind != GaveUp {
		t.Fatalf("run = %+v, want gave up, not a check failure", run.Failure)
	}
}

func TestCheckLoadsFromYAML(t *testing.T) {
	path := t.TempDir() + "/tasks.yaml"
	body := "server:\n  url: http://x/mcp\ntasks:\n  - name: book\n    prompt: Book 15:00.\n    expect:\n      tools: [book]\n      check:\n        tool: list_bookings\n        assert:\n          contains: \"15:00\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c := s.Tasks[0].Expect.Check; c == nil || c.Tool != "list_bookings" || c.Assert.Contains != "15:00" {
		t.Fatalf("check = %+v", c)
	}
}

func TestCheckThatPassesBeforeTheAgentActsProvesNothing(t *testing.T) {
	srv := connectBookingServer(t, true)
	if first := RunTask(context.Background(), srv, bookingAgent(), bookTask, 0); !first.Pass {
		t.Fatalf("first run failed: %+v", first.Failure)
	}
	liar := &scripted{turns: []Turn{
		{Calls: []ToolCall{{ID: "c1", Name: "book", Args: map[string]any{"slot": "09:00"}}}},
		{Text: "Done, the 15:00 slot is booked."},
	}}
	run := RunTask(context.Background(), srv, liar, bookTask, 1)
	if run.Pass || run.Failure == nil || run.Failure.Kind != Errored || !strings.Contains(run.Failure.Detail, "before") {
		t.Fatalf("run = %+v, want an error saying the check passed before the agent acted", run.Failure)
	}
}

func TestCheckNeedsATool(t *testing.T) {
	path := t.TempDir() + "/tasks.yaml"
	body := "server:\n  url: http://x/mcp\ntasks:\n  - name: book\n    prompt: Book 15:00.\n    expect:\n      tools: [book]\n      check: {}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "check") {
		t.Fatalf("err = %v, want a check without a tool refused", err)
	}
}

func TestResetRunsBeforeEachRun(t *testing.T) {
	marker := t.TempDir() + "/reset-ran"
	task := bookTask
	task.Reset = "touch " + marker
	run := RunTask(context.Background(), connectBookingServer(t, true), bookingAgent(), task, 0)
	if !run.Pass {
		t.Fatalf("run failed: %+v", run.Failure)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("reset did not run: %v", err)
	}
}

func TestFailedResetErrorsTheRunBeforeTheAgentActs(t *testing.T) {
	agent := bookingAgent()
	task := bookTask
	task.Reset = "echo repo locked >&2; exit 3"
	run := RunTask(context.Background(), connectBookingServer(t, true), agent, task, 0)
	if run.Pass || run.Failure == nil || run.Failure.Kind != Errored {
		t.Fatalf("run = %+v, want an error", run.Failure)
	}
	if !strings.Contains(run.Failure.Detail, "repo locked") {
		t.Fatalf("detail %q should carry the reset output", run.Failure.Detail)
	}
	if run.Steps != 0 {
		t.Fatalf("agent took %d steps after a failed reset", run.Steps)
	}
}

func TestCancelledResetDoesNotWaitForItsChildren(t *testing.T) {
	task := bookTask
	task.Reset = "sleep 10 | cat"
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	run := RunTask(ctx, connectBookingServer(t, true), bookingAgent(), task, 0)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("reset held the run for %s after its context ended", took)
	}
	if run.Failure == nil || run.Failure.Kind != Errored {
		t.Fatalf("run = %+v, want an error", run.Failure)
	}
}
