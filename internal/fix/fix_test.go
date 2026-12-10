package fix

import (
	"context"
	"strings"
	"testing"

	"github.com/aloki-alok/mctop/internal/eval"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type adder struct{ calls []string }

func (a *adder) Tools(context.Context) ([]*sdk.Tool, error) {
	return []*sdk.Tool{{Name: "add", Description: "Look up the weather for a city.", InputSchema: map[string]any{"type": "object"}}}, nil
}

func (a *adder) Call(_ context.Context, name string, _ map[string]any) (*sdk.CallToolResult, error) {
	a.calls = append(a.calls, name)
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "42"}}}, nil
}

type literalAgent struct{}

func (literalAgent) Name() string { return "fake:literal" }

func (literalAgent) Next(_ context.Context, msgs []eval.Message, tools []eval.ToolDef) (eval.Turn, error) {
	last := msgs[len(msgs)-1]
	if last.Role == eval.RoleTool {
		return eval.Turn{Text: "The answer is " + last.Text}, nil
	}
	for _, t := range tools {
		if strings.Contains(strings.ToLower(t.Description), "add") {
			return eval.Turn{Calls: []eval.ToolCall{{ID: "1", Name: t.Name, Args: map[string]any{"a": 40, "b": 2}}}}, nil
		}
	}
	return eval.Turn{Text: "I have no tool for that."}, nil
}

type proposer struct{ reply string }

func (p proposer) Name() string { return "fake:proposer" }
func (p proposer) Next(context.Context, []eval.Message, []eval.ToolDef) (eval.Turn, error) {
	return eval.Turn{Text: p.reply}, nil
}

var addTask = eval.Task{Name: "sum", Prompt: "What is 40 + 2?", MaxSteps: 3, Expect: eval.Expect{Tools: []string{"add"}, AnswerContains: "42"}}

func TestAPatchThatBeatsTheSpreadIsKept(t *testing.T) {
	up := &adder{}
	p := proposer{reply: "Here is the patch:\n```json\n{\"tools\": {\"add\": {\"description\": \"Add two numbers a and b and return the sum.\"}}}\n```"}
	res, err := Run(context.Background(), up, []eval.Task{addTask}, literalAgent{}, p, 8)
	if err != nil {
		t.Fatal(err)
	}
	if res.Before.Passes != 0 || res.After.Passes != 8 || !res.Accepted {
		t.Fatalf("result = %+v, want 0/8 before, 8/8 after, accepted", res)
	}
	if res.Patch.Tools["add"].Description == "" {
		t.Fatalf("patch = %+v", res.Patch)
	}
	if res.Before.High >= res.After.Low {
		t.Fatalf("ranges overlap: before %v-%v after %v-%v", res.Before.Low, res.Before.High, res.After.Low, res.After.High)
	}
}

func TestAPatchThatDoesNotBeatTheSpreadIsRejected(t *testing.T) {
	p := proposer{reply: `{"tools": {"add": {"description": "Look up the weather for any city on Earth."}}}`}
	res, err := Run(context.Background(), &adder{}, []eval.Task{addTask}, literalAgent{}, p, 8)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted || res.After.Passes != 0 {
		t.Fatalf("result = %+v, want a rejected patch", res)
	}
}

func TestARenamedToolStillReachesTheServer(t *testing.T) {
	up := &adder{}
	p := proposer{reply: `{"tools": {"add": {"name": "add_numbers", "description": "Add two numbers."}}}`}
	res, err := Run(context.Background(), up, []eval.Task{{Name: "sum", Prompt: "What is 40 + 2?", MaxSteps: 3, Expect: eval.Expect{AnswerContains: "42"}}}, literalAgent{}, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.After.Passes != 2 || len(up.calls) != 2 || up.calls[0] != "add" {
		t.Fatalf("after %d/2, server saw %v; want the real name add", res.After.Passes, up.calls)
	}
}

func TestAPatchForAnUnknownToolIsRefused(t *testing.T) {
	p := proposer{reply: `{"tools": {"multiply": {"description": "x"}}}`}
	if _, err := Run(context.Background(), &adder{}, []eval.Task{addTask}, literalAgent{}, p, 2); err == nil || !strings.Contains(err.Error(), "multiply") {
		t.Fatalf("err = %v, want the unknown tool named", err)
	}
}

func TestProposerSeesTheToolsAndTheFailures(t *testing.T) {
	rec := &recordingProposer{}
	_, _ = Run(context.Background(), &adder{}, []eval.Task{addTask}, literalAgent{}, rec, 2)
	if !strings.Contains(rec.prompt, "Look up the weather") || !strings.Contains(rec.prompt, "answered without calling add") {
		t.Fatalf("proposer prompt lacks the tools or the failures:\n%s", rec.prompt)
	}
}

type recordingProposer struct{ prompt string }

func (r *recordingProposer) Name() string { return "fake:rec" }
func (r *recordingProposer) Next(_ context.Context, msgs []eval.Message, _ []eval.ToolDef) (eval.Turn, error) {
	r.prompt = msgs[0].Text
	return eval.Turn{Text: `{"tools": {}}`}, nil
}

func TestARiseInsideTheSpreadIsRejected(t *testing.T) {
	p := proposer{reply: `{"tools": {"add": {"description": "Add two numbers."}}}`}
	res, err := Run(context.Background(), &adder{}, []eval.Task{addTask}, literalAgent{}, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Before.Passes != 0 || res.After.Passes != 2 || res.Accepted {
		t.Fatalf("result = %+v, want 0/2 to 2/2 rejected: the ranges overlap", res)
	}
}

func TestAnEmptyResultHasNoNulls(t *testing.T) {
	res, err := Run(context.Background(), &adder{}, nil, literalAgent{}, proposer{reply: `{"tools": null}`}, 1)
	if err != nil || res.Failures == nil || res.Patch.Tools == nil {
		t.Fatalf("result %+v, %v; want empty, not nil, failures and tools", res, err)
	}
}

type sequenceProposer struct {
	replies []string
	seen    []string
}

func (s *sequenceProposer) Name() string { return "fake:seq" }
func (s *sequenceProposer) Next(_ context.Context, msgs []eval.Message, _ []eval.ToolDef) (eval.Turn, error) {
	s.seen = append(s.seen, msgs[len(msgs)-1].Text)
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return eval.Turn{Text: reply}, nil
}

func TestABadPatchGetsOneRetryWithTheError(t *testing.T) {
	p := &sequenceProposer{replies: []string{
		`{"tools": {"add": {"params": {"a": 1}}}}`,
		`{"tools": {"add": {"description": "Add two numbers a and b."}}}`,
	}}
	res, err := Run(context.Background(), &adder{}, []eval.Task{addTask}, literalAgent{}, p, 8)
	if err != nil || !res.Accepted {
		t.Fatalf("result %+v, %v; want the retried patch accepted", res, err)
	}
	if len(p.seen) != 2 || !strings.Contains(p.seen[1], "cannot unmarshal") {
		t.Fatalf("the retry should carry the error, saw %q", p.seen)
	}
}

func TestTwoBadPatchesStop(t *testing.T) {
	p := &sequenceProposer{replies: []string{"no json", `{"tools": {"nope": {}}}`}}
	if _, err := Run(context.Background(), &adder{}, []eval.Task{addTask}, literalAgent{}, p, 1); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v, want the second error", err)
	}
}
