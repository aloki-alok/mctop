package tool

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

type Group struct {
	Name        string
	Description string
	InputSchema map[string]any
	Actions     map[string]Def
	ReadOnly    bool
}

var versionSegment = regexp.MustCompile(`^(v\d+(\.\d+)*|api)$`)

func Groups(defs []Def) []Group {
	byName := map[string]*Group{}
	var order []string
	for _, d := range defs {
		name := resource(d)
		g, ok := byName[name]
		if !ok {
			g = &Group{Name: name, Actions: map[string]Def{}, ReadOnly: true}
			byName[name] = g
			order = append(order, name)
		}
		g.Actions[d.Name] = d
		if d.Method() != "GET" && d.Method() != "HEAD" {
			g.ReadOnly = false
		}
	}
	slices.Sort(order)
	out := make([]Group, 0, len(order))
	for _, name := range order {
		g := byName[name]
		g.Description, g.InputSchema = describeGroup(g)
		out = append(out, *g)
	}
	return out
}

func resource(d Def) string {
	if tags := d.Tags(); len(tags) > 0 {
		if s := sanitize(strings.ToLower(tags[0])); s != "" {
			return s
		}
	}
	for _, seg := range strings.Split(d.Path(), "/") {
		if seg == "" || strings.HasPrefix(seg, "{") || versionSegment.MatchString(seg) {
			continue
		}
		if s := sanitize(strings.ToLower(seg)); s != "" {
			return s
		}
	}
	return "api"
}

func describeGroup(g *Group) (string, map[string]any) {
	actions := slices.Sorted(maps.Keys(g.Actions))
	lines := []string{fmt.Sprintf("Work with %s. Set action to one of the actions below and put its arguments in arguments.", g.Name)}
	for _, name := range actions {
		d := g.Actions[name]
		parts := strings.SplitN(d.Description, "\n", 3)
		summary := parts[min(1, len(parts)-1)]
		lines = append(lines, fmt.Sprintf("- %s: %s.%s", name, strings.TrimSuffix(summary, "."), argumentList(d)))
	}
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action":    map[string]any{"type": "string", "enum": actions, "description": "which action to run"},
			"arguments": map[string]any{"type": "object", "description": "the action's arguments, named as listed in the tool description"},
		},
		"required": []string{"action"},
	}
	return strings.Join(lines, "\n"), schema
}

func argumentList(d Def) string {
	props, _ := d.InputSchema["properties"].(map[string]any)
	if len(props) == 0 {
		return ""
	}
	required := map[string]bool{}
	if list, ok := d.InputSchema["required"].([]string); ok {
		for _, r := range list {
			required[r] = true
		}
	}
	var args []string
	for _, name := range slices.Sorted(maps.Keys(props)) {
		args = append(args, argumentLine(name, props[name], required[name]))
	}
	return "\n  Arguments:\n" + strings.Join(args, "\n")
}

func argumentLine(name string, raw any, required bool) string {
	schema, _ := raw.(map[string]any)
	var notes []string
	if t, ok := schema["type"].(string); ok {
		notes = append(notes, t)
	}
	if required {
		notes = append(notes, "required")
	}
	line := "  - " + name
	if len(notes) > 0 {
		line += " (" + strings.Join(notes, ", ") + ")"
	}
	desc, _ := schema["description"].(string)
	desc, _, _ = strings.Cut(desc, "Location: ")
	desc = strings.TrimSpace(desc)
	if enum, ok := schema["enum"].([]any); ok {
		desc = strings.TrimSpace(desc + fmt.Sprintf(" One of %v.", enum))
	}
	if desc != "" {
		line += ": " + desc
	}
	return line
}
