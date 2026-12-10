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
	}
	for _, reply := range cut {
		r := CheckCall(context.Background(), replyCaller(reply), Call{Tool: "get_page"})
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
	}
	for _, reply := range whole {
		if r := CheckCall(context.Background(), replyCaller(reply), Call{Tool: "list"}); !r.Pass {
			t.Errorf("reply %q failed: %s", reply, r.Detail)
		}
	}
}

func TestCheckCallFailsRepliesOverTheTokenBudget(t *testing.T) {
	big := replyCaller(strings.Repeat("abcd", 10_001))
	if r := CheckCall(context.Background(), big, Call{Tool: "dump"}); r.Pass || !strings.Contains(r.Detail, "10000") {
		t.Fatalf("a 10,001-token reply passed the default budget: %+v", r)
	}
	if r := CheckCall(context.Background(), replyCaller(strings.Repeat("abcd", 9_999)), Call{Tool: "dump"}); !r.Pass {
		t.Fatalf("a 9,999-token reply failed the default budget: %s", r.Detail)
	}
	raised := Call{Tool: "dump", Assert: Assert{MaxTokens: 20_000}}
	if r := CheckCall(context.Background(), big, raised); !r.Pass {
		t.Fatalf("max_tokens 20000 should let a 10,001-token reply pass: %s", r.Detail)
	}
	lowered := Call{Tool: "dump", Assert: Assert{MaxTokens: 100}}
	if r := CheckCall(context.Background(), replyCaller(strings.Repeat("abcd", 101)), lowered); r.Pass {
		t.Fatal("max_tokens 100 should fail a 101-token reply")
	}
}
