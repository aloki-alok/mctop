package cli

import (
	"encoding/json"
	"github.com/aloki-alok/mctop/mcpclient"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCallPreservesNumberTokens(t *testing.T) {
	const want = `{"id":9007199254740993,"nested":[9223372036854775807,0.1234567890123456789]}`
	for _, raw := range [][]string{
		{"--json", want},
		{"id=9007199254740993", "nested=[9223372036854775807,0.1234567890123456789]"},
	} {
		args, err := parseToolArgs(raw)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(args)
		if err != nil || string(got) != want {
			t.Errorf("%v produced %s, want %s, err %v", raw, got, want, err)
		}
	}
}

func TestCallRejectsTrailingJSON(t *testing.T) {
	if _, err := parseToolArgs([]string{"--json", "{} {}"}); err == nil {
		t.Fatal("accepted two objects")
	}
	args, err := parseToolArgs([]string{"text=123 abc"})
	if err != nil || args["text"] != "123 abc" {
		t.Fatalf("expected literal text, got %v, %v", args, err)
	}
}

func TestCallArgsFollowTheToolSchema(t *testing.T) {
	tool := &sdk.Tool{Name: "echo", InputSchema: map[string]any{
		"properties": map[string]any{
			"text":  map[string]any{"type": "string"},
			"maybe": map[string]any{"type": []any{"string", "null"}},
			"n":     map[string]any{"type": "integer"},
			"opt":   map[string]any{"anyOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "null"}}},
		},
	}}
	args, err := parseToolArgs([]string{"text=240", "maybe=true", "n=5", "free=7", "opt=12"})
	if err != nil {
		t.Fatal(err)
	}
	args = textByType(args, []string{"text=240", "maybe=true", "n=5", "free=7", "opt=12"}, tool)
	want := map[string]any{"text": "240", "maybe": "true", "n": float64(5), "free": float64(7), "opt": "12"}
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

func TestProgressLineReadsAsAStatus(t *testing.T) {
	cases := []struct {
		p    mcpclient.Progress
		want string
	}{
		{mcpclient.Progress{Progress: 2, Total: 3, Message: "Gathering sources"}, "2/3  Gathering sources"},
		{mcpclient.Progress{Progress: 2, Total: 3}, "2/3"},
		{mcpclient.Progress{Progress: 0.5, Total: 1}, "50%"},
		{mcpclient.Progress{Progress: 7}, "7  "},
		{mcpclient.Progress{Progress: 4, Message: "rows"}, "4  rows"},
	}
	for _, c := range cases {
		if got := progressLine(c.p); got != strings.TrimSpace(c.want) {
			t.Errorf("progressLine(%+v) = %q, want %q", c.p, got, strings.TrimSpace(c.want))
		}
	}
}
