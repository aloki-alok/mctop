package openapi

import "strings"

func resolveRef(root map[string]any, ref string) (any, bool) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	var cur any = root
	for _, part := range strings.Split(ref[2:], "/") {
		part = decodePointer(part)
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func decodePointer(s string) string {
	s = strings.ReplaceAll(s, "~1", "/")
	return strings.ReplaceAll(s, "~0", "~")
}

func inlineSchemaMap(root, schema map[string]any) map[string]any {
	v := inline(root, schema, map[string]bool{})
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func inline(root map[string]any, node any, seen map[string]bool) any {
	switch n := node.(type) {
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok {
			if seen[ref] {
				return map[string]any{}
			}
			target, ok := resolveRef(root, ref)
			if !ok {
				return cloneMapWithout(n, "$ref")
			}
			next := copySet(seen)
			next[ref] = true
			return inline(root, target, next)
		}
		out := make(map[string]any, len(n))
		for k, v := range n {
			out[k] = inline(root, v, seen)
		}
		return out
	case []any:
		out := make([]any, len(n))
		for i, v := range n {
			out[i] = inline(root, v, seen)
		}
		return out
	default:
		return node
	}
}

func copySet(s map[string]bool) map[string]bool {
	out := make(map[string]bool, len(s)+1)
	for k := range s {
		out[k] = true
	}
	return out
}

func cloneMapWithout(m map[string]any, drop string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == drop {
			continue
		}
		out[k] = v
	}
	return out
}
