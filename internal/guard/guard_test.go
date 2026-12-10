package guard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeUpstream struct {
	tools []*sdk.Tool
	delay time.Duration
	calls atomic.Int32
	mu    sync.Mutex
	seen  []string
}

func (f *fakeUpstream) Tools(context.Context) ([]*sdk.Tool, error) { return f.tools, nil }

func (f *fakeUpstream) Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	n := f.calls.Add(1)
	f.mu.Lock()
	f.seen = append(f.seen, name)
	f.mu.Unlock()
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: fmt.Sprintf("%s done (call %d)", name, n)}}}, nil
}

func upstreamTools() []*sdk.Tool {
	obj := map[string]any{"type": "object"}
	return []*sdk.Tool{
		{Name: "search", InputSchema: obj, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}},
		{Name: "send_sms", InputSchema: obj, Annotations: &sdk.ToolAnnotations{DestructiveHint: ptr(false)}},
		{Name: "delete_repo", InputSchema: obj, Annotations: &sdk.ToolAnnotations{DestructiveHint: ptr(true)}},
	}
}

func ptr[T any](v T) *T { return &v }

func serve(t *testing.T, up *fakeUpstream, cfg Config) string {
	t.Helper()
	srv, err := New(context.Background(), up, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(ts.Close)
	return ts.URL
}

func agent(t *testing.T, url string) *sdk.ClientSession {
	t.Helper()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "1"}, nil).Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: url}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, ctx context.Context, cs *sdk.ClientSession, tool string, args map[string]any) (string, bool, error) {
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", false, err
	}
	return res.Content[0].(*sdk.TextContent).Text, res.IsError, nil
}

func TestTwoAgentsSharingABudgetStopAtIt(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools()}
	url := serve(t, up, Config{BudgetUSD: 1, Prices: map[string]float64{"send_sms": 0.30}})
	a, b := agent(t, url), agent(t, url)
	ok := 0
	var refusal string
	for i := range 6 {
		cs := a
		if i%2 == 1 {
			cs = b
		}
		text, isErr, err := call(t, context.Background(), cs, "send_sms", map[string]any{"to": fmt.Sprint(i)})
		if err != nil {
			t.Fatal(err)
		}
		if isErr {
			refusal = text
			continue
		}
		ok++
	}
	if ok != 3 || up.calls.Load() != 3 {
		t.Fatalf("%d calls passed and %d reached the server, want 3 and 3 ($0.90 of $1)", ok, up.calls.Load())
	}
	if !strings.Contains(refusal, "budget") || !strings.Contains(refusal, "$0.90") {
		t.Fatalf("refusal = %q, want it to name the budget and the $0.90 spent", refusal)
	}
}

func TestFreeToolsKeepWorkingAfterTheBudgetIsSpent(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools()}
	cs := agent(t, serve(t, up, Config{BudgetUSD: 0.5, Prices: map[string]float64{"send_sms": 0.5}}))
	if _, isErr, _ := call(t, context.Background(), cs, "send_sms", map[string]any{"to": "1"}); isErr {
		t.Fatal("first paid call should pass")
	}
	if _, isErr, _ := call(t, context.Background(), cs, "search", map[string]any{"q": "x"}); isErr {
		t.Fatal("a free tool should still work")
	}
}

func TestAWriteRetriedAfterATimeoutRunsOnce(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools(), delay: 300 * time.Millisecond}
	cs := agent(t, serve(t, up, Config{}))
	args := map[string]any{"to": "+15550100", "body": "hi"}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	_, _, err := call(t, ctx, cs, "send_sms", args)
	cancel()
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first call err = %v, want the agent's own timeout", err)
	}
	text, isErr, err := call(t, context.Background(), cs, "send_sms", args)
	if err != nil || isErr {
		t.Fatalf("retry = %q, %v, %v", text, isErr, err)
	}
	if got := up.calls.Load(); got != 1 {
		t.Fatalf("the server ran the write %d times, want once", got)
	}
	if !strings.Contains(text, "call 1") {
		t.Fatalf("retry result %q, want the first call's result", text)
	}
}

func TestDifferentWritesAndReadsAreNotDeduplicated(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools()}
	cs := agent(t, serve(t, up, Config{}))
	for _, c := range []struct {
		tool string
		args map[string]any
	}{{"send_sms", map[string]any{"to": "1"}}, {"send_sms", map[string]any{"to": "2"}}, {"search", map[string]any{"q": "a"}}, {"search", map[string]any{"q": "a"}}} {
		if _, isErr, err := call(t, context.Background(), cs, c.tool, c.args); err != nil || isErr {
			t.Fatalf("%s: %v", c.tool, err)
		}
	}
	if got := up.calls.Load(); got != 4 {
		t.Fatalf("server saw %d calls, want 4", got)
	}
}

func TestDestructiveToolsAreDryRunUnlessAllowed(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools()}
	cs := agent(t, serve(t, up, Config{}))
	text, isErr, err := call(t, context.Background(), cs, "delete_repo", map[string]any{"repo": "prod"})
	if err != nil || isErr || !strings.Contains(text, "dry run") || !strings.Contains(text, "prod") || up.calls.Load() != 0 {
		t.Fatalf("result %q (error %v), server calls %d; want a dry run that names the args and never reaches the server", text, isErr, up.calls.Load())
	}

	up2 := &fakeUpstream{tools: upstreamTools()}
	cs2 := agent(t, serve(t, up2, Config{AllowDestructive: []string{"delete_repo"}}))
	if _, _, err := call(t, context.Background(), cs2, "delete_repo", map[string]any{"repo": "prod"}); err != nil || up2.calls.Load() != 1 {
		t.Fatalf("an allowed destructive tool should reach the server, calls %d, err %v", up2.calls.Load(), err)
	}
}

func TestToolListMatchesTheUpstream(t *testing.T) {
	cs := agent(t, serve(t, &fakeUpstream{tools: upstreamTools()}, Config{}))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(res.Tools) != 3 {
		t.Fatalf("tools = %v, %v", res, err)
	}
}

type flakyUpstream struct {
	fakeUpstream
	failFirst atomic.Bool
}

func (f *flakyUpstream) Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	res, err := f.fakeUpstream.Call(ctx, name, args)
	if f.failFirst.CompareAndSwap(true, false) {
		return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "upstream 503"}}}, nil
	}
	return res, err
}

func TestAFailedWriteCanBeRetried(t *testing.T) {
	up := &flakyUpstream{fakeUpstream: fakeUpstream{tools: upstreamTools()}}
	up.failFirst.Store(true)
	srv, err := New(context.Background(), up, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(ts.Close)
	c := agent(t, ts.URL)
	args := map[string]any{"to": "1"}
	if _, isErr, _ := call(t, context.Background(), c, "send_sms", args); !isErr {
		t.Fatal("first call should carry the upstream error")
	}
	if text, isErr, _ := call(t, context.Background(), c, "send_sms", args); isErr || !strings.Contains(text, "call 2") {
		t.Fatalf("retry = %q (error %v), want a fresh call that succeeds", text, isErr)
	}
}

func TestExpiredWritesAreForgotten(t *testing.T) {
	g := &guard{up: &fakeUpstream{tools: upstreamTools()}, cfg: Config{DedupeWindow: 20 * time.Millisecond}, flights: map[string]*flight{}}
	for i := range 5 {
		if _, _, err := g.once(context.Background(), "s1", "send_sms", map[string]any{"to": fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(30 * time.Millisecond)
	if _, _, err := g.once(context.Background(), "s1", "send_sms", map[string]any{"to": "fresh"}); err != nil {
		t.Fatal(err)
	}
	if n := len(g.flights); n != 1 {
		t.Fatalf("%d writes remembered, want only the fresh one", n)
	}
}

func TestTwoAgentsSendingTheSameWriteBothRun(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools()}
	url := serve(t, up, Config{})
	args := map[string]any{"to": "+15550100", "body": "standup in 5"}
	for _, cs := range []*sdk.ClientSession{agent(t, url), agent(t, url)} {
		if _, isErr, err := call(t, context.Background(), cs, "send_sms", args); err != nil || isErr {
			t.Fatal(err)
		}
	}
	if got := up.calls.Load(); got != 2 {
		t.Fatalf("server ran %d writes, want one per agent", got)
	}
}

func TestUnannotatedToolsAreDestructiveByTheSpec(t *testing.T) {
	up := &fakeUpstream{tools: []*sdk.Tool{{Name: "mystery", InputSchema: map[string]any{"type": "object"}}}}
	cs := agent(t, serve(t, up, Config{}))
	text, _, err := call(t, context.Background(), cs, "mystery", nil)
	if err != nil || !strings.Contains(text, "dry run") || up.calls.Load() != 0 {
		t.Fatalf("result %q, calls %d; a tool with no hints is destructive per the MCP spec", text, up.calls.Load())
	}
}

func TestAFailedCallIsRefunded(t *testing.T) {
	up := &flakyUpstream{fakeUpstream: fakeUpstream{tools: upstreamTools()}}
	up.failFirst.Store(true)
	srv, err := New(context.Background(), up, Config{BudgetUSD: 0.5, Prices: map[string]float64{"send_sms": 0.5}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(ts.Close)
	c := agent(t, ts.URL)
	if _, isErr, _ := call(t, context.Background(), c, "send_sms", map[string]any{"to": "1"}); !isErr {
		t.Fatal("first call should fail upstream")
	}
	if text, isErr, _ := call(t, context.Background(), c, "send_sms", map[string]any{"to": "1"}); isErr {
		t.Fatalf("retry = %q; a failed call should not use up the budget", text)
	}
}

func TestTheWindowStartsWhenTheWriteFinishes(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools(), delay: 100 * time.Millisecond}
	g := &guard{up: up, cfg: Config{DedupeWindow: 50 * time.Millisecond}, flights: map[string]*flight{}}
	args := map[string]any{"to": "1"}
	if _, _, err := g.once(context.Background(), "s1", "send_sms", args); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.once(context.Background(), "s1", "send_sms", args); err != nil {
		t.Fatal(err)
	}
	if got := up.calls.Load(); got != 1 {
		t.Fatalf("a retry right after a slow write ran it %d times, want once", got)
	}
}

func TestNewRefusesConfigNamesTheServerLacks(t *testing.T) {
	up := &fakeUpstream{tools: upstreamTools()}
	_, err := New(context.Background(), up, Config{BudgetUSD: 1, Prices: map[string]float64{"sendsms": 0.5}, AllowDestructive: []string{"delet_repo"}})
	if err == nil || !strings.Contains(err.Error(), "sendsms") || !strings.Contains(err.Error(), "delet_repo") {
		t.Fatalf("err = %v, want both unknown names", err)
	}
}
