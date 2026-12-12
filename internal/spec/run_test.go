package spec

import (
	"context"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type replyCaller string

func (r replyCaller) Call(context.Context, string, map[string]any) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(r)}}}, nil
}

func TestCheckCallFailsCutReplies(t *testing.T) {
	cut := []string{
		`{"body": "The first part of the page...[truncated 2044 chars]"}`,
		`{"body": "line one\nline two… [Truncated]"}`,
		`log tail (output truncated)`,
		`"description": "a long text ... 3120 more characters"`,
		`<truncated 900 bytes>`,
		`{"text": "the start [... truncated 5 lines]"}`,
		`{"text": "the start [2044 chars omitted]"}`,
		`partial file <response clipped>`,
	}
	for _, reply := range cut {
		r := callResults(context.Background(), replyCaller(reply), []Call{{Tool: "get_page"}})[0]
		if r.Pass {
			t.Errorf("reply %q passed, want a cut-reply failure", reply)
		}
		if !strings.Contains(r.Detail, "next call") {
			t.Errorf("detail %q does not name the fix", r.Detail)
		}
	}
}

func TestCheckCallPassesWholeRepliesWithANextPage(t *testing.T) {
	whole := []string{
		`{"items": [1, 2, 3], "next_cursor": "abc", "note": "47 more items, call again with cursor"}`,
		`The truncated cone has a volume of 12 cubic metres.`,
		`[3 more results]`,
		`The cone (truncated) at the top is 3 metres wide.`,
		`x = arr[truncated] + f(truncated)`,
	}
	for _, reply := range whole {
		if r := callResults(context.Background(), replyCaller(reply), []Call{{Tool: "list"}})[0]; !r.Pass {
			t.Errorf("reply %q failed: %s", reply, r.Detail)
		}
	}
}

func TestCheckCallFailsRepliesOverTheTokenBudget(t *testing.T) {
	big := replyCaller(strings.Repeat("abcd", 10_001))
	if r := callResults(context.Background(), big, []Call{{Tool: "dump"}})[0]; r.Pass || !strings.Contains(r.Detail, "10000") {
		t.Fatalf("a 10,001-token reply passed the default budget: %+v", r)
	}
	if r := callResults(context.Background(), replyCaller(strings.Repeat("abcd", 9_999)), []Call{{Tool: "dump"}})[0]; !r.Pass {
		t.Fatalf("a 9,999-token reply failed the default budget: %s", r.Detail)
	}
	raised := Call{Tool: "dump", Assert: Assert{MaxTokens: 20_000}}
	if r := callResults(context.Background(), big, []Call{raised})[0]; !r.Pass {
		t.Fatalf("max_tokens 20000 should let a 10,001-token reply pass: %s", r.Detail)
	}
	lowered := Call{Tool: "dump", Assert: Assert{MaxTokens: 100}}
	if r := callResults(context.Background(), replyCaller(strings.Repeat("abcd", 101)), []Call{lowered})[0]; r.Pass {
		t.Fatal("max_tokens 100 should fail a 101-token reply")
	}
}

func TestRunChecksReplySizeButCheckCallDoesNot(t *testing.T) {
	big := replyCaller(strings.Repeat("abcd", 10_001) + " [truncated 20 chars]")
	if r := CheckCall(context.Background(), big, Call{Tool: "list_all"}); !r.Pass {
		t.Fatalf("an eval state check is judged on content, not reply size: %s", r.Detail)
	}
	results := callResults(context.Background(), big, []Call{{Tool: "list_all"}})
	if len(results) != 1 || results[0].Pass {
		t.Fatalf("mctop test should fail the big cut reply: %+v", results)
	}
}

func TestExpectedErrorRepliesSkipTheSizeChecks(t *testing.T) {
	no := false
	errReply := errorCaller(strings.Repeat("stack frame\n", 5000))
	results := callResults(context.Background(), errReply, []Call{{Tool: "boom", Assert: Assert{NotError: &no}}})
	if !results[0].Pass {
		t.Fatalf("an expected error with a long body passed before and must still pass: %s", results[0].Detail)
	}
}

type errorCaller string

func (e errorCaller) Call(context.Context, string, map[string]any) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: string(e)}}}, nil
}

func callResults(ctx context.Context, c Caller, calls []Call) []Result {
	results, _ := runCalls(ctx, c, calls)
	return results
}

type linkCaller struct{}

func (linkCaller) Call(context.Context, string, map[string]any) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{Content: []sdk.Content{
		&sdk.TextContent{Text: "see the file"},
		&sdk.ResourceLink{URI: "file:///report.txt", Name: "report"},
	}}, nil
}

func TestRunCallsCollectsResourceLinks(t *testing.T) {
	_, links := runCalls(context.Background(), linkCaller{}, []Call{{Tool: "export"}})
	if len(links) != 1 || links[0].URI != "file:///report.txt" {
		t.Fatalf("links %v, want file:///report.txt", links)
	}
}

type imageCaller int

func (n imageCaller) Call(context.Context, string, map[string]any) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.ImageContent{MIMEType: "image/png", Data: make([]byte, int(n))}}}, nil
}

func TestTokenBudgetCountsBinaryContentAtItsSentSize(t *testing.T) {
	if r := callResults(context.Background(), imageCaller(40_000), []Call{{Tool: "screenshot"}})[0]; r.Pass {
		t.Fatal("a 40 KB image is about 13,000 tokens of base64 and must fail the default budget")
	}
	if r := callResults(context.Background(), imageCaller(3_000), []Call{{Tool: "icon"}})[0]; !r.Pass {
		t.Fatalf("a 3 KB image fits the budget: %s", r.Detail)
	}
}
