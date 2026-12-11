package spec

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	checkBadArguments(context.Background(), f)
	if strings.Join(f.calls, ",") != "archive_user,get_user" {
		t.Fatalf("called %v, want only the non-destructive tools with a required argument", f.calls)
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
	if r := checkStableList(context.Background(), list("a", "b"), list("a", "c")); r.Pass || !strings.Contains(r.Detail, "c") {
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
	if r := checkOrigin(ctx, originServer(t, true), nil); r == nil || !r.Pass {
		t.Fatalf("a server that returns 403 failed: %+v", r)
	}
	r := checkOrigin(ctx, originServer(t, false), nil)
	if r == nil || r.Pass || !strings.Contains(r.Detail, "NewCrossOriginProtection") {
		t.Fatalf("a server that accepts any Origin passed: %+v", r)
	}
	if r := checkOrigin(ctx, "https://mcp.example.com/mcp", nil); r != nil {
		t.Fatalf("a public URL should be skipped, got %+v", r)
	}
	if r := checkOrigin(ctx, "uvx srv", nil); r != nil {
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
