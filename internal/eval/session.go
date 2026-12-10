package eval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"
)

const (
	maxSessionLine     = 64 << 20
	maxAnswerSnippet   = 40
	minAnswerSnippet   = 2
	taskNameWords      = 4
	claudeMCPToolStart = "mcp__"
)

type sessionLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type sessionBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Text      string          `json:"text"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

type sessionTurn struct {
	prompt     string
	tools      []string
	calls      map[string]bool
	lastResult string
	answer     string
}

func TasksFromClaudeSession(r io.Reader, server string) ([]Task, error) {
	prefix := claudeMCPToolStart + server + "__"
	var tasks []Task
	var turn *sessionTurn
	finish := func() {
		if turn != nil && len(turn.tools) > 0 {
			tasks = append(tasks, turn.task(len(tasks)+1))
		}
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), maxSessionLine)
	for n := 1; sc.Scan(); n++ {
		var line sessionLine
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return nil, fmt.Errorf("session line %d: %w", n, err)
		}
		if line.IsSidechain || line.IsMeta || (line.Type != "user" && line.Type != "assistant") {
			continue
		}
		blocks, prompt := parseContent(line.Message.Content)
		if line.Type == "user" && prompt != "" {
			finish()
			turn = &sessionTurn{prompt: prompt, calls: map[string]bool{}}
			continue
		}
		if turn != nil {
			turn.read(line.Type, blocks, prefix)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	finish()
	return tasks, nil
}

func parseContent(raw json.RawMessage) (blocks []sessionBlock, prompt string) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return nil, strings.TrimSpace(text)
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return nil, ""
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "tool_result":
			return blocks, ""
		case "text":
			parts = append(parts, b.Text)
		}
	}
	return blocks, strings.TrimSpace(strings.Join(parts, "\n"))
}

func (t *sessionTurn) read(role string, blocks []sessionBlock, prefix string) {
	for _, b := range blocks {
		switch {
		case role == "assistant" && b.Type == "tool_use" && strings.HasPrefix(b.Name, prefix):
			t.calls[b.ID] = true
			if tool := strings.TrimPrefix(b.Name, prefix); !slices.Contains(t.tools, tool) {
				t.tools = append(t.tools, tool)
			}
		case role == "assistant" && b.Type == "text" && strings.TrimSpace(b.Text) != "":
			t.answer = b.Text
		case role == "user" && b.Type == "tool_result" && t.calls[b.ToolUseID]:
			t.lastResult = resultText(b.Content)
		}
	}
}

func resultText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var blocks []sessionBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func (t *sessionTurn) task(index int) Task {
	task := Task{Name: fmt.Sprintf("%s-%d", slug(t.prompt), index), Prompt: t.prompt, Expect: Expect{Tools: t.tools}}
	for _, c := range snippets(t.lastResult) {
		if strings.Contains(t.answer, c) {
			task.Expect.AnswerContains = c
			break
		}
	}
	return task
}

func snippets(result string) []string {
	var out []string
	if result != "" && len(result) <= maxAnswerSnippet && !strings.Contains(result, "\n") {
		out = append(out, result)
	}
	var v any
	if json.Unmarshal([]byte(result), &v) == nil {
		out = append(out, scalars(v)...)
	}
	return out
}

func scalars(v any) []string {
	switch x := v.(type) {
	case map[string]any:
		var out []string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, scalars(x[k])...)
		}
		return out
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, scalars(e)...)
		}
		return out
	case string, float64:
		if s := fmt.Sprint(x); len(s) >= minAnswerSnippet && len(s) <= maxAnswerSnippet {
			return []string{s}
		}
	}
	return nil
}

func slug(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) > taskNameWords {
		words = words[:taskNameWords]
	}
	if len(words) == 0 {
		return "task"
	}
	return strings.Join(words, "-")
}
