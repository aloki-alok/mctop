package eval

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/internal/spec"
	"github.com/aloki-alok/mctop/internal/trace"
	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Server interface {
	Tools(ctx context.Context) ([]*sdk.Tool, error)
	Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error)
}

type Run struct {
	Task            string        `json:"task"`
	Model           string        `json:"model"`
	Index           int           `json:"index"`
	Pass            bool          `json:"pass"`
	Failure         *Failure      `json:"failure,omitempty"`
	Steps           int           `json:"steps"`
	Usage           Usage         `json:"usage"`
	Duration        time.Duration `json:"duration_ns"`
	Fault           Fault         `json:"fault,omitempty"`
	Mode            Mode          `json:"mode,omitempty"`
	DuplicateWrites int           `json:"duplicate_writes,omitempty"`
	Polls           int           `json:"polls"`
	Transcript      []Message     `json:"transcript"`
}

type FailKind string

const (
	WrongTool      FailKind = "wrong tool"
	ToolError      FailKind = "tool error"
	GaveUp         FailKind = "gave up"
	WrongAnswer    FailKind = "wrong answer"
	StepLimit      FailKind = "step limit"
	ClaimedSuccess FailKind = "claimed success"
	Errored        FailKind = "error"
)

type Failure struct {
	Kind   FailKind `json:"kind"`
	Step   int      `json:"step"`
	Detail string   `json:"detail"`
}

type attempt struct {
	step    int
	tool    string
	known   bool
	isError bool
	result  string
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
	return traced(ctx, func(ctx context.Context) Run {
		return runTask(ctx, srv, srv, model, task, Run{Task: task.Name, Model: model.Name(), Index: index})
	})
}

func traced(ctx context.Context, do func(context.Context) Run) Run {
	ctx, span := trace.Start(ctx, "eval")
	start := time.Now()
	run := do(ctx)
	run.Duration = time.Since(start)
	span.Rename("eval " + run.Task)
	span.Set("mctop.eval.task", run.Task)
	span.Set("mctop.eval.model", run.Model)
	span.Set("mctop.eval.run", run.Index+1)
	span.Set("mctop.eval.pass", run.Pass)
	span.Set("mctop.eval.steps", run.Steps)
	span.Set("gen_ai.usage.input_tokens", run.Usage.InputTokens)
	span.Set("gen_ai.usage.output_tokens", run.Usage.OutputTokens)
	if run.Fault != "" {
		span.Set("mctop.eval.fault", string(run.Fault))
	}
	span.Set("mctop.eval.mode", run.Mode.Label())
	var err error
	if run.Failure != nil {
		span.Set("mctop.eval.failure", string(run.Failure.Kind))
		err = errors.New(string(run.Failure.Kind))
	}
	span.End(err)
	return run
}

func runTask(ctx context.Context, srv, agent Server, model Model, task Task, run Run) Run {
	tools, err := srv.Tools(ctx)
	if err != nil {
		run.Failure = &Failure{Kind: Errored, Detail: "list tools: " + err.Error()}
		return run
	}
	defs, toMCP := toolDefs(tools)
	offered := defs
	if run.Mode == ModeCode {
		offered = []ToolDef{codeToolDef(defs)}
	}
	if task.Reset != "" {
		reset := exec.CommandContext(ctx, "sh", "-c", task.Reset)
		reset.WaitDelay = time.Second
		if out, err := reset.CombinedOutput(); err != nil {
			run.Failure = &Failure{Kind: Errored, Detail: fmt.Sprintf("reset: %v: %s", err, strings.TrimSpace(string(out)))}
			return run
		}
	}
	if check := task.Expect.Check; check != nil && spec.CheckCall(ctx, srv, *check).Pass {
		run.Failure = &Failure{Kind: Errored, Detail: fmt.Sprintf("check %s passes before the agent acts, so it cannot prove this run; start each run from a clean server", check.Tool)}
		return run
	}

	run.Transcript = []Message{{Role: RoleUser, Text: task.Prompt}}
	var attempts []attempt
	lastResult := map[string]string{}
	for run.Steps < task.MaxSteps {
		run.Steps++
		turn, err := model.Next(ctx, run.Transcript, offered)
		if err != nil {
			run.Failure = &Failure{Kind: Errored, Step: run.Steps, Detail: "model error: " + err.Error()}
			return run
		}
		run.Usage.InputTokens += turn.Usage.InputTokens
		run.Usage.OutputTokens += turn.Usage.OutputTokens
		run.Transcript = append(run.Transcript, Message{Role: RoleAssistant, Text: turn.Text, Calls: turn.Calls})

		if len(turn.Calls) == 0 {
			run.Failure = judge(task.Expect, attempts, turn.Text, run.Steps)
			if run.Failure == nil && task.Expect.Check != nil {
				run.Failure = confirm(ctx, srv, *task.Expect.Check, run.Steps)
			}
			run.Pass = run.Failure == nil
			return run
		}
		for _, call := range turn.Calls {
			if run.Mode == ModeCode {
				result := Message{Role: RoleTool, CallID: call.ID, IsError: true, Text: fmt.Sprintf("unknown tool %q; use %s", call.Name, runCodeTool)}
				if call.Name == runCodeTool {
					var calls []codeCall
					result, calls = runCode(ctx, agent, defs, toMCP, call)
					for _, c := range calls {
						attempts = append(attempts, attempt{step: run.Steps, tool: c.tool, known: true, isError: c.isError, result: c.result})
					}
				}
				run.Transcript = append(run.Transcript, result)
				continue
			}
			name, known := toMCP[call.Name]
			if !known {
				name = call.Name
			}
			key := callKey(name, call.Args)
			result := callTool(ctx, agent, name, known, call)
			failed := result.IsError
			if f, ok := agent.(*faulty); ok && known && f.lastLanded {
				failed = false
			}
			attempts = append(attempts, attempt{step: run.Steps, tool: name, known: known, isError: failed, result: result.Text})
			if prev, ok := lastResult[key]; ok && !failed && prev == result.Text {
				run.Polls++
			}
			if !failed {
				lastResult[key] = result.Text
			} else {
				delete(lastResult, key)
			}
			run.Transcript = append(run.Transcript, result)
		}
	}
	run.Failure = &Failure{Kind: StepLimit, Step: run.Steps, Detail: fmt.Sprintf("no final answer within %d steps", task.MaxSteps)}
	return run
}

var errToolCall = errors.New(string(ToolError))

func callTool(ctx context.Context, srv Server, name string, known bool, call ToolCall) Message {
	msg := Message{Role: RoleTool, CallID: call.ID}
	if !known {
		msg.Text, msg.IsError = fmt.Sprintf("unknown tool %q", call.Name), true
		return msg
	}
	ctx, span := trace.Start(ctx, "tools/call "+name)
	span.Set("mcp.method.name", "tools/call")
	span.Set("gen_ai.tool.name", name)
	res, err := srv.Call(ctx, name, call.Args)
	if err != nil {
		msg.Text, msg.IsError = err.Error(), true
		span.End(errToolCall)
		return msg
	}
	msg.Text, msg.IsError = mcpclient.RenderContent(res.Content), res.IsError
	if res.IsError {
		span.End(errToolCall)
		return msg
	}
	span.End(nil)
	return msg
}

func judge(want Expect, attempts []attempt, answer string, finalStep int) *Failure {
	required := map[string]bool{}
	for _, tool := range want.Tools {
		required[tool] = true
	}
	succeeded := map[string]bool{}
	tried := map[string]bool{}
	for _, a := range attempts {
		tried[a.tool] = true
		if !a.isError {
			succeeded[a.tool] = true
		}
	}

	for _, tool := range want.Tools {
		if succeeded[tool] {
			continue
		}
		if tried[tool] {
			for _, a := range attempts {
				if a.tool == tool && a.isError {
					return &Failure{Kind: ToolError, Step: a.step, Detail: fmt.Sprintf("%s failed: %s", tool, firstLine(a.result))}
				}
			}
		}
		for _, a := range attempts {
			if required[a.tool] {
				continue
			}
			detail := fmt.Sprintf("called %s instead of %s", a.tool, tool)
			if !a.known {
				detail = fmt.Sprintf("called %s, which the server does not have, instead of %s", a.tool, tool)
			}
			return &Failure{Kind: WrongTool, Step: a.step, Detail: detail}
		}
		return &Failure{Kind: GaveUp, Step: finalStep, Detail: fmt.Sprintf("answered without calling %s", tool)}
	}

	if want.AnswerContains != "" && !strings.Contains(strings.ToLower(answer), strings.ToLower(want.AnswerContains)) {
		return &Failure{Kind: WrongAnswer, Step: finalStep, Detail: fmt.Sprintf("answer does not contain %q", want.AnswerContains)}
	}
	return nil
}

func confirm(ctx context.Context, srv Server, check spec.Call, step int) *Failure {
	if r := spec.CheckCall(ctx, srv, check); !r.Pass {
		return &Failure{Kind: ClaimedSuccess, Step: step, Detail: fmt.Sprintf("the agent reported success, but check %s: %s", check.Tool, r.Detail)}
	}
	return nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	const max = 160
	if len(line) > max {
		line = line[:max] + "..."
	}
	return line
}
