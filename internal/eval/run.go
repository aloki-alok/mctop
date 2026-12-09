package eval

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Server interface {
	Tools(ctx context.Context) ([]*sdk.Tool, error)
	Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error)
}

type Run struct {
	Task       string        `json:"task"`
	Model      string        `json:"model"`
	Index      int           `json:"index"`
	Pass       bool          `json:"pass"`
	Reason     string        `json:"reason,omitempty"`
	Steps      int           `json:"steps"`
	Usage      Usage         `json:"usage"`
	Duration   time.Duration `json:"duration_ns"`
	Transcript []Message     `json:"transcript"`
}

var unsafeToolChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

const maxToolName = 64

func toolDefs(tools []*sdk.Tool) ([]ToolDef, map[string]string) {
	defs := make([]ToolDef, 0, len(tools))
	toMCP := make(map[string]string, len(tools))
	for _, t := range tools {
		name := unsafeToolChars.ReplaceAllString(t.Name, "_")
		if len(name) > maxToolName {
			name = name[:maxToolName]
		}
		for base, n := name, 2; toMCP[name] != ""; n++ {
			suffix := fmt.Sprintf("_%d", n)
			name = base[:min(len(base), maxToolName-len(suffix))] + suffix
		}
		toMCP[name] = t.Name
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		defs = append(defs, ToolDef{Name: name, Description: t.Description, Schema: schema})
	}
	return defs, toMCP
}

func RunTask(ctx context.Context, srv Server, model Model, task Task, index int) Run {
	start := time.Now()
	run := runTask(ctx, srv, model, task, Run{Task: task.Name, Model: model.Name(), Index: index})
	run.Duration = time.Since(start)
	return run
}

func runTask(ctx context.Context, srv Server, model Model, task Task, run Run) Run {

	tools, err := srv.Tools(ctx)
	if err != nil {
		run.Reason = "list tools: " + err.Error()
		return run
	}
	defs, toMCP := toolDefs(tools)

	run.Transcript = []Message{{Role: RoleUser, Text: task.Prompt}}
	succeeded := map[string]bool{}
	for run.Steps < task.MaxSteps {
		run.Steps++
		turn, err := model.Next(ctx, run.Transcript, defs)
		if err != nil {
			run.Reason = "model error: " + err.Error()
			return run
		}
		run.Usage.InputTokens += turn.Usage.InputTokens
		run.Usage.OutputTokens += turn.Usage.OutputTokens
		run.Transcript = append(run.Transcript, Message{Role: RoleAssistant, Text: turn.Text, Calls: turn.Calls})

		if len(turn.Calls) == 0 {
			run.Pass, run.Reason = judge(task.Expect, succeeded, turn.Text)
			return run
		}
		for _, call := range turn.Calls {
			result := callTool(ctx, srv, toMCP, call)
			if !result.IsError {
				succeeded[toMCP[call.Name]] = true
			}
			run.Transcript = append(run.Transcript, result)
		}
	}
	run.Reason = fmt.Sprintf("no final answer within %d steps", task.MaxSteps)
	return run
}

func callTool(ctx context.Context, srv Server, toMCP map[string]string, call ToolCall) Message {
	msg := Message{Role: RoleTool, CallID: call.ID}
	name, ok := toMCP[call.Name]
	if !ok {
		msg.Text, msg.IsError = fmt.Sprintf("unknown tool %q", call.Name), true
		return msg
	}
	res, err := srv.Call(ctx, name, call.Args)
	if err != nil {
		msg.Text, msg.IsError = err.Error(), true
		return msg
	}
	msg.Text, msg.IsError = mcpclient.RenderContent(res.Content), res.IsError
	return msg
}

func judge(want Expect, succeeded map[string]bool, answer string) (bool, string) {
	for _, tool := range want.Tools {
		if !succeeded[tool] {
			return false, fmt.Sprintf("never called %s successfully", tool)
		}
	}
	if want.AnswerContains != "" && !strings.Contains(strings.ToLower(answer), strings.ToLower(want.AnswerContains)) {
		return false, fmt.Sprintf("answer does not contain %q", want.AnswerContains)
	}
	return true, ""
}
