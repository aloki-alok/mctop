package openapi

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Document struct {
	Title      string
	APIVersion string
	Servers    []Server
	Operations []Operation

	Warnings []string
}

type Server struct {
	URL         string
	Description string
	Variables   map[string]string
}

type Operation struct {
	Method      string
	Path        string
	OperationID string
	Summary     string
	Description string
	Tags        []string
	Parameters  []Parameter
	RequestBody *RequestBody
}

type Parameter struct {
	Name        string
	In          string
	Description string
	Required    bool
	Schema      map[string]any
}

type RequestBody struct {
	Description string
	Required    bool
	Schema      map[string]any
}

var methodOrder = []string{"get", "post", "put", "patch", "delete", "head", "options"}

func Load(data []byte) (*Document, error) {
	var root map[string]any
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse spec: %w", err)
	}
	if root == nil {
		return nil, errors.New("empty document")
	}
	if ver, ok := root["swagger"].(string); ok {
		if ver != "2.0" {
			return nil, fmt.Errorf("unsupported swagger version %q (mctop gen handles Swagger 2.0)", ver)
		}
		return loadSwagger2(root)
	}
	ver, _ := root["openapi"].(string)
	if !strings.HasPrefix(ver, "3.") {
		return nil, fmt.Errorf("unsupported openapi version %q (need 3.x or Swagger 2.0)", ver)
	}

	doc := &Document{}
	if info, ok := root["info"].(map[string]any); ok {
		doc.Title, _ = info["title"].(string)
		doc.APIVersion, _ = info["version"].(string)
	}
	doc.Servers = parseServers(root["servers"])
	doc.Operations = parsePaths(root)
	return doc, nil
}

func parseServers(v any) []Server {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []Server
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		url, _ := m["url"].(string)
		if url == "" {
			continue
		}
		desc, _ := m["description"].(string)
		out = append(out, Server{URL: url, Description: desc, Variables: parseServerVars(m["variables"])})
	}
	return out
}

func parseServerVars(v any) map[string]string {
	vars, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(vars))
	for name, raw := range vars {
		if m, ok := raw.(map[string]any); ok {
			if def, ok := m["default"].(string); ok {
				out[name] = def
			}
		}
	}
	return out
}

func parsePaths(root map[string]any) []Operation {
	paths, ok := root["paths"].(map[string]any)
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(paths))
	for k := range paths {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var ops []Operation
	for _, path := range keys {
		item, ok := paths[path].(map[string]any)
		if !ok {
			continue
		}

		shared := parseParameters(root, item["parameters"])
		for _, method := range methodOrder {
			raw, ok := item[method].(map[string]any)
			if !ok {
				continue
			}
			op := Operation{
				Method: strings.ToUpper(method),
				Path:   path,
			}
			op.OperationID, _ = raw["operationId"].(string)
			op.Summary, _ = raw["summary"].(string)
			op.Description, _ = raw["description"].(string)
			op.Tags = parseTags(raw["tags"])
			op.Parameters = mergeParams(shared, parseParameters(root, raw["parameters"]))
			op.RequestBody = parseRequestBody(root, raw["requestBody"])
			ops = append(ops, op)
		}
	}
	return ops
}

func parseTags(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, it := range list {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func mergeParams(shared, own []Parameter) []Parameter {
	if len(shared) == 0 {
		return own
	}
	key := func(p Parameter) string { return p.In + "\x00" + p.Name }
	seen := make(map[string]bool, len(own))
	for _, p := range own {
		seen[key(p)] = true
	}
	out := make([]Parameter, 0, len(shared)+len(own))
	for _, p := range shared {
		if !seen[key(p)] {
			out = append(out, p)
		}
	}
	return append(out, own...)
}

func parseParameters(root map[string]any, v any) []Parameter {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []Parameter
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if ref, ok := m["$ref"].(string); ok {
			if t, ok := resolveRef(root, ref); ok {
				if tm, ok := t.(map[string]any); ok {
					m = tm
				}
			}
		}
		name, _ := m["name"].(string)
		in, _ := m["in"].(string)
		if name == "" || in == "" {
			continue
		}
		p := Parameter{Name: name, In: in}
		p.Description, _ = m["description"].(string)
		p.Required, _ = m["required"].(bool)
		if in == "path" {
			p.Required = true
		}
		if sch, ok := m["schema"].(map[string]any); ok {
			p.Schema = inlineSchemaMap(root, sch)
		} else {
			p.Schema = map[string]any{"type": "string"}
		}
		out = append(out, p)
	}
	return out
}

func parseRequestBody(root map[string]any, v any) *RequestBody {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if ref, ok := m["$ref"].(string); ok {
		if t, ok := resolveRef(root, ref); ok {
			if tm, ok := t.(map[string]any); ok {
				m = tm
			}
		}
	}
	content, ok := m["content"].(map[string]any)
	if !ok {
		return nil
	}
	mediaType := pickJSONMedia(content)
	if mediaType == "" {
		return nil
	}
	media, _ := content[mediaType].(map[string]any)
	schema, _ := media["schema"].(map[string]any)
	rb := &RequestBody{}
	rb.Description, _ = m["description"].(string)
	rb.Required, _ = m["required"].(bool)
	if schema != nil {
		rb.Schema = inlineSchemaMap(root, schema)
	}
	return rb
}

func pickJSONMedia(content map[string]any) string {
	if _, ok := content["application/json"]; ok {
		return "application/json"
	}
	for ct := range content {
		if strings.HasSuffix(ct, "+json") || strings.Contains(ct, "json") {
			return ct
		}
	}
	for ct := range content {
		return ct
	}
	return ""
}
