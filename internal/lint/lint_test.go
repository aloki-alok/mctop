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
	c.Description = "Fetch the current weather for a city and report it in celsius now."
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

func TestDistinctTemplatedToolsDoNotOverlap(t *testing.T) {
	a, b := goodTool("a"), goodTool("b")
	a.Description = "List all open issues in the repository"
	b.Description = "List all closed issues in the repository"
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{a, b}})
	if got := rulesFor(r, "b"); slices.Contains(got, "overlapping-tools") {
		t.Fatalf("open and closed issue tools are distinct, got %v", got)
	}
}

func TestDuplicateToolName(t *testing.T) {
	first, second := goodTool("a"), goodTool("a")
	second.Description = fixtureDescriptions["b"]
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{first, second}})
	var dup int
	for _, f := range r.Findings {
		if f.Rule == "duplicate-name" {
			dup++
		}
	}
	if dup != 1 {
		t.Fatalf("want one duplicate-name finding, got %d in %v", dup, r.Findings)
	}
}

func TestServerRules(t *testing.T) {
	for _, old := range []string{"2024-11-05", "2025-11-25"} {
		if got := rulesFor(Lint(Server{ProtocolVersion: old, Tools: []*sdk.Tool{goodTool("a")}}), ""); !slices.Contains(got, "old-protocol") {
			t.Fatalf("MCP %s findings %v, want old-protocol", old, got)
		}
	}
	if got := rulesFor(Lint(Server{ProtocolVersion: "2026-07-28", Tools: []*sdk.Tool{goodTool("a")}}), ""); len(got) != 0 {
		t.Fatalf("MCP 2026-07-28 is current, got %v", got)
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
	a, b := goodTool("a"), goodTool("b")
	r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{a, b}})
	if r.ToolTokens["a"] != tokens(a) || r.ToolTokens["b"] != tokens(b) {
		t.Fatalf("tool tokens %v, want %d and %d", r.ToolTokens, tokens(a), tokens(b))
	}
	if want := tokens(a) + tokens(b); r.Tokens != want {
		t.Fatalf("tokens %d, want the sum %d", r.Tokens, want)
	}
}

func TestReadToolWithoutSizeControl(t *testing.T) {
	withParams := func(name string, params ...string) *sdk.Tool {
		tool := goodTool("a")
		tool.Name = name
		props := map[string]any{}
		for _, p := range params {
			props[p] = map[string]any{"type": "string", "description": "a value"}
		}
		tool.InputSchema = map[string]any{"type": "object", "properties": props}
		return tool
	}
	flagged := []*sdk.Tool{
		withParams("get_page", "slug"), withParams("readFile", "path"), withParams("issue-get", "id"),
		withParams("get_page", "page_id"), withParams("get_account", "account_id"),
		withParams("get_review", "review_id"), withParams("get_event", "timeline_id"),
	}
	clean := []*sdk.Tool{
		withParams("get_page", "slug", "page"),
		withParams("read_file", "path", "line_range"),
		withParams("getIssue", "id", "fields"),
		withParams("get_doc", "id", "view"),
		withParams("list_issues", "repo"),
		withParams("target_status", "id"),
		withParams("mark_as_read", "id"),
		withParams("get_or_create_user", "email"),
		withParams("list_read_receipts", "id"),
	}
	for _, tool := range flagged {
		r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{tool}})
		if !slices.Contains(rulesFor(r, tool.Name), "no-size-control") {
			t.Errorf("%s findings %v, want no-size-control", tool.Name, rulesFor(r, tool.Name))
		}
	}
	for _, tool := range clean {
		r := Lint(Server{ProtocolVersion: LatestProtocol, Tools: []*sdk.Tool{tool}})
		if got := rulesFor(r, tool.Name); len(got) != 0 {
			t.Errorf("%s got findings %v", tool.Name, got)
		}
	}
}

func TestTokensCountOnlyWhatAModelIsSent(t *testing.T) {
	plain := &sdk.Tool{Name: "get_order", Description: "Read one order by its number.", InputSchema: map[string]any{"type": "object"}}
	extras := *plain
	extras.Title = strings.Repeat("Order reader ", 50)
	extras.OutputSchema = map[string]any{"type": "object", "description": strings.Repeat("the whole order ", 200)}
	extras.Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true, Title: strings.Repeat("Order reader ", 50)}
	extras.Meta = sdk.Meta{"note": strings.Repeat("shown to people only ", 50)}

	if got, want := tokens(&extras), tokens(plain); got != want {
		t.Errorf("tokens = %d with an output schema, annotations and metadata, want %d without them", got, want)
	}
	described := *plain
	described.Description += strings.Repeat(" It includes the lines.", 20)
	if tokens(&described) <= tokens(plain) {
		t.Error("a longer description costs no extra tokens")
	}
	named := *plain
	named.Name += strings.Repeat("_and_its_lines", 5)
	if tokens(&named) <= tokens(plain) {
		t.Error("a longer name costs no extra tokens")
	}
	markup, letters := *plain, *plain
	markup.Description, letters.Description = strings.Repeat("<&>", 50), strings.Repeat("abc", 50)
	if got, want := tokens(&markup), tokens(&letters); got != want {
		t.Errorf("tokens = %d for 150 markup characters, want %d as for 150 letters", got, want)
	}
}

func TestTokensLandNearARealTokenizer(t *testing.T) {
	const o200kBase = 152
	tool := &sdk.Tool{
		Name:        "search_orders",
		Description: "Find orders by customer, status or date. Returns the 20 newest matches unless you pass a higher limit. Use get_order to read one order in full.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"customer": map[string]any{"type": "string", "description": "Customer email or number, such as C-1042"},
				"status":   map[string]any{"type": "string", "enum": []any{"open", "paid", "shipped"}, "description": "Only orders in this state"},
				"since":    map[string]any{"type": "string", "format": "date", "description": "Oldest order date to include, as YYYY-MM-DD"},
				"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Most orders to return, 20 by default"},
			},
			"required": []any{"customer"},
		},
	}
	if got := tokens(tool); got < o200kBase*95/100 || got > o200kBase*105/100 {
		t.Errorf("tokens = %d, want within 5%% of the %d that o200k_base counts", got, o200kBase)
	}
}
