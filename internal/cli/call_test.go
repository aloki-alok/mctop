package cli

import (
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCallArgsFollowTheToolSchema(t *testing.T) {
	tool := &sdk.Tool{Name: "echo", InputSchema: map[string]any{
		"properties": map[string]any{
			"text":  map[string]any{"type": "string"},
			"maybe": map[string]any{"type": []any{"string", "null"}},
			"n":     map[string]any{"type": "integer"},
		},
	}}
	args, err := parseToolArgs([]string{"text=240", "maybe=true", "n=5", "free=7"})
	if err != nil {
		t.Fatal(err)
	}
	args = textByType(args, []string{"text=240", "maybe=true", "n=5", "free=7"}, tool)
	want := map[string]any{"text": "240", "maybe": "true", "n": float64(5), "free": float64(7)}
	for k, v := range want {
		if args[k] != v {
			t.Errorf("%s: got %v (%T), want %v (%T)", k, args[k], args[k], v, v)
		}
	}
}

func TestCallJSONArgsAreLeftAlone(t *testing.T) {
	tool := &sdk.Tool{Name: "echo", InputSchema: map[string]any{
		"properties": map[string]any{"text": map[string]any{"type": "string"}},
	}}
	raw := []string{"--json", `{"text":240}`}
	args, _ := parseToolArgs(raw)
	if got := textByType(args, raw, tool)["text"]; got != float64(240) {
		t.Errorf("--json is sent exactly as written, got %v (%T)", got, got)
	}
}
