package lint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var LatestProtocol = sdk.SupportedProtocolVersions()[0]

const (
	heavyToolTokens     = 1000
	heavyListTokens     = 10000
	minDescriptionWords = 5
	overlapThreshold    = 0.8
	minOverlapWords     = 4
	bytesPerToken       = 4.2
)

var (
	readVerbs = []string{"get", "read"}
	sizeWords = []string{"view", "field", "fields", "select", "range", "page", "cursor", "limit", "offset", "max", "line", "lines", "length", "depth", "detail", "verbose", "count", "start", "columns", "include", "exclude", "before", "after"}
	idWords   = []string{"id", "ids"}
)

type Severity string

const (
	Low    Severity = "low"
	Medium Severity = "medium"
	High   Severity = "high"
)

func (s Severity) Weight() int {
	switch s {
	case High:
		return 25
	case Medium:
		return 10
	default:
		return 3
	}
}

type Finding struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Tool     string   `json:"tool,omitempty"`
	Message  string   `json:"message"`
	Fix      string   `json:"fix"`
}

type Server struct {
	ProtocolVersion string
	Logging         bool
	SSE             bool
	Tools           []*sdk.Tool
}

type Report struct {
	Score      int            `json:"score"`
	Tokens     int            `json:"tokens"`
	ToolTokens map[string]int `json:"tool_tokens"`
	Findings   []Finding      `json:"findings"`
}

func Lint(s Server) Report {
	r := Report{ToolTokens: make(map[string]int, len(s.Tools)), Findings: []Finding{}}
	sizes := make([]int, len(s.Tools))
	for i, t := range s.Tools {
		sizes[i] = tokens(t)
		r.ToolTokens[t.Name] += sizes[i]
		r.Tokens += sizes[i]
	}
	r.Findings = append(r.Findings, serverFindings(s, r.Tokens)...)
	r.Findings = append(r.Findings, specServerFindings(s)...)
	serverPenalty := penalty(r.Findings)

	toolScores := 0
	for i, t := range s.Tools {
		found := append(toolFindings(t, sizes[i]), specToolFindings(t)...)
		found = append(found, securityFindings(t)...)
		found = append(found, sameAsEarlier(s.Tools[:i], t)...)
		r.Findings = append(r.Findings, found...)
		toolScores += max(0, 100-penalty(found))
	}
	if len(s.Tools) > 0 {
		r.Score = max(0, toolScores/len(s.Tools)-serverPenalty)
	}
	return r
}

func penalty(fs []Finding) int {
	sum := 0
	for _, f := range fs {
		sum += f.Severity.Weight()
	}
	return sum
}

func tokens(t *sdk.Tool) int {
	var sent bytes.Buffer
	enc := json.NewEncoder(&sent)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		InputSchema any    `json:"input_schema"`
	}{t.Name, t.Description, t.InputSchema})
	if err != nil {
		return 0
	}
	return int(math.Ceil(float64(sent.Len()) / bytesPerToken))
}

func serverFindings(s Server, total int) []Finding {
	var fs []Finding
	if len(s.Tools) == 0 {
		fs = append(fs, Finding{Rule: "no-tools", Severity: High,
			Message: "the server lists no tools",
			Fix:     "register tools, or check that the server started with its toolsets enabled"})
	}
	if s.ProtocolVersion != "" && s.ProtocolVersion < LatestProtocol {
		fs = append(fs, Finding{Rule: "old-protocol", Severity: Low,
			Message: fmt.Sprintf("the server speaks MCP %s, the current spec is %s", s.ProtocolVersion, LatestProtocol),
			Fix:     "upgrade the server's MCP SDK: 2026-07-28 drops the handshake and session ids, so any replica can answer any request"})
	}
	if total > heavyListTokens {
		fs = append(fs, Finding{Rule: "heavy-tool-list", Severity: Medium,
			Message: fmt.Sprintf("the tool list costs about %d tokens on every agent turn", total),
			Fix:     "split tools into toolsets an agent enables on demand, and trim long descriptions"})
	}
	return fs
}

func toolFindings(t *sdk.Tool, n int) []Finding {
	var fs []Finding
	add := func(rule string, sev Severity, msg, fix string) {
		fs = append(fs, Finding{Rule: rule, Severity: sev, Tool: t.Name, Message: msg, Fix: fix})
	}
	switch words := len(strings.Fields(t.Description)); {
	case words == 0:
		add("empty-description", High, "no description, so an agent guesses what the tool does",
			"say what the tool does, when to use it, and what it returns")
	case words < minDescriptionWords:
		add("short-description", Medium, fmt.Sprintf("the description is %d words", words),
			"say what the tool does, when to use it, and what it returns")
	}
	if params := undocumentedParams(t.InputSchema); len(params) > 0 {
		add("undocumented-params", Low, "parameters without a description: "+strings.Join(params, ", "),
			"describe each parameter, with its format and an example value")
	}
	if t.OutputSchema == nil {
		add("no-output-schema", Low, "no outputSchema, so an agent parses free text",
			"declare an outputSchema and return structuredContent")
	}
	if t.Annotations == nil {
		add("no-annotations", Low, "no annotations, so a client cannot tell reads from writes",
			"set readOnlyHint, destructiveHint and idempotentHint")
	}
	if readsWithoutSizeControl(t) {
		add("no-size-control", Low, "a read tool with no argument to choose how much comes back, so a big record overflows the agent's context",
			"add a view, a field list, a range or a page, return whole parts, and name the next call")
	}
	if n > heavyToolTokens {
		add("heavy-tool", Medium, fmt.Sprintf("this tool costs about %d tokens on every agent turn", n),
			"cut words from the description and the parameters: text costs the same in either place")
	}
	return fs
}

func readsWithoutSizeControl(t *sdk.Tool) bool {
	if !isReadName(nameWords(t.Name)) {
		return false
	}
	for name := range properties(t.InputSchema) {
		words := nameWords(name)
		if !slices.Contains(idWords, words[len(words)-1]) && slices.ContainsFunc(words, inSet(sizeWords)) {
			return false
		}
	}
	return true
}

func isReadName(words []string) bool {
	if slices.Contains(words, "or") {
		return false
	}
	return slices.Contains(readVerbs, words[0]) || len(words) == 2 && slices.Contains(readVerbs, words[1])
}

func inSet(set []string) func(string) bool {
	return func(w string) bool { return slices.Contains(set, w) }
}

func nameWords(name string) []string {
	var words []string
	start := 0
	runes := []rune(name)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == '.' || r == ' ':
			words = append(words, string(runes[start:i]))
			start = i + 1
		case unicode.IsUpper(r) && i > start:
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	words = append(words, string(runes[start:]))
	for i, w := range words {
		words[i] = strings.ToLower(w)
	}
	return words
}

func undocumentedParams(schema any) []string {
	var missing []string
	for name, p := range properties(schema) {
		if desc, _ := p["description"].(string); strings.TrimSpace(desc) == "" {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	return missing
}

func sameAsEarlier(earlier []*sdk.Tool, t *sdk.Tool) []Finding {
	for _, e := range earlier {
		if e.Name == t.Name {
			return []Finding{{Rule: "duplicate-name", Severity: High, Tool: t.Name,
				Message: "another tool has the same name, so calls reach only one of them",
				Fix:     "give every tool a unique name"}}
		}
	}
	desc := strings.TrimSpace(t.Description)
	if desc == "" {
		return nil
	}
	words := wordSet(desc)
	for _, e := range earlier {
		if strings.TrimSpace(e.Description) == desc {
			return []Finding{{Rule: "duplicate-description", Severity: Medium, Tool: t.Name,
				Message: fmt.Sprintf("same description as %s, so an agent cannot choose between them", e.Name),
				Fix:     "say how this tool differs, or merge the two"}}
		}
	}
	for _, e := range earlier {
		if similarity(words, wordSet(e.Description)) >= overlapThreshold {
			return []Finding{{Rule: "overlapping-tools", Severity: Low, Tool: t.Name,
				Message: fmt.Sprintf("the description is close to %s", e.Name),
				Fix:     "say when to pick this tool over the other, or merge them"}}
		}
	}
	return nil
}

func wordSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(w) >= 3 {
			set[w] = true
		}
	}
	return set
}

func similarity(a, b map[string]bool) float64 {
	if len(a) < minOverlapWords || len(b) < minOverlapWords {
		return 0
	}
	shared := 0
	for w := range a {
		if b[w] {
			shared++
		}
	}
	return float64(shared) / float64(len(a)+len(b)-shared)
}
