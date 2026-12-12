package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func typedInput(name, typ, val string) formInput {
	ti := textinput.New()
	ti.SetValue(val)
	return formInput{arg: Arg{Name: name, Type: typ}, input: ti}
}

func TestStringFieldsStayStrings(t *testing.T) {
	args := collectArgs([]formInput{
		typedInput("zip", "string", "02139"),
		typedInput("text", "string", "240"),
		typedInput("flag", "string", "true"),
		typedInput("count", "integer", "5"),
		typedInput("on", "boolean", "true"),
		typedInput("tags", "array", `["a","b"]`),
		typedInput("loose", "", "7"),
		typedInput("either", "string or null", "42"),
	})
	want := map[string]any{"zip": "02139", "text": "240", "flag": "true", "count": float64(5), "on": true, "loose": float64(7), "either": "42"}
	for k, v := range want {
		if args[k] != v {
			t.Errorf("%s: got %v (%T), want %v (%T)", k, args[k], args[k], v, v)
		}
	}
	if tags, ok := args["tags"].([]any); !ok || len(tags) != 2 {
		t.Errorf("tags: got %v (%T), want a 2-item array", args["tags"], args["tags"])
	}
}

func TestTypeNameReadsUnionTypes(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{"string", "string"},
		{[]any{"string", "null"}, "string or null"},
		{[]any{"integer", "string"}, "integer or string"},
		{nil, ""},
	}
	for _, c := range cases {
		if got := typeName(c.in); got != c.want {
			t.Errorf("typeName(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormShowsDescriptionsAndWhereToType(t *testing.T) {
	tool := &sdk.Tool{Name: "echo", InputSchema: map[string]any{
		"properties": map[string]any{"text": map[string]any{"type": "string", "description": "the text to echo back"}},
		"required":   []any{"text"},
	}}
	m := model{width: 100, height: 30}.openForm(tool)
	body := stripANSI(m.formBody())
	if !strings.Contains(body, "the text to echo back") {
		t.Errorf("form hides the argument description:\n%s", body)
	}
	if !strings.Contains(body, "type a string") {
		t.Errorf("an empty field should say what to type:\n%s", body)
	}
}
