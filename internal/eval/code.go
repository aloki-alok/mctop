package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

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

func codeToolDef(defs []ToolDef) ToolDef {
	var b strings.Builder
	b.WriteString("Run plain JavaScript (not TypeScript) that calls the server's tools as functions. Each function takes one object of arguments, returns the tool's text result, and throws on a tool error. console.log output and the value of the last expression come back to you. There is no network, file system or require.\n\nFunctions (argument types shown after each name):\n")
	for _, d := range defs {
		fmt.Fprintf(&b, "- %s(%s) returns string: %s\n", d.Name, tsType(d.Schema), strings.TrimSpace(d.Description))
	}
	if len(defs) > 0 {
		fmt.Fprintf(&b, "\nExample code: const result = %s({...}); console.log(result);", defs[0].Name)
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
	if enum, ok := s["enum"].([]any); ok && len(enum) > 0 {
		parts := make([]string, len(enum))
		for i, v := range enum {
			raw, _ := json.Marshal(v)
			parts[i] = string(raw)
		}
		return strings.Join(parts, " | ")
	}
	switch s["type"] {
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
			fields = append(fields, fmt.Sprintf("%s%s: %s", name, optional, tsType(props[name])))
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

func runCode(ctx context.Context, agent Server, toMCP map[string]string, call ToolCall) (Message, []codeCall) {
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
	for fn, tool := range toMCP {
		_ = vm.Set(fn, func(arg goja.Value) string {
			args := map[string]any{}
			if arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
				raw, err := json.Marshal(arg.Export())
				if err == nil {
					_ = json.Unmarshal(raw, &args)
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
