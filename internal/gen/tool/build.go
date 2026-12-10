package tool

import (
	"sort"
	"strings"

	"github.com/aloki-alok/mctop/internal/gen/openapi"
)

type Def struct {
	Name        string
	Description string
	InputSchema map[string]any

	op         openapi.Operation
	bodyFields map[string]bool
	bodyArg    bool
}

func (d Def) Method() string { return d.op.Method }
func (d Def) Path() string   { return d.op.Path }
func (d Def) Tags() []string { return d.op.Tags }

func Defs(doc *openapi.Document, readOnly bool, filter Filter) []Def {
	used := map[string]bool{}
	var out []Def
	for _, op := range doc.Operations {
		if readOnly && op.Method != "GET" && op.Method != "HEAD" {
			continue
		}
		d := build(op, used)
		if !filter.matches(d.Name, op) {
			continue
		}
		out = append(out, d)
	}
	return out
}

func build(op openapi.Operation, used map[string]bool) Def {
	d := Def{
		op:          op,
		Name:        uniqueName(op, used),
		Description: describe(op),
		bodyFields:  map[string]bool{},
	}

	properties := map[string]any{}
	var required []string
	paramNames := map[string]bool{}

	for _, p := range op.Parameters {
		schema := withContext(p.Schema, p.Description, "Location: "+p.In+" parameter.")
		properties[p.Name] = schema
		paramNames[p.Name] = true
		if p.Required {
			required = append(required, p.Name)
		}
	}

	if rb := op.RequestBody; rb != nil && rb.Schema != nil {
		if t, _ := rb.Schema["type"].(string); t == "object" && rb.Schema["properties"] != nil {
			bodyProps, _ := rb.Schema["properties"].(map[string]any)
			bodyReq := stringSet(rb.Schema["required"])
			for _, name := range sortedKeys(bodyProps) {
				if paramNames[name] {
					continue
				}
				properties[name] = bodyProps[name]
				d.bodyFields[name] = true
				if bodyReq[name] {
					required = append(required, name)
				}
			}
		} else {
			properties["body"] = withContext(rb.Schema, rb.Description, "Request body.")
			d.bodyArg = true
			if rb.Required {
				required = append(required, "body")
			}
		}
	}

	schema := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		sort.Strings(required)
		schema["required"] = required
	}
	d.InputSchema = schema
	return d
}

func describe(op openapi.Operation) string {
	parts := []string{op.Method + " " + op.Path}
	if op.Summary != "" {
		parts = append(parts, op.Summary)
	}
	if op.Description != "" && op.Description != op.Summary {
		parts = append(parts, op.Description)
	}
	return strings.Join(parts, "\n")
}

func withContext(schema map[string]any, desc, note string) map[string]any {
	out := make(map[string]any, len(schema)+1)
	for k, v := range schema {
		out[k] = v
	}
	existing, _ := out["description"].(string)
	combined := strings.TrimSpace(strings.Join(nonEmpty(desc, existing, note), " "))
	if combined != "" {
		out["description"] = combined
	}
	return out
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func stringSet(v any) map[string]bool {
	out := map[string]bool{}
	if list, ok := v.([]any); ok {
		for _, it := range list {
			if s, ok := it.(string); ok {
				out[s] = true
			}
		}
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
