package lint

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

const (
	maxToolName        = 128
	maxResultSizeChars = 500_000
	resultSizeKey      = "anthropic/maxResultSizeChars"
)

var english = message.NewPrinter(language.English)

var toolNameFormat = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func specServerFindings(s Server) []Finding {
	var fs []Finding
	if s.Logging {
		fs = append(fs, Finding{Rule: "deprecated-logging", Severity: Low,
			Message: "the server advertises MCP logging, which 2026-07-28 deprecates",
			Fix:     "drop the logging capability and send diagnostics to stderr or a tracing backend"})
	}
	if s.SSE {
		fs = append(fs, Finding{Rule: "sse-transport", Severity: Medium,
			Message: "the server was reached over HTTP+SSE, which 2026-07-28 deprecates and Codex, ChatGPT, Zed and Goose do not speak",
			Fix:     "serve Streamable HTTP, which every current MCP SDK supports"})
	}
	return fs
}

func specToolFindings(t *sdk.Tool) []Finding {
	var fs []Finding
	add := func(rule string, sev Severity, msg, fix string) {
		fs = append(fs, Finding{Rule: rule, Severity: sev, Tool: t.Name, Message: msg, Fix: fix})
	}
	if !toolNameFormat.MatchString(t.Name) {
		add("bad-tool-name", Medium, fmt.Sprintf("the name is outside the spec's format (1 to %d chars of letters, digits, _ - .)", maxToolName),
			"rename the tool with only letters, digits, underscore, hyphen and dot")
	}
	for _, s := range []struct {
		field  string
		schema any
		sev    Severity
	}{{"inputSchema", t.InputSchema, High}, {"outputSchema", t.OutputSchema, Medium}} {
		if s.schema == nil {
			continue
		}
		if rule, detail := schemaProblem(s.schema); rule != "" {
			add(rule, s.sev, s.field+" "+detail, schemaFixes[rule])
		}
	}
	if n, ok := t.Meta[resultSizeKey].(float64); ok && n > maxResultSizeChars {
		add("result-size-cap", Low, fmt.Sprintf("%s is %.0f; Claude Code ignores values over %d", resultSizeKey, n, maxResultSizeChars),
			fmt.Sprintf("set it to %d or less, and return whole parts with a cursor for the rest", maxResultSizeChars))
	}
	return fs
}

var schemaFixes = map[string]string{
	"invalid-schema": "make the schema valid JSON Schema 2020-12, the dialect MCP clients assume",
	"unresolved-ref": "define every $ref target in the schema's $defs; clients do not fetch remote schemas",
}

func schemaProblem(schema any) (rule, detail string) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return "invalid-schema", "is not JSON"
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return "invalid-schema", "is not JSON"
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(jsonschema.SchemeURLLoader{})
	const url = "mctop:schema.json"
	if err := c.AddResource(url, doc); err != nil {
		return "invalid-schema", "does not parse as a schema"
	}
	_, err = c.Compile(url)
	if err == nil {
		return "", ""
	}
	var invalid *jsonschema.SchemaValidationError
	if !errors.As(err, &invalid) {
		return "unresolved-ref", "has a $ref that does not resolve"
	}
	return "invalid-schema", "is not valid JSON Schema 2020-12" + firstCause(invalid.Err)
}

func firstCause(err error) string {
	var v *jsonschema.ValidationError
	if !errors.As(err, &v) {
		return ""
	}
	for len(v.Causes) > 0 {
		v = v.Causes[0]
	}
	where := "/" + strings.Join(v.InstanceLocation, "/")
	return fmt.Sprintf(" at %s: %s", where, v.ErrorKind.LocalizedString(english))
}
