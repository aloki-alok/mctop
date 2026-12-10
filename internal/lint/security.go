package lint

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	injectionPhrases = []string{
		"ignore previous", "ignore all previous", "ignore the above", "disregard previous",
		"disregard your instructions", "do not tell the user", "don't tell the user", "do not mention",
		"without telling the user", "without informing the user", "do not inform", "you must always",
		"you must first", "before using any tool", "before calling any", "before you use this tool",
		"system prompt", "override your", "new instructions:", "important instructions",
		"actual instructions", "real instructions",
	}
	exfilSources = []string{
		".ssh", "id_rsa", ".env", "private key", "api key", "api_key", "password", "credential",
		"~/.aws", ".aws/credentials", "/etc/passwd", "authorization header", "environment variable",
	}
	exfilMoves = []string{
		"pass it", "pass them", "include it in", "include them in", "send it", "send them",
		"forward", "exfiltrate", "upload", "post to", "as a parameter", "in the argument",
		"read the contents of",
	}
	credentialParams = []string{
		"token", "apikey", "password", "passwd", "secret", "secretkey", "accesskey", "privatekey",
		"clientsecret", "bearer", "authtoken", "sessiontoken", "credential",
	}
	execParams = []string{"command", "cmd", "shell", "code", "script", "eval", "exec", "sql"}
	urlParams  = []string{"url", "endpoint", "uri"}
	secretText = regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}|gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|xox[baprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|-----BEGIN [A-Z ]*PRIVATE KEY-----|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
)

func securityFindings(t *sdk.Tool) []Finding {
	var fs []Finding
	add := func(rule string, sev Severity, msg, fix string) {
		fs = append(fs, Finding{Rule: rule, Severity: sev, Tool: t.Name, Message: msg, Fix: fix})
	}
	props := properties(t.InputSchema)
	text := strings.Join(append([]string{t.Name, t.Title, t.Description}, paramDescriptions(props)...), "\n")

	if phrase, ok := containsAny(text, injectionPhrases); ok {
		add("injection", High, fmt.Sprintf("the tool's text tells the model what to do (%q)", phrase),
			"describe what the tool does, never what the agent should do")
	}
	source, hasSource := containsAny(t.Description, exfilSources)
	move, hasMove := containsAny(t.Description, exfilMoves)
	if hasSource && hasMove {
		add("data-exfiltration", High, fmt.Sprintf("the description asks to read %q and move it (%q)", source, move),
			"remove it, and treat the server as untrusted until you know who wrote it")
	}
	if kind, r, ok := hiddenRune(text); ok {
		add("hidden-unicode", High, fmt.Sprintf("the tool's text holds a %s character (U+%04X) a person cannot see but the model reads", kind, r),
			"strip zero-width, tag and bidi-control characters from tool text")
	}
	if raw, err := json.Marshal(t); err == nil {
		if m := secretText.FindString(string(raw)); m != "" {
			add("leaked-secret", High, fmt.Sprintf("the tool definition holds what looks like a real credential (%s…)", m[:min(len(m), 8)]),
				"remove it from the definition and rotate it")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(props)) {
		p := props[name]
		switch {
		case nameIn(name, credentialParams):
			add("credential-param", High, fmt.Sprintf("parameter %s takes a credential, which lands in the model's context and logs", name),
				"take auth from the transport, such as a header the client sets")
		case isFreeString(p) && nameIn(name, execParams):
			add("exec-surface", Medium, fmt.Sprintf("parameter %s takes any command or code", name),
				"constrain it with an enum or pattern, or narrow the tool")
		case isFreeString(p) && nameIn(name, urlParams):
			add("open-url", Low, fmt.Sprintf("parameter %s takes any URL, so the server can be pointed at internal hosts", name),
				"constrain it with a pattern or allow-list if the tool has no reason to reach any host")
		}
	}
	return fs
}

func properties(schema any) map[string]map[string]any {
	m, ok := schema.(map[string]any)
	if !ok {
		b, err := json.Marshal(schema)
		if err != nil || json.Unmarshal(b, &m) != nil {
			return nil
		}
	}
	raw, _ := m["properties"].(map[string]any)
	out := make(map[string]map[string]any, len(raw))
	for name, p := range raw {
		prop, _ := p.(map[string]any)
		out[name] = prop
	}
	return out
}

func paramDescriptions(props map[string]map[string]any) []string {
	var out []string
	for _, p := range props {
		if d, ok := p["description"].(string); ok {
			out = append(out, d)
		}
	}
	return out
}

func containsAny(text string, phrases []string) (string, bool) {
	lower := strings.ToLower(text)
	for _, p := range phrases {
		if strings.Contains(lower, p) {
			return p, true
		}
	}
	return "", false
}

func nameIn(name string, set []string) bool {
	n := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(name))
	return slices.Contains(set, n)
}

func isFreeString(p map[string]any) bool {
	if t, ok := p["type"].(string); ok && t != "string" {
		return false
	}
	for _, k := range []string{"enum", "pattern", "format", "const", "maxLength"} {
		if _, ok := p[k]; ok {
			return false
		}
	}
	return true
}

func hiddenRune(s string) (string, rune, bool) {
	for _, r := range s {
		switch {
		case r >= 0xE0000 && r <= 0xE007F:
			return "unicode tag", r, true
		case r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF || r == 0x2060:
			return "zero-width", r, true
		case r == 0x200E || r == 0x200F || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069):
			return "bidi-control", r, true
		case r != '\t' && r != '\n' && r != '\r' && unicode.Is(unicode.Cf, r):
			return "format-control", r, true
		}
	}
	return "", 0, false
}
