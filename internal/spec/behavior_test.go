package spec

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"
)

type fakeSession struct {
	tools    []*sdk.Tool
	reply    func(name string, args map[string]any) (*sdk.CallToolResult, error)
	readable map[string]bool
	calls    []string
}

func (f *fakeSession) Tools(context.Context) ([]*sdk.Tool, error) { return f.tools, nil }

func (f *fakeSession) Call(_ context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	f.calls = append(f.calls, name)
	return f.reply(name, args)
}

func (f *fakeSession) ReadResource(_ context.Context, uri string) (*sdk.ReadResourceResult, error) {
	if f.readable[uri] {
		return &sdk.ReadResourceResult{}, nil
	}
	return nil, errors.New("resource not found")
}

func requiredTool(name string, ann *sdk.ToolAnnotations) *sdk.Tool {
	return &sdk.Tool{Name: name, Annotations: ann, InputSchema: map[string]any{
		"type": "object", "required": []any{"id"},
		"properties": map[string]any{"id": map[string]any{"type": "string"}},
	}}
}

func readOnly() *sdk.ToolAnnotations { return &sdk.ToolAnnotations{ReadOnlyHint: true} }

func toolError(string, map[string]any) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "id is required"}}}, nil
}

func TestBadArgumentsMustComeBackAsToolErrors(t *testing.T) {
	good := &fakeSession{tools: []*sdk.Tool{requiredTool("get_user", readOnly())}, reply: toolError}
	if r := checkBadArguments(context.Background(), good); !r.Pass {
		t.Fatalf("isError reply failed: %+v", r)
	}

	protocol := &fakeSession{tools: []*sdk.Tool{requiredTool("get_user", readOnly())}, reply: func(string, map[string]any) (*sdk.CallToolResult, error) {
		return nil, errors.New("calling \"tools/call\": invalid params")
	}}
	if r := checkBadArguments(context.Background(), protocol); r.Pass || !strings.Contains(r.Detail, "get_user") {
		t.Fatalf("protocol error passed: %+v", r)
	}

	accepted := &fakeSession{tools: []*sdk.Tool{requiredTool("get_user", readOnly())}, reply: func(string, map[string]any) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{}, nil
	}}
	if r := checkBadArguments(context.Background(), accepted); r.Pass {
		t.Fatalf("a call missing a required argument succeeded and passed: %+v", r)
	}
}

func TestBadArgumentsNeverCallToolsThatMayChangeData(t *testing.T) {
	no := false
	f := &fakeSession{reply: toolError, tools: []*sdk.Tool{
		requiredTool("delete_user", nil),
		requiredTool("update_user", &sdk.ToolAnnotations{}),
		requiredTool("archive_user", &sdk.ToolAnnotations{DestructiveHint: &no}),
		requiredTool("get_user", readOnly()),
		{Name: "list_users", Annotations: readOnly(), InputSchema: map[string]any{"type": "object"}},
	}}
	defaulted := requiredTool("get_page", readOnly())
	defaulted.InputSchema.(map[string]any)["properties"].(map[string]any)["id"].(map[string]any)["default"] = "home"
	f.tools = append(f.tools, defaulted)
	checkBadArguments(context.Background(), f)
	if strings.Join(f.calls, ",") != "get_user" {
		t.Fatalf("called %v, want only read-only tools whose required argument has no default", f.calls)
	}
}

func TestBadArgumentsReportsRunningOutOfTime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeSession{tools: []*sdk.Tool{requiredTool("get_user", readOnly())}, reply: func(string, map[string]any) (*sdk.CallToolResult, error) {
		return nil, context.Canceled
	}}
	if r := checkBadArguments(ctx, f); r.Pass || strings.Contains(r.Detail, "protocol error") || !strings.Contains(r.Detail, "time") {
		t.Fatalf("an expired context was blamed on the server: %+v", r)
	}
}

func TestResourceLinksMustOpen(t *testing.T) {
	f := &fakeSession{readable: map[string]bool{"file:///ok.txt": true}}
	links := []*sdk.ResourceLink{{URI: "file:///ok.txt"}, {URI: "file:///gone.txt"}}
	r := checkResourceLinks(context.Background(), f, links)
	if r == nil || r.Pass || !strings.Contains(r.Detail, "file:///gone.txt") || strings.Contains(r.Detail, "ok.txt") {
		t.Fatalf("result %+v, want a failure naming only gone.txt", r)
	}
	if r := checkResourceLinks(context.Background(), f, links[:1]); r == nil || !r.Pass {
		t.Fatalf("an openable link failed: %+v", r)
	}
	if r := checkResourceLinks(context.Background(), f, nil); r != nil {
		t.Fatalf("no links should give no result, got %+v", r)
	}
}

func TestToolListsMustMatchAcrossConnections(t *testing.T) {
	list := func(names ...string) *fakeSession {
		f := &fakeSession{}
		for _, n := range names {
			f.tools = append(f.tools, &sdk.Tool{Name: n})
		}
		return f
	}
	if r := checkStableList(context.Background(), list("a", "b"), list("a", "b")); !r.Pass {
		t.Fatalf("same list failed: %+v", r)
	}
	if r := checkStableList(context.Background(), list("a", "b"), list("b", "a")); r.Pass || !strings.Contains(r.Detail, "order") {
		t.Fatalf("reordered list passed: %+v", r)
	}
	if r := checkStableList(context.Background(), list("alpha", "beta"), list("alpha", "zeta")); r.Pass || !strings.Contains(r.Detail, "zeta") || strings.Contains(r.Detail, "different order") {
		t.Fatalf("different set passed: %+v", r)
	}
}

func originServer(t *testing.T, protect bool) string {
	t.Helper()
	var handler http.Handler = sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		return sdk.NewServer(&sdk.Implementation{Name: "origin", Version: "1"}, nil)
	}, &sdk.StreamableHTTPOptions{Stateless: true})
	if protect {
		handler = http.NewCrossOriginProtection().Handler(handler)
	}
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestAForeignOriginMustGet403(t *testing.T) {
	ctx := context.Background()
	if r := checkOrigin(ctx, originServer(t, true), nil, false); r == nil || !r.Pass {
		t.Fatalf("a server that returns 403 failed: %+v", r)
	}
	r := checkOrigin(ctx, originServer(t, false), nil, false)
	if r == nil || r.Pass || !strings.Contains(r.Detail, "NewCrossOriginProtection") {
		t.Fatalf("a server that accepts any Origin passed: %+v", r)
	}
	if r := checkOrigin(ctx, "https://mcp.example.com/mcp", nil, false); r != nil {
		t.Fatalf("a public URL should be skipped, got %+v", r)
	}
	if r := checkOrigin(ctx, sseServer(t), nil, true); r != nil {
		t.Fatalf("an HTTP+SSE target should be skipped, got %+v", r)
	}
	if r := checkOrigin(ctx, statusServer(t, http.StatusUnauthorized), nil, false); r != nil {
		t.Fatalf("a server that wants a login first says nothing about Origin, got %+v", r)
	}
	if r := checkOrigin(ctx, "uvx srv", nil, false); r != nil {
		t.Fatalf("a stdio target should be skipped, got %+v", r)
	}
}

func TestEveryCheckIsOnUntilASpecTurnsItOff(t *testing.T) {
	var s Spec
	if err := yaml.Unmarshal([]byte("server: {command: x}\nchecks:\n  origin: false\n"), &s); err != nil {
		t.Fatal(err)
	}
	if !s.Checks.on(s.Checks.BadArguments) || !s.Checks.on(s.Checks.StableList) || !s.Checks.on(s.Checks.ResourceLinks) || s.Checks.on(s.Checks.Origin) {
		t.Fatalf("checks %+v: want all on except origin", s.Checks)
	}
}

func sseServer(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(sdk.NewSSEHandler(func(*http.Request) *sdk.Server {
		return sdk.NewServer(&sdk.Implementation{Name: "sse", Version: "1"}, nil)
	}, nil))
	t.Cleanup(ts.Close)
	return ts.URL
}

func statusServer(t *testing.T, code int) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestRunAddsTheBehaviorChecks(t *testing.T) {
	url := originServer(t, true)
	ctx := context.Background()
	c, err := mcpclient.Connect(ctx, url, mcpclient.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	reconnects := 0
	results := Run(ctx, c, &Spec{Server: Server{URL: url}}, func(ctx context.Context) (*mcpclient.Client, error) {
		reconnects++
		return mcpclient.Connect(ctx, url, mcpclient.Options{})
	})
	var got []string
	for _, r := range results {
		got = append(got, r.Name)
		if !r.Pass {
			t.Errorf("%s failed: %s", r.Name, r.Detail)
		}
	}
	want := "bad arguments come back as tool errors,tool list is the same on a second connection,a foreign Origin gets 403"
	if strings.Join(got, ",") != want || reconnects != 1 {
		t.Fatalf("results %v after %d reconnects, want %s after 1", got, reconnects, want)
	}
}
