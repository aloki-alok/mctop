package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
)

type Mode string

const (
	ModeTools Mode = ""
	ModeCode  Mode = "code"
)

func ParseModes(s string) ([]Mode, error) {
	var modes []Mode
	for part := range strings.SplitSeq(s, ",") {
		var m Mode
		switch strings.TrimSpace(part) {
		case "tools":
			m = ModeTools
		case "code":
			m = ModeCode
		default:
			return nil, fmt.Errorf("unknown mode %q; use tools, code or tools,code", part)
		}
		if slices.Contains(modes, m) {
			return nil, fmt.Errorf("mode %q is listed twice", part)
		}
		modes = append(modes, m)
	}
	return modes, nil
}

func (m Mode) Label() string {
	if m == ModeCode {
		return "code"
	}
	return "tools"
}

const runCodeTool = "run_code"

var codeTimeout = 30 * time.Second

const regexMatchTimeout = 2 * time.Second

var limitRegexOnce sync.Once

var jsKeywords = []string{
	"await", "break", "case", "catch", "class", "const", "continue", "debugger", "default", "delete", "do", "else",
	"enum", "export", "extends", "false", "finally", "for", "function", "if", "implements", "import", "in",
	"instanceof", "interface", "let", "new", "null", "package", "private", "protected", "public", "return", "static",
	"super", "switch", "this", "throw", "true", "try", "typeof", "var", "void", "while", "with", "yield", "console",
	"__proto__", "constructor", "toString", "valueOf", "hasOwnProperty",
}

var reservedNames = sync.OnceValue(func() map[string]bool {
	reserved := map[string]bool{}
	for _, k := range jsKeywords {
		reserved[k] = true
	}
	vm := goja.New()
	if names, err := vm.RunString("Object.getOwnPropertyNames(globalThis)"); err == nil {
		var globals []string
		if vm.ExportTo(names, &globals) == nil {
			for _, g := range globals {
				reserved[g] = true
			}
		}
	}
	return reserved
})

var nonIdentChars = regexp.MustCompile(`[^A-Za-z0-9_$]`)

func codeNames(defs []ToolDef) []string {
	names := make([]string, len(defs))
	taken := map[string]bool{}
	for i, d := range defs {
		name := nonIdentChars.ReplaceAllString(d.Name, "_")
		if name == "" || (name[0] >= '0' && name[0] <= '9') {
			name = "_" + name
		}
		if reservedNames()[name] {
			name += "_tool"
		}
		for base, n := name, 2; taken[name]; n++ {
			name = fmt.Sprintf("%s_%d", base, n)
		}
		taken[name] = true
		names[i] = name
	}
	return names
}

var plainKey = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

func codeToolDef(defs []ToolDef) ToolDef {
	var b strings.Builder
	b.WriteString("Run plain JavaScript (not TypeScript) that calls the server's tools as functions. Each function takes one object of arguments, returns the tool's text result, and throws on a tool error. console.log output and the value of the last expression come back to you. There is no network, file system or require.\n\nFunctions (argument types shown after each name):\n")
	names := codeNames(defs)
	for i, d := range defs {
		fmt.Fprintf(&b, "- %s(%s) returns string: %s\n", names[i], tsType(d.Schema), strings.TrimSpace(d.Description))
	}
	if len(defs) > 0 {
		fmt.Fprintf(&b, "\nExample code: const result = %s({...}); console.log(result);", names[0])
	}
	return ToolDef{
		Name:        runCodeTool,
		Description: strings.TrimSpace(b.String()),
		Schema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"code": map[string]any{"type": "string", "description": "JavaScript to run"}},
			"required":   []string{"code"},
		},
	}
}

func tsType(schema any) string {
	s, _ := schema.(map[string]any)
	for _, key := range []string{"anyOf", "oneOf"} {
		if options, ok := s[key].([]any); ok && len(options) > 0 {
			parts := make([]string, len(options))
			for i, o := range options {
				parts[i] = tsType(o)
			}
			return strings.Join(parts, " | ")
		}
	}
	if types, ok := s["type"].([]any); ok && len(types) > 0 {
		parts := make([]string, len(types))
		for i, ty := range types {
			copied := maps.Clone(s)
			copied["type"] = ty
			parts[i] = tsType(copied)
		}
		return strings.Join(parts, " | ")
	}
	if enum, ok := s["enum"].([]any); ok && len(enum) > 0 {
		parts := make([]string, len(enum))
		for i, v := range enum {
			raw, _ := json.Marshal(v)
			parts[i] = string(raw)
		}
		return strings.Join(parts, " | ")
	}
	switch s["type"] {
	case "null":
		return "null"
	case "string":
		return "string"
	case "number", "integer":
		return "number"
	case "boolean":
		return "boolean"
	case "array":
		return tsType(s["items"]) + "[]"
	case "object":
		props, _ := s["properties"].(map[string]any)
		if len(props) == 0 {
			return "Record<string, unknown>"
		}
		required := map[string]bool{}
		if list, ok := s["required"].([]any); ok {
			for _, r := range list {
				name, _ := r.(string)
				required[name] = true
			}
		}
		if list, ok := s["required"].([]string); ok {
			for _, r := range list {
				required[r] = true
			}
		}
		fields := make([]string, 0, len(props))
		for _, name := range sortedKeys(props) {
			optional := "?"
			if required[name] {
				optional = ""
			}
			key := name
			if !plainKey.MatchString(name) {
				key = strconv.Quote(name)
			}
			fields = append(fields, fmt.Sprintf("%s%s: %s", key, optional, tsType(props[name])))
		}
		return "{" + strings.Join(fields, "; ") + "}"
	}
	return "unknown"
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

type codeCall struct {
	tool    string
	isError bool
	result  string
}

func runCode(ctx context.Context, agent Server, defs []ToolDef, toMCP map[string]string, call ToolCall) (Message, []codeCall) {
	limitRegexOnce.Do(func() { regexp2.DefaultMatchTimeout = regexMatchTimeout })
	msg := Message{Role: RoleTool, CallID: call.ID}
	code, _ := call.Args["code"].(string)
	vm := goja.New()
	var out []string
	var calls []codeCall
	console := vm.NewObject()
	_ = console.Set("log", func(args ...goja.Value) {
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = a.String()
		}
		out = append(out, strings.Join(parts, " "))
	})
	_ = vm.Set("console", console)
	stringify, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("stringify"))
	for i, fn := range codeNames(defs) {
		tool := toMCP[defs[i].Name]
		_ = vm.Set(fn, func(arg goja.Value) string {
			args := map[string]any{}
			if arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
				raw, err := stringify(goja.Undefined(), arg)
				if err == nil && goja.IsUndefined(raw) {
					err = fmt.Errorf("a %s is not a JSON object", arg.ExportType())
				}
				if err == nil {
					err = json.Unmarshal([]byte(raw.String()), &args)
				}
				if err != nil {
					panic(vm.NewGoError(fmt.Errorf("%s: arguments must be one plain JSON object: %w", fn, err)))
				}
			}
			res := callTool(ctx, agent, tool, true, ToolCall{ID: call.ID, Name: fn, Args: args})
			failed := res.IsError
			if f, ok := agent.(*faulty); ok && f.lastLanded {
				failed = false
			}
			calls = append(calls, codeCall{tool: tool, isError: failed, result: res.Text})
			if res.IsError {
				panic(vm.NewGoError(fmt.Errorf("%s: %s", fn, res.Text)))
			}
			return res.Text
		})
	}
	stop := time.AfterFunc(codeTimeout, func() { vm.Interrupt(fmt.Sprintf("stopped after %s", codeTimeout)) })
	defer stop.Stop()
	cancel := context.AfterFunc(ctx, func() { vm.Interrupt("stopped: " + ctx.Err().Error()) })
	defer cancel()

	value, err := vm.RunString(code)
	if err != nil {
		out = append(out, "error: "+err.Error())
		msg.IsError = true
	} else if value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
		out = append(out, "result: "+value.String())
	}
	msg.Text = strings.Join(out, "\n")
	if msg.Text == "" {
		msg.Text = "(no output)"
	}
	return msg, calls
}
