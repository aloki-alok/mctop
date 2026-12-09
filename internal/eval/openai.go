package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type OpenAI struct {
	BaseURL string
	Key     string
	Model   string
}

func (o *OpenAI) Name() string { return "openai:" + o.Model }

type oaMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Parameters  any    `json:"parameters"`
	} `json:"function"`
}

type oaResponse struct {
	Choices []struct {
		Message oaMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (o *OpenAI) Next(ctx context.Context, msgs []Message, tools []ToolDef) (Turn, error) {
	body := map[string]any{"model": o.Model, "messages": toOpenAI(msgs)}
	if len(tools) > 0 {
		defs := make([]oaTool, len(tools))
		for i, t := range tools {
			defs[i].Type = "function"
			defs[i].Function.Name = t.Name
			defs[i].Function.Description = t.Description
			defs[i].Function.Parameters = t.Schema
		}
		body["tools"] = defs
	}

	headers := map[string]string{}
	if o.Key != "" {
		headers["Authorization"] = "Bearer " + o.Key
	}
	var resp oaResponse
	if err := postJSON(ctx, strings.TrimSuffix(o.BaseURL, "/")+"/chat/completions", headers, body, &resp); err != nil {
		return Turn{}, err
	}
	if len(resp.Choices) == 0 {
		return Turn{}, fmt.Errorf("openai: response has no choices")
	}

	msg := resp.Choices[0].Message
	turn := Turn{Usage: Usage{InputTokens: resp.Usage.PromptTokens, OutputTokens: resp.Usage.CompletionTokens}}
	if msg.Content != nil {
		turn.Text = *msg.Content
	}
	for _, tc := range msg.ToolCalls {
		var args map[string]any
		if tc.Function.Arguments != "" {
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				args = map[string]any{"_unparsed": tc.Function.Arguments}
			}
		}
		if args == nil {
			args = map[string]any{}
		}
		turn.Calls = append(turn.Calls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Args: args})
	}
	return turn, nil
}

func toOpenAI(msgs []Message) []oaMessage {
	out := make([]oaMessage, 0, len(msgs))
	for _, m := range msgs {
		text := m.Text
		om := oaMessage{Role: string(m.Role), Content: &text, ToolCallID: m.CallID}
		for _, c := range m.Calls {
			var tc oaToolCall
			tc.ID, tc.Type = c.ID, "function"
			tc.Function.Name = c.Name
			args, _ := json.Marshal(c.Args)
			tc.Function.Arguments = string(args)
			om.ToolCalls = append(om.ToolCalls, tc)
		}
		if m.Role == RoleAssistant && len(m.Calls) > 0 && text == "" {
			om.Content = nil
		}
		out = append(out, om)
	}
	return out
}
