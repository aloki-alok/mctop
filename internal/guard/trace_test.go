package guard

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aloki-alok/mctop/internal/trace"
	"github.com/aloki-alok/mctop/internal/trace/tracetest"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestEachGuardedCallIsATrace(t *testing.T) {
	col := &tracetest.Collector{}
	cs := httptest.NewServer(col)
	defer cs.Close()
	tr := trace.New(cs.URL, nil)
	srv, err := New(trace.With(context.Background(), tr), &fakeUpstream{tools: upstreamTools()}, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	defer ts.Close()
	sess, err := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "1"}, nil).Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	for _, name := range []string{"search", "delete_repo", "send_sms", "send_sms"} {
		if _, err := sess.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: map[string]any{}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, spans := range col.Traces() {
		if len(spans) != 1 {
			t.Fatalf("want one span per guarded call, got %+v", spans)
		}
		got[spans[0].Name+" "+spans[0].Attrs["mctop.guard.outcome"].(string)]++
	}
	want := map[string]int{"tools/call search called": 1, "tools/call delete_repo dry run": 1, "tools/call send_sms called": 1, "tools/call send_sms repeat": 1}
	if !maps.Equal(got, want) {
		t.Fatalf("spans = %v, want %v", got, want)
	}
}
