package claudecode

import (
	"strings"
	"testing"

	"github.com/aloki-alok/mctop/internal/oauth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func tools(names ...string) []*sdk.Tool {
	var out []*sdk.Tool
	for _, n := range names {
		out = append(out, &sdk.Tool{Name: n})
	}
	return out
}

func TestJudge(t *testing.T) {
	onlyForTheApp := &sdk.Tool{Name: "sync", Meta: sdk.Meta{"ui": map[string]any{"visibility": []any{"app"}}}}
	brokenSignIn := &oauth.Report{NeedsSignIn: true, Checks: []oauth.Check{
		{ID: "registration", Status: oauth.Fail, Message: "a new client cannot register", Fix: "offer DCR"},
		{ID: "claude.ai", Status: oauth.Fail, Message: "claude.ai cannot sign in"},
	}}
	goodSignIn := &oauth.Report{NeedsSignIn: true, Checks: []oauth.Check{{ID: "registration", Status: oauth.Pass}}}

	for _, tc := range []struct {
		name    string
		facts   Facts
		verdict Verdict
		says    []string
	}{
		{"every tool reaches the client",
			Facts{Listed: true, Tools: tools("a", "b"), Seen: Seen{Status: "connected", Tools: []string{"a", "b"}}},
			Works, []string{"2 of 2 tools"}},
		{"a name the client rewrites still counts as seen",
			Facts{Listed: true, Tools: tools("files.read"), Seen: Seen{Status: "connected", Tools: []string{"files_read"}}},
			Works, []string{"1 of 1 tools"}},
		{"a tool kept for the app is not missing",
			Facts{Listed: true, Tools: append(tools("a"), onlyForTheApp), Seen: Seen{Status: "connected", Tools: []string{"a"}}},
			Works, []string{"1 of 1 tools", "1 kept for the app"}},
		{"a tool the client drops is reported",
			Facts{Listed: true, Tools: tools("a", "b"), Seen: Seen{Status: "connected", Tools: []string{"a"}}},
			Partial, []string{"does not show: b"}},
		{"a missing tool gets no guessed cause",
			Facts{Listed: true, Tools: tools("b"), Seen: Seen{Status: "connected"}},
			Broken, []string{"mctop does not know why"}},
		{"a 401 on an unknown method looks like a sign-in",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "server/discover", Status: 401}, {HTTP: "POST", Method: "initialize", Status: 200}}},
			Broken, []string{"asks for a sign-in", "server/discover", "401", "-32601"}},
		{"a fix that was tried and worked says so",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "server/discover", Status: 401}}, Tried: &Seen{Status: "connected", Tools: []string{"a"}}},
			Broken, []string{"with only this change, Claude Code connects and shows 1 of 1 tools"}},
		{"a fix that was tried and failed says so",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "server/discover", Status: 401}}, Tried: &Seen{Status: "needs-auth"}},
			Broken, []string{"this change alone is not enough"}},
		{"a failure the recorder cannot repeat blames no request",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Requests: []Request{{HTTP: "POST", Method: "server/discover", Status: 401}}},
			Broken, []string{"did not happen every time"}},
		{"a client that fails on a broken sign-in gets the sign-in cause",
			Facts{Error: "Unauthorized", Seen: Seen{Status: "failed"}, SignIn: brokenSignIn},
			Broken, []string{"could not connect", "a new client cannot register"}},
		{"a 401 on a known method does not blame an unknown one",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "server/discover", Status: 400}, {HTTP: "POST", Method: "initialize", Status: 401}}, Tried: &Seen{Status: "connected", Tools: []string{"a"}}},
			Broken, []string{"initialize", "401", "user agent"}},
		{"a sign-in no client can start",
			Facts{Error: "Unauthorized", Seen: Seen{Status: "needs-auth"}, SignIn: brokenSignIn},
			Broken, []string{"a new client cannot register", "offer DCR"}},
		{"a sign-in that is set up right",
			Facts{Error: "Unauthorized", Seen: Seen{Status: "needs-auth"}, SignIn: goodSignIn},
			NeedsSignIn, []string{"no sign-in was tried"}},
		{"a server that never starts shows its own error",
			Facts{Error: "API_KEY is not set", Seen: Seen{Status: "failed"}},
			Broken, []string{"API_KEY is not set"}},
		{"a client that is still connecting proves nothing",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "pending"}},
			Unclear, []string{"pending"}},
		{"a client that cannot connect where mctop can",
			Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "failed"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "initialize", Status: 500}}},
			Broken, []string{"could not connect", "initialize", "500"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Judge(tc.facts)
			if r.Verdict != tc.verdict {
				t.Errorf("verdict %q, want %q", r.Verdict, tc.verdict)
			}
			var said strings.Builder
			for _, s := range r.Steps {
				said.WriteString(s.Message + "\n" + s.Fix + "\n")
			}
			for _, want := range tc.says {
				if !strings.Contains(said.String(), want) {
					t.Errorf("report does not say %q:\n%s", want, said.String())
				}
			}
		})
	}
}

func TestAFixThatDidNotWorkIsNotAdvised(t *testing.T) {
	r := Judge(Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "initialize", Status: 401}}, Tried: &Seen{Status: "needs-auth"}})
	for _, s := range r.Steps {
		if strings.Contains(s.Fix, "user agent") {
			t.Errorf("mctop tried this and it failed, yet it says %q", s.Fix)
		}
	}
}

func TestOnlyA401OnAnUnknownMethodGetsTheUnknownMethodFix(t *testing.T) {
	r := Judge(Facts{Listed: true, Tools: tools("a"), Seen: Seen{Status: "needs-auth"}, Repeated: true, Requests: []Request{{HTTP: "POST", Method: "initialize", Status: 401}}})
	for _, s := range r.Steps {
		if strings.Contains(s.Fix, "-32601") {
			t.Errorf("initialize is a method every server knows, yet the fix is %q", s.Fix)
		}
	}
}
