package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/aloki-alok/mctop/internal/eval"
	"github.com/aloki-alok/mctop/internal/spec"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type answerer struct{}

func (answerer) Name() string { return "fake:answerer" }
func (answerer) Next(context.Context, []eval.Message, []eval.ToolDef) (eval.Turn, error) {
	return eval.Turn{Text: "5"}, nil
}

func TestEvaluateStartsEachRunOnAFreshConnection(t *testing.T) {
	var sessions atomic.Int32
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		sessions.Add(1)
		return sdk.NewServer(&sdk.Implementation{Name: "s", Version: "1"}, nil)
	}, nil))
	t.Cleanup(ts.Close)
	suite := &eval.Suite{Server: spec.Server{URL: ts.URL}, Runs: 3, Tasks: []eval.Task{{Name: "five", Prompt: "say 5", MaxSteps: 2, Expect: eval.Expect{AnswerContains: "5"}}}}

	runs, err := evaluate(context.Background(), suite, []eval.Model{answerer{}}, nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 || !runs[2].Pass {
		t.Fatalf("runs = %+v", runs)
	}
	if got := sessions.Load(); got != 3 {
		t.Fatalf("server saw %d sessions, want one per run", got)
	}
}

func TestParseEvalArgsChaos(t *testing.T) {
	a, err := parseEvalArgs([]string{"tasks.yaml", "--model", "openai:x", "--chaos", "timeout,duplicate"})
	if err != nil || len(a.chaos) != 2 || a.chaos[1] != eval.FaultDuplicate {
		t.Fatalf("chaos = %v, %v", a.chaos, err)
	}
	if _, err := parseEvalArgs([]string{"tasks.yaml", "--model", "openai:x", "--chaos", "flood"}); err == nil {
		t.Fatal("an unknown fault should be refused")
	}
}

func TestEvaluateRunsEachFaultAsItsOwnCondition(t *testing.T) {
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		return sdk.NewServer(&sdk.Implementation{Name: "s", Version: "1"}, nil)
	}, nil))
	t.Cleanup(ts.Close)
	suite := &eval.Suite{Server: spec.Server{URL: ts.URL}, Runs: 2, Tasks: []eval.Task{{Name: "five", Prompt: "say 5", MaxSteps: 2, Expect: eval.Expect{AnswerContains: "5"}}}}

	runs, err := evaluate(context.Background(), suite, []eval.Model{answerer{}}, []eval.Fault{eval.FaultTimeout, eval.FaultPartial}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	stats := eval.Summarize(runs, nil).Stats
	if len(stats) != 3 || stats[0].Fault != "" || stats[1].Fault != eval.FaultTimeout || stats[2].Fault != eval.FaultPartial || stats[2].Runs != 2 {
		t.Fatalf("stats = %+v, want none, timeout and partial with 2 runs each", stats)
	}
}

func TestParseEvalArgsBadge(t *testing.T) {
	a, err := parseEvalArgs([]string{"tasks.yaml", "--model", "openai:x", "--badge", "badge.svg"})
	if err != nil || a.badge != "badge.svg" {
		t.Fatalf("badge = %q, %v", a.badge, err)
	}
}
