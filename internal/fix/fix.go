package fix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/aloki-alok/mctop/internal/eval"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type ToolPatch struct {
	Name        string            `json:"name,omitempty"`
	Description string            `json:"description,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
}

type Patch struct {
	Tools map[string]ToolPatch `json:"tools"`
}

type Score struct {
	Runs   int     `json:"runs"`
	Passes int     `json:"passes"`
	Rate   float64 `json:"pass_rate"`
	Low    float64 `json:"pass_rate_low"`
	High   float64 `json:"pass_rate_high"`
}

type Result struct {
	Before   Score    `json:"before"`
	After    Score    `json:"after"`
	Patch    Patch    `json:"patch"`
	Accepted bool     `json:"accepted"`
	Failures []string `json:"failures"`
}

func Run(ctx context.Context, srv eval.Server, tasks []eval.Task, agent, proposer eval.Model, runs int) (Result, error) {
	tools, err := srv.Tools(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("list tools: %w", err)
	}
	var res Result
	res.Before, res.Failures = score(ctx, srv, tasks, agent, runs)
	patch, patched, err := propose(ctx, proposer, srv, tools, prompt(tools, tasks, res.Failures))
	if err != nil {
		return res, err
	}
	res.Patch = patch
	res.After, _ = score(ctx, patched, renameExpected(tasks, res.Patch), agent, runs)
	res.Accepted = res.After.Low > res.Before.High
	return res, nil
}

const proposeAttempts = 2

func propose(ctx context.Context, proposer eval.Model, srv eval.Server, tools []*sdk.Tool, ask string) (Patch, eval.Server, error) {
	msgs := []eval.Message{{Role: eval.RoleUser, Text: ask}}
	var lastErr error
	for range proposeAttempts {
		turn, err := proposer.Next(ctx, msgs, nil)
		if err != nil {
			return Patch{}, nil, fmt.Errorf("propose a patch: %w", err)
		}
		patch, err := parsePatch(turn.Text)
		if err == nil {
			var patched eval.Server
			if patched, err = apply(srv, tools, patch); err == nil {
				return patch, patched, nil
			}
		}
		lastErr = err
		msgs = append(msgs,
			eval.Message{Role: eval.RoleAssistant, Text: turn.Text},
			eval.Message{Role: eval.RoleUser, Text: "That patch was refused: " + err.Error() + ". Reply again with only the JSON object, with every description a string."})
	}
	return Patch{}, nil, lastErr
}

func score(ctx context.Context, srv eval.Server, tasks []eval.Task, agent eval.Model, runs int) (Score, []string) {
	var all []eval.Run
	failures := []string{}
	for _, task := range tasks {
		for i := range runs {
			r := eval.RunTask(ctx, srv, agent, task, i)
			all = append(all, r)
			if r.Failure != nil {
				failures = append(failures, fmt.Sprintf("task %s (%q): %s: %s", task.Name, task.Prompt, r.Failure.Kind, r.Failure.Detail))
			}
		}
	}
	passes := 0
	for _, r := range all {
		if r.Pass {
			passes++
		}
	}
	low, high := eval.Wilson(passes, len(all))
	s := Score{Runs: len(all), Passes: passes, Low: low, High: high}
	if s.Runs > 0 {
		s.Rate = float64(passes) / float64(s.Runs)
	}
	return s, failures
}

func prompt(tools []*sdk.Tool, tasks []eval.Task, failures []string) string {
	var b strings.Builder
	b.WriteString("An AI agent uses the tools of an MCP server below to do tasks, and it fails some of them. Rewrite the tool names, descriptions or parameter descriptions so an agent picks and calls the right tool. Do not change what the tools do.\n\nTools:\n")
	for _, t := range tools {
		schema, _ := json.Marshal(t.InputSchema)
		fmt.Fprintf(&b, "- %s: %s\n  input schema: %s\n", t.Name, t.Description, schema)
	}
	b.WriteString("\nTasks:\n")
	for _, t := range tasks {
		fmt.Fprintf(&b, "- %s: %q\n", t.Name, t.Prompt)
	}
	b.WriteString("\nFailures:\n")
	for _, f := range dedupe(failures) {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	b.WriteString("\nReply with only a JSON object in this shape, listing only the tools you change:\n" +
		`{"tools": {"<current tool name>": {"name": "<new name, optional>", "description": "<new description, optional>", "params": {"<parameter>": "<new parameter description>"}}}}`)
	return b.String()
}

func dedupe(lines []string) []string {
	var out []string
	for _, l := range lines {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func parsePatch(text string) (Patch, error) {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return Patch{}, fmt.Errorf("the proposer replied with no JSON patch: %q", firstLine(text))
	}
	p := Patch{Tools: map[string]ToolPatch{}}
	if err := json.Unmarshal([]byte(text[start:end+1]), &p); err != nil {
		return Patch{}, fmt.Errorf("the proposer's patch is not valid JSON: %w", err)
	}
	if p.Tools == nil {
		p.Tools = map[string]ToolPatch{}
	}
	return p, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

type patchedServer struct {
	eval.Server
	tools []*sdk.Tool
	real  map[string]string
}

func (p patchedServer) Tools(context.Context) ([]*sdk.Tool, error) { return p.tools, nil }

func (p patchedServer) Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	if real, ok := p.real[name]; ok {
		name = real
	}
	return p.Server.Call(ctx, name, args)
}

func apply(srv eval.Server, tools []*sdk.Tool, patch Patch) (eval.Server, error) {
	byName := map[string]*sdk.Tool{}
	for _, t := range tools {
		byName[t.Name] = t
	}
	for _, name := range slices.Sorted(maps.Keys(patch.Tools)) {
		if byName[name] == nil {
			return nil, fmt.Errorf("the patch changes %s, which the server does not have", name)
		}
	}
	out := patchedServer{Server: srv, real: map[string]string{}}
	taken := map[string]bool{}
	for _, t := range tools {
		tp, ok := patch.Tools[t.Name]
		if !ok {
			out.tools = append(out.tools, t)
			taken[t.Name] = true
			continue
		}
		nt := *t
		if tp.Name != "" && tp.Name != t.Name {
			nt.Name = tp.Name
			out.real[tp.Name] = t.Name
		}
		if tp.Description != "" {
			nt.Description = tp.Description
		}
		schema, err := withParamDescriptions(t.InputSchema, tp.Params)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		nt.InputSchema = schema
		out.tools = append(out.tools, &nt)
		taken[nt.Name] = true
	}
	if len(taken) != len(out.tools) {
		return nil, errors.New("the patch gives two tools the same name")
	}
	return out, nil
}

func withParamDescriptions(schema any, params map[string]string) (any, error) {
	if len(params) == 0 {
		return schema, nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	props, _ := s["properties"].(map[string]any)
	for name, desc := range params {
		prop, ok := props[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("the patch describes parameter %s, which the tool does not have", name)
		}
		prop["description"] = desc
	}
	return s, nil
}

func renameExpected(tasks []eval.Task, patch Patch) []eval.Task {
	out := slices.Clone(tasks)
	for i := range out {
		tools := slices.Clone(out[i].Expect.Tools)
		for j, name := range tools {
			if tp, ok := patch.Tools[name]; ok && tp.Name != "" {
				tools[j] = tp.Name
			}
		}
		out[i].Expect.Tools = tools
	}
	return out
}
