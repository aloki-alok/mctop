package lint

import (
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func lintOne(t *sdk.Tool) Report {
	return Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{t}})
}

func TestToolNamesFollowTheSpecFormat(t *testing.T) {
	for _, bad := range []string{"get user", "get,user", "get/user", "café", strings.Repeat("n", 129)} {
		tool := goodTool("a")
		tool.Name = bad
		if got := rulesFor(lintOne(tool), bad); !slices.Contains(got, "bad-tool-name") {
			t.Errorf("%q findings %v, want bad-tool-name", bad, got)
		}
	}
	for _, good := range []string{"getUser", "DATA_EXPORT_v2", "admin.tools.list", "issue-get", strings.Repeat("n", 128)} {
		tool := goodTool("a")
		tool.Name = good
		if got := rulesFor(lintOne(tool), good); slices.Contains(got, "bad-tool-name") {
			t.Errorf("%q flagged as a bad name", good)
		}
	}
}

func TestDeprecatedTransportsAndCapabilities(t *testing.T) {
	r := Lint(Server{ProtocolVersion: LatestProtocol, Logging: true, SSE: true, Tools: []*sdk.Tool{goodTool("a")}})
	got := rulesFor(r, "")
	if !slices.Contains(got, "deprecated-logging") || !slices.Contains(got, "sse-transport") {
		t.Fatalf("server findings %v, want deprecated-logging and sse-transport", got)
	}
}

func TestSchemasMustBeValidJSONSchema(t *testing.T) {
	cases := []struct {
		name   string
		input  map[string]any
		output map[string]any
		rule   string
	}{
		{"bad type", map[string]any{"type": "objekt"}, nil, "invalid-schema"},
		{"required as a string", map[string]any{"type": "object", "required": "a"}, nil, "invalid-schema"},
		{"negative length", map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string", "minLength": -1}}}, nil, "invalid-schema"},
		{"bad output", nil, map[string]any{"type": 7}, "invalid-schema"},
		{"missing local ref", map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "#/$defs/missing"}}}, nil, "unresolved-ref"},
		{"remote ref", map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "https://example.com/s.json"}}}, nil, "unresolved-ref"},
	}
	for _, c := range cases {
		tool := goodTool("a")
		if c.input != nil {
			tool.InputSchema = c.input
		}
		if c.output != nil {
			tool.OutputSchema = c.output
		}
		if got := rulesFor(lintOne(tool), "a"); !slices.Contains(got, c.rule) {
			t.Errorf("%s: findings %v, want %s", c.name, got, c.rule)
		}
	}
}

func TestValidSchemasPass(t *testing.T) {
	for _, schema := range []map[string]any{
		{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "#/$defs/x", "description": "a"}}, "$defs": map[string]any{"x": map[string]any{"type": "string"}}},
		{"$schema": "http://json-schema.org/draft-07/schema#", "type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "#/definitions/x", "description": "a"}}, "definitions": map[string]any{"x": map[string]any{}}},
		{"type": "object", "additionalProperties": false, "properties": map[string]any{"a": map[string]any{"type": []any{"string", "null"}, "description": "a"}}},
	} {
		tool := goodTool("a")
		tool.InputSchema = schema
		if got := rulesFor(lintOne(tool), "a"); len(got) != 0 {
			t.Errorf("schema %v: findings %v, want none", schema, got)
		}
	}
}

func TestResultSizeOverWhatClaudeCodeHonors(t *testing.T) {
	tool := goodTool("a")
	tool.Meta = sdk.Meta{"anthropic/maxResultSizeChars": 600000.0}
	if got := rulesFor(lintOne(tool), "a"); !slices.Contains(got, "result-size-cap") {
		t.Fatalf("findings %v, want result-size-cap", got)
	}
	tool.Meta = sdk.Meta{"anthropic/maxResultSizeChars": 500000.0}
	if got := rulesFor(lintOne(tool), "a"); len(got) != 0 {
		t.Fatalf("500,000 is allowed, got %v", got)
	}
}

func TestSchemaEdgeCasesFromReview(t *testing.T) {
	cases := []struct {
		name   string
		schema map[string]any
		want   string
	}{
		{"ECMA lookahead pattern from zod", map[string]any{"type": "object", "properties": map[string]any{"h": map[string]any{"type": "string", "description": "host", "pattern": `^(?=.{1,253}\.?$)[a-z]+$`}}}, ""},
		{"backreference pattern", map[string]any{"type": "object", "properties": map[string]any{"h": map[string]any{"type": "string", "description": "pair", "pattern": `(a)\1`}}}, ""},
		{"relative ref to an $id in $defs", map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "item.json", "description": "a"}}, "$defs": map[string]any{"i": map[string]any{"$id": "item.json", "type": "string"}}}, ""},
		{"unknown $schema dialect", map[string]any{"$schema": "http://example.com/custom", "type": "object"}, "invalid-schema"},
		{"bad $id", map[string]any{"$id": "::::", "type": "object"}, "invalid-schema"},
	}
	for _, c := range cases {
		tool := goodTool("a")
		tool.InputSchema = c.schema
		got := rulesFor(lintOne(tool), "a")
		if c.want == "" && len(got) != 0 {
			t.Errorf("%s: findings %v, want none", c.name, got)
		}
		if c.want != "" && (len(got) != 1 || got[0] != c.want) {
			t.Errorf("%s: findings %v, want only %s", c.name, got, c.want)
		}
	}
}

func TestABooleanOutputSchemaIsValid(t *testing.T) {
	tool := goodTool("a")
	tool.OutputSchema = true
	if got := rulesFor(lintOne(tool), "a"); len(got) != 0 {
		t.Fatalf("findings %v, want none", got)
	}
}

func TestBrokenInputSchemasWeighMoreThanOutputSchemas(t *testing.T) {
	in, out := goodTool("a"), goodTool("a")
	in.InputSchema = map[string]any{"type": "objekt"}
	out.OutputSchema = map[string]any{"type": "objekt"}
	if lintOne(in).Score >= lintOne(out).Score {
		t.Fatalf("broken input scores %d, broken output %d; input should cost more", lintOne(in).Score, lintOne(out).Score)
	}
}
