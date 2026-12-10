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

	runs, err := evaluate(context.Background(), suite, []eval.Model{answerer{}}, io.Discard)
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
