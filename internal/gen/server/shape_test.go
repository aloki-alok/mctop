package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/internal/gen/openapi"
	"github.com/aloki-alok/mctop/internal/gen/tool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectGen(t *testing.T, shape Shape) (*sdk.ClientSession, *[]string) {
	t.Helper()
	var hits []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"pets":[{"id":"1","name":"rex"}]}`))
	}))
	t.Cleanup(upstream.Close)
	data, err := os.ReadFile("../../../examples/petstore/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{Doc: doc, Defs: tool.Defs(doc, false, tool.Filter{}), BaseURL: upstream.URL, Timeout: 5 * time.Second, Shape: shape})
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, &hits
}

func toolNames(t *testing.T, cs *sdk.ClientSession) []string {
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	return names
}

func TestEndpointShapeServesOneToolPerOperation(t *testing.T) {
	cs, _ := connectGen(t, ShapeEndpoint)
	if got := toolNames(t, cs); len(got) != 3 {
		t.Fatalf("tools = %v, want 3", got)
	}
}

func TestTaskShapeDispatchesTheActionUpstream(t *testing.T) {
	cs, hits := connectGen(t, ShapeTask)
	if got := toolNames(t, cs); strings.Join(got, ",") != "pets" {
		t.Fatalf("tools = %v, want just pets", got)
	}
	args, _ := json.Marshal(map[string]any{"action": "getPet", "arguments": map[string]any{"petId": "7"}})
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "pets", Arguments: json.RawMessage(args)})
	if err != nil || res.IsError {
		t.Fatalf("call = %+v, %v", res, err)
	}
	if strings.Join(*hits, ";") != "GET /pets/7" {
		t.Fatalf("upstream saw %v, want GET /pets/7", *hits)
	}
}

func TestTaskShapeNamesTheActionsOnAWrongOne(t *testing.T) {
	cs, hits := connectGen(t, ShapeTask)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "pets", Arguments: map[string]any{"action": "deletePet"}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*sdk.TextContent).Text
	if !res.IsError || !strings.Contains(text, "listPets") || len(*hits) != 0 {
		t.Fatalf("result %q (error %v), upstream %v; want an error listing the actions and no upstream call", text, res.IsError, *hits)
	}
}

func TestMissingRequiredArgumentIsRefusedBeforeTheUpstream(t *testing.T) {
	for _, shape := range []Shape{ShapeEndpoint, ShapeTask} {
		cs, hits := connectGen(t, shape)
		name, args := "createPet", map[string]any{"species": "dog"}
		if shape == ShapeTask {
			name, args = "pets", map[string]any{"action": "createPet", "arguments": map[string]any{"species": "dog"}}
		}
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		text := res.Content[0].(*sdk.TextContent).Text
		if !res.IsError || !strings.Contains(text, "name") || len(*hits) != 0 {
			t.Errorf("%s: result %q (error %v), upstream %v; want a refusal naming name", shape, text, res.IsError, *hits)
		}
	}
}

func TestTaskShapeSendsTheBody(t *testing.T) {
	cs, hits := connectGen(t, ShapeTask)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "pets", Arguments: map[string]any{"action": "createPet", "arguments": map[string]any{"name": "Biscuit"}}})
	if err != nil || res.IsError {
		t.Fatalf("call = %+v, %v", res, err)
	}
	if strings.Join(*hits, ";") != "POST /pets" {
		t.Fatalf("upstream saw %v", *hits)
	}
}
