package eval

import (
	"context"
	"strings"
)

const anthropicMaxTokens = 4096

type Anthropic struct {
	BaseURL string
	Key     string
	Model   string
}

func (a *Anthropic) Name() string { return "anthropic:" + a.Model }

type anBlock struct {
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Input     any    `json:"input,omitempty"`
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type anMessage struct {
	Role    string    `json:"role"`
	Content []anBlock `json:"content"`
}

type anResponse struct {
	Content []anBlock `json:"content"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func (a *Anthropic) Next(ctx context.Context, msgs []Message, tools []ToolDef) (Turn, error) {
	body := map[string]any{"model": a.Model, "max_tokens": anthropicMaxTokens, "messages": toAnthropic(msgs)}
	if len(tools) > 0 {
		defs := make([]map[string]any, len(tools))
		for i, t := range tools {
			defs[i] = map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema}
		}
		body["tools"] = defs
	}
	headers := map[string]string{"x-api-key": a.Key, "anthropic-version": "2023-06-01"}

	var resp anResponse
	if err := postJSON(ctx, strings.TrimSuffix(a.BaseURL, "/")+"/v1/messages", headers, body, &resp); err != nil {
		return Turn{}, err
	}
	turn := Turn{Usage: Usage{InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}}
	var text []string
	for _, b := range resp.Content {
		switch b.Type {
		case "text":
			text = append(text, b.Text)
		case "tool_use":
			args, _ := b.Input.(map[string]any)
			if args == nil {
				args = map[string]any{}
			}
			turn.Calls = append(turn.Calls, ToolCall{ID: b.ID, Name: b.Name, Args: args})
		}
	}
	turn.Text = strings.Join(text, "\n")
	return turn, nil
}

func toAnthropic(msgs []Message) []anMessage {
	var out []anMessage
	for _, m := range msgs {
		var role string
		var blocks []anBlock
		switch m.Role {
		case RoleUser:
			role = "user"
			blocks = []anBlock{{Type: "text", Text: m.Text}}
		case RoleAssistant:
			role = "assistant"
			if m.Text != "" {
				blocks = append(blocks, anBlock{Type: "text", Text: m.Text})
			}
			for _, c := range m.Calls {
				input := c.Args
				if input == nil {
					input = map[string]any{}
				}
				blocks = append(blocks, anBlock{Type: "tool_use", ID: c.ID, Name: c.Name, Input: input})
			}
		case RoleTool:
			role = "user"
			blocks = []anBlock{{Type: "tool_result", ToolUseID: m.CallID, Content: m.Text, IsError: m.IsError}}
		}
		if n := len(out); n > 0 && out[n-1].Role == role && role == "user" {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			continue
		}
		out = append(out, anMessage{Role: role, Content: blocks})
	}
	return out
}
