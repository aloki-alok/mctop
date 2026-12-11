package spec

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSchemaDiffNamesTheChangedField(t *testing.T) {
	want := map[string]any{
		"type":       "object",
		"properties": map[string]any{"count": map[string]any{"type": "integer"}, "q": map[string]any{"type": "string"}},
		"required":   []any{"q"},
	}
	got := map[string]any{
		"type":       "object",
		"properties": map[string]any{"count": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer"}},
		"required":   []any{"q"},
	}
	diffs, err := SchemaDiff(want, got)
	if err != nil {
		t.Fatal(err)
	}
	wantDiffs := []string{
		`properties.count.type: was "integer", now "string"`,
		"properties.limit: added",
		"properties.q: removed",
	}
	if strings.Join(diffs, "\n") != strings.Join(wantDiffs, "\n") {
		t.Fatalf("diffs =\n%s\nwant\n%s", strings.Join(diffs, "\n"), strings.Join(wantDiffs, "\n"))
	}
}

func TestSchemaDiffIgnoresNumberEncoding(t *testing.T) {
	diffs, err := SchemaDiff(map[string]any{"maximum": 10}, map[string]any{"maximum": 10.0})
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Fatalf("diffs = %v, want none", diffs)
	}
}

type addArgs struct {
	A int `json:"a"`
	B int `json:"b"`
}

func TestRunFailsWhenAToolSchemaDrifts(t *testing.T) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "add"},
		func(_ context.Context, _ *sdk.CallToolRequest, _ addArgs) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "ok"}}}, nil, nil
		})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := mcpclient.Connect(ctx, ts.URL, mcpclient.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	tools, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := normalize(tools[0].InputSchema)
	if err != nil {
		t.Fatal(err)
	}

	same := Run(ctx, c, schemasOnly(map[string]any{"add": pinned}), nil)
	if len(same) != 1 || !same[0].Pass {
		t.Fatalf("unchanged schema: %+v, want one pass", same)
	}

	props := pinned.(map[string]any)["properties"].(map[string]any)
	props["b"] = map[string]any{"type": "string"}
	drifted := Run(ctx, c, schemasOnly(map[string]any{"add": pinned}), nil)
	if len(drifted) != 1 || drifted[0].Pass {
		t.Fatalf("drifted schema: %+v, want one fail", drifted)
	}
	if !strings.Contains(drifted[0].Detail, "properties.b.type") {
		t.Fatalf("detail %q does not name the changed field", drifted[0].Detail)
	}

	missing := Run(ctx, c, schemasOnly(map[string]any{"gone": pinned}), nil)
	if len(missing) != 1 || missing[0].Pass {
		t.Fatalf("schema for a missing tool: %+v, want one fail", missing)
	}
}

func TestSchemaDiffTreatsRequiredAsASet(t *testing.T) {
	want := map[string]any{"required": []any{"a", "b"}}
	got := map[string]any{"required": []any{"b", "a"}}
	diffs, err := SchemaDiff(want, got)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Fatalf("diffs = %v, want none for a reordered required list", diffs)
	}
	diffs, _ = SchemaDiff(want, map[string]any{"required": []any{"a"}})
	if len(diffs) != 1 {
		t.Fatalf("diffs = %v, want one for a dropped required field", diffs)
	}
}

func schemasOnly(schemas map[string]any) *Spec {
	off := false
	return &Spec{Expect: Expect{Schemas: schemas}, Checks: Checks{BadArguments: &off, ResourceLinks: &off, StableList: &off, Origin: &off}}
}
