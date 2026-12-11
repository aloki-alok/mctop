package clients

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func tools(n int) []*sdk.Tool {
	out := make([]*sdk.Tool, n)
	for i := range out {
		out[i] = &sdk.Tool{Name: fmt.Sprintf("tool_%d", i), Description: "Does one thing well enough."}
	}
	return out
}

func resultFor(t *testing.T, rs []Result, client string) Result {
	t.Helper()
	for _, r := range rs {
		if r.Client == client {
			return r
		}
	}
	t.Fatalf("no result for %s", client)
	return Result{}
}

func TestEveryClientInTheIssueIsChecked(t *testing.T) {
	rs := Check(Server{Target: "https://mcp.example.com/mcp", Tools: tools(1)})
	var names []string
	for _, r := range rs {
		names = append(names, r.Client)
	}
	want := []string{"Claude Code", "claude.ai", "Messages API", "VS Code", "Cursor", "Codex", "ChatGPT", "Gemini CLI", "Windsurf", "Zed", "Goose"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("clients %v, want %v", names, want)
	}
}

func TestEveryLimitNamesItsSourceAndCheckDate(t *testing.T) {
	for _, c := range table {
		for _, l := range c.Limits {
			if !strings.HasPrefix(l.Source, "https://") || len(l.Checked) != len("2026-12-11") {
				t.Errorf("%s %v: source %q checked %q", c.Name, l.Kind, l.Source, l.Checked)
			}
		}
	}
}

func TestASmallPublicServerWorksInClaudeCode(t *testing.T) {
	r := resultFor(t, Check(Server{Target: "https://mcp.example.com/mcp", Tools: tools(3)}), "Claude Code")
	if r.Status() != Works {
		t.Fatalf("Claude Code: %+v", r)
	}
}

func TestAClientWithoutAPublishedLimitIsUnknownNotWorks(t *testing.T) {
	r := resultFor(t, Check(Server{Target: "https://mcp.example.com/mcp", Tools: tools(3)}), "Cursor")
	if r.Status() != Unknown || !contains(r.Unknown, "tools") {
		t.Fatalf("Cursor: %+v", r)
	}
}

func TestToolCountLimits(t *testing.T) {
	if r := resultFor(t, Check(Server{Target: "uvx srv", Tools: tools(128)}), "VS Code"); r.Status() == Breaks {
		t.Fatalf("VS Code at 128: %+v", r)
	}
	if r := resultFor(t, Check(Server{Target: "uvx srv", Tools: tools(129)}), "VS Code"); r.Status() != Breaks || !strings.Contains(r.Breaks[0].Message, "129 tools") {
		t.Fatalf("VS Code at 129: %+v", r)
	}
	if r := resultFor(t, Check(Server{Target: "uvx srv", Tools: tools(129)}), "Windsurf"); r.Status() != Unknown || len(r.Unknown) != 5 {
		t.Fatalf("Windsurf with no sourced limits: %+v", r)
	}
	if r := resultFor(t, Check(Server{Target: "uvx srv", Tools: tools(500)}), "Claude Code"); r.Status() != Works {
		t.Fatalf("Claude Code at 500: %+v", r)
	}
}

func TestGeminiCountsItsPrefixInTheNameLimit(t *testing.T) {
	long := &sdk.Tool{Name: strings.Repeat("a", 50), Description: "x"}
	rs := Check(Server{Name: "notes-server", Target: "uvx srv", Tools: []*sdk.Tool{long}})
	r := resultFor(t, rs, "Gemini CLI")
	if r.Status() != Breaks || !strings.Contains(r.Breaks[0].Message, "mcp_notes-server_") {
		t.Fatalf("Gemini: %+v", r)
	}
	if r := resultFor(t, rs, "Claude Code"); r.Status() != Works {
		t.Fatalf("Claude Code with a 50-char name: %+v", r)
	}
	short := Check(Server{Name: "n", Target: "uvx srv", Tools: []*sdk.Tool{{Name: strings.Repeat("a", 57)}}})
	if r := resultFor(t, short, "Gemini CLI"); r.Status() == Breaks {
		t.Fatalf("Gemini at exactly 63: %+v", r)
	}
}

func TestClaudeCodeNameAndDescriptionCaps(t *testing.T) {
	long := []*sdk.Tool{
		{Name: strings.Repeat("n", 129), Description: "x"},
		{Name: "big", Description: strings.Repeat("d", 4097)},
	}
	r := resultFor(t, Check(Server{Target: "uvx srv", Tools: long}), "Claude Code")
	if len(r.Breaks) != 2 {
		t.Fatalf("Claude Code: %+v", r)
	}
}

func TestInstructionsPastWhatAClientReads(t *testing.T) {
	rs := Check(Server{Target: "https://mcp.example.com/mcp", Instructions: strings.Repeat("i", 600), Tools: tools(1)})
	for _, name := range []string{"Codex", "ChatGPT"} {
		if r := resultFor(t, rs, name); r.Status() != Breaks || !strings.Contains(r.Breaks[0].Message, "512") {
			t.Fatalf("%s: %+v", name, r)
		}
	}
	if r := resultFor(t, rs, "Claude Code"); r.Status() != Works {
		t.Fatalf("Claude Code with 600 chars: %+v", r)
	}
}

func TestTransportLimits(t *testing.T) {
	cases := []struct {
		target string
		sse    bool
		client string
		breaks bool
	}{
		{"uvx srv", false, "claude.ai", true},
		{"uvx srv", false, "Messages API", true},
		{"uvx srv", false, "Claude Code", false},
		{"http://localhost:3000/mcp", false, "claude.ai", true},
		{"https://10.0.0.5/mcp", false, "Messages API", true},
		{"https://mcp.example.com:8443/mcp", false, "claude.ai", true},
		{"https://mcp.example.com/mcp", false, "claude.ai", false},
		{"https://mcp.example.com:443/mcp", false, "ChatGPT", false},
		{"http://mcp.example.com/mcp", false, "Messages API", false},
		{"https://mcp.example.com/sse", true, "Codex", true},
		{"https://mcp.example.com/sse", true, "ChatGPT", true},
		{"https://mcp.example.com/sse", true, "Messages API", false},
	}
	for _, c := range cases {
		r := resultFor(t, Check(Server{Target: c.target, SSE: c.sse, Tools: tools(1)}), c.client)
		if (r.Status() == Breaks) != c.breaks {
			t.Errorf("%s on %s (sse %v): %+v", c.client, c.target, c.sse, r)
		}
	}
}

func TestEveryBreakNamesAFix(t *testing.T) {
	rs := Check(Server{Target: "uvx srv", SSE: true, Instructions: strings.Repeat("i", 5000), Tools: append(tools(200), &sdk.Tool{Name: strings.Repeat("n", 200), Description: strings.Repeat("d", 5000)})})
	for _, r := range rs {
		for _, b := range r.Breaks {
			if b.Message == "" || b.Fix == "" {
				t.Errorf("%s: %+v", r.Client, b)
			}
		}
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func TestPrivateHostsAreNotPublic(t *testing.T) {
	for _, target := range []string{
		"https://localhost./mcp",
		"https://LOCALHOST/mcp",
		"https://box.local./mcp",
		"https://127.1/mcp",
		"https://100.101.2.3/mcp",
		"https://myhost/mcp",
		"https://router.lan/mcp",
		"https://nas.home.arpa/mcp",
		"https://[::1]/mcp",
		"https://[::ffff:127.0.0.1]/mcp",
	} {
		r := resultFor(t, Check(Server{Target: target, Tools: tools(1)}), "claude.ai")
		if r.Status() != Breaks {
			t.Errorf("%s read as public: %+v", target, r)
		}
	}
	if r := resultFor(t, Check(Server{Target: "https://MCP.Example.com./mcp", Tools: tools(1)}), "claude.ai"); r.Status() == Breaks {
		t.Errorf("a public host with a trailing dot broke: %+v", r)
	}
}

func TestLimitsSitOnTheirExactEdge(t *testing.T) {
	at := func(name, desc, instr int) []Result {
		return Check(Server{Target: "uvx srv", Instructions: strings.Repeat("i", instr), Tools: []*sdk.Tool{{Name: strings.Repeat("n", name), Description: strings.Repeat("d", desc)}}})
	}
	if r := resultFor(t, at(128, 4096, 4096), "Claude Code"); r.Status() != Works {
		t.Errorf("Claude Code at its exact limits: %+v", r)
	}
	if r := resultFor(t, at(1, 1, 512), "Codex"); r.Status() == Breaks {
		t.Errorf("Codex at exactly 512: %+v", r)
	}
	if r := resultFor(t, at(1, 1, 513), "Codex"); r.Status() != Breaks {
		t.Errorf("Codex at 513: %+v", r)
	}
}

func TestLengthsCountCharactersNotBytes(t *testing.T) {
	cjk := &sdk.Tool{Name: "x", Description: strings.Repeat("字", 1400)}
	if r := resultFor(t, Check(Server{Target: "uvx srv", Tools: []*sdk.Tool{cjk}}), "Claude Code"); r.Status() != Works {
		t.Errorf("1,400 CJK characters broke the 4,096 cap: %+v", r)
	}
}

func TestStatusIsInTheJSON(t *testing.T) {
	b, err := json.Marshal(Result{Client: "Codex", Unknown: []string{"tools"}})
	if err != nil || !strings.Contains(string(b), `"status":"unknown"`) {
		t.Fatalf("json %s, err %v", b, err)
	}
}
