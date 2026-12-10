package lint

import (
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var fixtureDescriptions = map[string]string{
	"a":   "Fetch the current weather for a city and report it in celsius.",
	"b":   "Create a calendar event with a title, start time and attendee list.",
	"ok":  "Search open flights between two airports on a given departure date.",
	"bad": "Look up a book by its ISBN and return title, author and edition.",
}

func goodTool(name string) *sdk.Tool {
	return &sdk.Tool{
		Name:        name,
		Description: fixtureDescriptions[name],
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"city": map[string]any{"type": "string", "description": "city name"}},
		},
		OutputSchema: map[string]any{"type": "object"},
		Annotations:  &sdk.ToolAnnotations{ReadOnlyHint: true},
	}
}

func rulesFor(r Report, tool string) []string {
	var ids []string
	for _, f := range r.Findings {
		if f.Tool == tool {
			ids = append(ids, f.Rule)
		}
	}
	return ids
}

func TestCleanServerScoresFull(t *testing.T) {
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{goodTool("a"), goodTool("b")}})
	if r.Score != 100 || len(r.Findings) != 0 {
		t.Fatalf("score %d, findings %v, want 100 and none", r.Score, r.Findings)
	}
}

func TestEachToolRule(t *testing.T) {
	cases := []struct {
		rule    string
		breakIt func(*sdk.Tool)
	}{
		{"empty-description", func(t *sdk.Tool) { t.Description = "  " }},
		{"short-description", func(t *sdk.Tool) { t.Description = "Gets weather." }},
		{"undocumented-params", func(t *sdk.Tool) {
			t.InputSchema = map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}}
		}},
		{"no-output-schema", func(t *sdk.Tool) { t.OutputSchema = nil }},
		{"no-annotations", func(t *sdk.Tool) { t.Annotations = nil }},
		{"heavy-tool", func(t *sdk.Tool) { t.Description += strings.Repeat(" more detail here", 400) }},
	}
	for _, c := range cases {
		t.Run(c.rule, func(t *testing.T) {
			bad := goodTool("bad")
			c.breakIt(bad)
			r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{goodTool("ok"), bad}})
			if got := rulesFor(r, "bad"); !slices.Contains(got, c.rule) {
				t.Fatalf("bad tool findings %v, want %s", got, c.rule)
			}
			if got := rulesFor(r, "ok"); len(got) != 0 {
				t.Fatalf("clean tool got findings %v", got)
			}
			if r.Score >= 100 {
				t.Fatalf("score %d should drop below 100", r.Score)
			}
		})
	}
}

func TestDuplicateAndOverlappingDescriptions(t *testing.T) {
	a, b, c := goodTool("a"), goodTool("b"), goodTool("c")
	c.Description = "Fetch the current weather for a town and report it in celsius degrees."
	a.Description = "Fetch the current weather for a city and report it in celsius."
	b.Description = a.Description
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{a, b, c}})
	if got := rulesFor(r, "b"); !slices.Contains(got, "duplicate-description") {
		t.Fatalf("b findings %v, want duplicate-description", got)
	}
	if got := rulesFor(r, "c"); !slices.Contains(got, "overlapping-tools") {
		t.Fatalf("c findings %v, want overlapping-tools", got)
	}
	if got := rulesFor(r, "a"); len(got) != 0 {
		t.Fatalf("the first of a pair is not flagged, got %v", got)
	}
}

func TestServerRules(t *testing.T) {
	if got := rulesFor(Lint(Server{ProtocolVersion: "2024-11-05", Tools: []*sdk.Tool{goodTool("a")}}), ""); !slices.Contains(got, "old-protocol") {
		t.Fatalf("server findings %v, want old-protocol", got)
	}
	r := Lint(Server{ProtocolVersion: LatestProtocol})
	if got := rulesFor(r, ""); !slices.Contains(got, "no-tools") || r.Score != 0 {
		t.Fatalf("server findings %v score %d, want no-tools and 0", got, r.Score)
	}
	var many []*sdk.Tool
	for i := range 60 {
		tool := goodTool(strings.Repeat("x", i+1))
		tool.Description = strings.Repeat("w", i+1) + " " + strings.Repeat("detail ", 150)
		many = append(many, tool)
	}
	if got := rulesFor(Lint(Server{ProtocolVersion: LatestProtocol, Tools: many}), ""); !slices.Contains(got, "heavy-tool-list") {
		t.Fatalf("server findings %v, want heavy-tool-list", got)
	}
}

func TestScoreIsMeanOfToolsMinusServerPenalties(t *testing.T) {
	bad := goodTool("bad")
	bad.Description = ""
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{goodTool("ok"), bad}})
	if r.Score != (100+100-High.Weight())/2 {
		t.Fatalf("score %d, want mean of 100 and %d", r.Score, 100-High.Weight())
	}
	r = Lint(Server{ProtocolVersion: "2024-11-05", Tools: []*sdk.Tool{goodTool("ok")}})
	if r.Score != 100-Low.Weight() {
		t.Fatalf("score %d, want 100 minus one low server finding", r.Score)
	}
}

func TestTokensSumEveryTool(t *testing.T) {
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{goodTool("a"), goodTool("b")}})
	if r.Tokens < 40 || r.Tokens > 400 {
		t.Fatalf("tokens %d out of the plausible range for two small tools", r.Tokens)
	}
}
