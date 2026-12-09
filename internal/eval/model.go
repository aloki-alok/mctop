package eval

import (
	"context"
	"fmt"
	"os"
	"strings"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role    Role       `json:"role"`
	Text    string     `json:"text,omitempty"`
	Calls   []ToolCall `json:"calls,omitempty"`
	CallID  string     `json:"call_id,omitempty"`
	IsError bool       `json:"is_error,omitempty"`
}

type ToolCall struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type ToolDef struct {
	Name        string
	Description string
	Schema      any
}

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type Turn struct {
	Text  string
	Calls []ToolCall
	Usage Usage
}

type Model interface {
	Name() string
	Next(ctx context.Context, msgs []Message, tools []ToolDef) (Turn, error)
}

func ParseModel(ref string) (Model, error) {
	provider, name, ok := strings.Cut(ref, ":")
	if !ok || name == "" {
		return nil, fmt.Errorf("model %q must be provider:name, such as openai:gpt-4.1-mini or anthropic:claude-sonnet-5-5", ref)
	}
	switch provider {
	case "openai":
		key := os.Getenv("OPENAI_API_KEY")
		base := os.Getenv("OPENAI_BASE_URL")
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return &OpenAI{BaseURL: base, Key: key, Model: name}, nil
	case "anthropic":
		key := os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("anthropic models need ANTHROPIC_API_KEY")
		}
		base := os.Getenv("ANTHROPIC_BASE_URL")
		if base == "" {
			base = "https://api.anthropic.com"
		}
		return &Anthropic{BaseURL: base, Key: key, Model: name}, nil
	}
	return nil, fmt.Errorf("unknown provider %q: use openai (any OpenAI-compatible API) or anthropic", provider)
}
