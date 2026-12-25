package claudecode

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/aloki-alok/mctop/internal/oauth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Verdict string

const (
	Works       Verdict = "works"
	NeedsSignIn Verdict = "needs-sign-in"
	Broken      Verdict = "broken"
	Partial     Verdict = "some-tools-missing"
	Unclear     Verdict = "unclear"
)

type Step struct {
	Name    string       `json:"name"`
	Status  oauth.Status `json:"status"`
	Message string       `json:"message"`
	Fix     string       `json:"fix,omitempty"`
}

type Report struct {
	Verdict  Verdict   `json:"verdict"`
	Version  string    `json:"claude_code_version,omitempty"`
	Steps    []Step    `json:"steps"`
	Requests []Request `json:"requests,omitempty"`
}

type Facts struct {
	Listed   bool
	Error    string
	Tools    []*sdk.Tool
	Seen     Seen
	Requests []Request
	Repeated bool
	Tried    *Seen
	SignIn   *oauth.Report
	Locked   bool
}

func Judge(f Facts) Report {
	r := Report{Version: f.Seen.Version, Requests: f.Requests}
	add := func(name string, status oauth.Status, message, fix string) {
		r.Steps = append(r.Steps, Step{Name: name, Status: status, Message: message, Fix: fix})
	}
	signInAsked := f.SignIn != nil && f.SignIn.NeedsSignIn
	switch {
	case f.Listed:
		add("start", oauth.Pass, fmt.Sprintf("the server answers and lists %d tools", len(f.Tools)), "")
	case signInAsked:
		add("start", oauth.Pass, "the server answers and asks for a sign-in", "")
	default:
		add("start", oauth.Fail, "mctop could not list the tools: "+f.Error, "")
		if f.Seen.Status != "connected" {
			r.Verdict = Broken
			return r
		}
	}

	switch f.Seen.Status {
	case "connected":
		add("connect", oauth.Pass, "Claude Code connects", "")
		r.Verdict = Unclear
		if f.Listed {
			r.Verdict = judgeTools(f, add)
		} else {
			add("tools", oauth.Warn, "no tool was checked, because mctop has no list to compare with", "")
		}
	case "needs-auth":
		if f.Listed && f.Locked {
			add("connect", oauth.Pass, "Claude Code asks the user to sign in, which is right: the server refuses a tool call without one", "")
			r.Verdict = judgeSignIn(f.SignIn, add)
			return r
		}
		if f.Listed && signInAsked {
			add("connect", oauth.Warn, "Claude Code asks the user to sign in, and mctop cannot tell if your tools need it: the server publishes a sign-in, but mctop saw no tool call refused without one",
				"if the tools are open, answer a method the server does not know with JSON-RPC error -32601, not 401; if they need a sign-in, this is right")
			r.Verdict = Unclear
			return r
		}
		if f.Listed {
			message, fix := explain(f)
			add("connect", oauth.Fail, "Claude Code asks for a sign-in, yet mctop lists the tools without one"+message, fix)
			judgeFix(f, add)
			r.Verdict = Broken
			return r
		}
		add("connect", oauth.Pass, "Claude Code asks the user to sign in", "")
		r.Verdict = judgeSignIn(f.SignIn, add)
	case "failed":
		message, fix := explain(f)
		add("connect", oauth.Fail, "Claude Code could not connect"+message, fix)
		judgeFix(f, add)
		if signInAsked {
			judgeSignIn(f.SignIn, add)
		}
		r.Verdict = Broken
	default:
		add("connect", oauth.Warn, fmt.Sprintf("Claude Code reported %q, so this run proves nothing", f.Seen.Status), "run it again, and check how long the server takes to start")
		r.Verdict = Unclear
	}
	return r
}

func judgeTools(f Facts, add func(string, oauth.Status, string, string)) Verdict {
	message, missing := compareTools(f.Tools, f.Seen.Tools)
	if len(missing) > 0 {
		add("tools", oauth.Fail, "Claude Code shows "+message+"; it does not show: "+strings.Join(missing, ", "), "mctop does not know why: check if the server sends Claude Code a different list, and ask Claude which tools it left out")
		if len(f.Seen.Tools) > 0 {
			return Partial
		}
		return Broken
	}
	add("tools", oauth.Pass, "Claude Code shows "+message, "")
	return Works
}

func compareTools(listed []*sdk.Tool, shown []string) (message string, missing []string) {
	wanted, kept := 0, 0
	for _, t := range listed {
		if onlyForTheApp(t) {
			kept++
			continue
		}
		wanted++
		if !slices.Contains(shown, shownName(t.Name)) {
			missing = append(missing, t.Name)
		}
	}
	message = fmt.Sprintf("%d of %d tools", wanted-len(missing), wanted)
	if kept > 0 {
		message += fmt.Sprintf(", with %d kept for the app", kept)
	}
	return message, missing
}

func judgeFix(f Facts, add func(string, oauth.Status, string, string)) {
	switch {
	case f.Tried == nil:
	case f.Tried.Status == "connected":
		shown, _ := compareTools(f.Tools, f.Tried.Tools)
		add("fix", oauth.Pass, "tried it: with only this change, Claude Code connects and shows "+shown, "")
	default:
		add("fix", oauth.Warn, "tried it: this change alone is not enough", "")
	}
}

func explain(f Facts) (message, fix string) {
	if !f.Listed || len(f.Requests) == 0 {
		return "", ""
	}
	if !f.Repeated {
		return "; it did not happen every time through mctop's recorder, so no single request is to blame", "run it again, and look in the server's log for claude-code"
	}
	return blame(f.Requests, f.Tried)
}

func judgeSignIn(report *oauth.Report, add func(string, oauth.Status, string, string)) Verdict {
	if report == nil {
		add("sign-in", oauth.Warn, "mctop could not read the sign-in setup", "")
		return Unclear
	}
	if !report.NeedsSignIn {
		add("sign-in", oauth.Warn, "the server needs a key, and publishes no sign-in for Claude Code to open", "run this again with the key: -H \"Authorization: Bearer <key>\"")
		return Unclear
	}
	verdict := NeedsSignIn
	for _, c := range report.Checks {
		if c.Status == oauth.Fail && c.ID != "claude.ai" {
			add("sign-in", oauth.Fail, c.Message, c.Fix)
			verdict = Broken
		}
	}
	if verdict == NeedsSignIn {
		add("sign-in", oauth.Pass, "the setup has what Claude Code needs to start a sign-in (no sign-in was tried)", "")
	}
	return verdict
}

var everyServerKnows = []string{"initialize", "notifications/initialized", "tools/list", "ping"}

func unknownToOldServers(method string) bool {
	return method != "" && !slices.Contains(everyServerKnows, method)
}

func FixToTry(requests []Request) Change {
	i := slices.IndexFunc(requests, func(q Request) bool { return q.Status == 401 })
	switch {
	case i < 0:
		return NoChange
	case unknownToOldServers(requests[i].Method):
		return AnswerUnknownMethods
	default:
		return MctopUserAgent
	}
}

func blame(requests []Request, tried *Seen) (message, fix string) {
	i := slices.IndexFunc(requests, func(q Request) bool { return q.Status == 401 })
	if i < 0 {
		i = slices.IndexFunc(requests, func(q Request) bool {
			return q.Status >= 400 && slices.Contains(everyServerKnows, q.Method)
		})
	}
	if i < 0 {
		return "", ""
	}
	q := requests[i]
	name := q.Method
	if name == "" {
		name = q.HTTP
	}
	message = fmt.Sprintf(": the server answered %s with %d", name, q.Status)
	switch {
	case q.Status == 401 && unknownToOldServers(q.Method):
		fix = "answer a method the server does not know with JSON-RPC error -32601, and keep 401 for requests that need a sign-in"
	case q.Status == 401 && tried != nil && tried.Status == "connected":
		fix = "treat every user agent the same; if the server needs a key, pass it with -H \"Name: value\""
	default:
		fix = "look for this request in the server's log"
	}
	return message, fix
}

func onlyForTheApp(t *sdk.Tool) bool {
	ui, _ := t.Meta["ui"].(map[string]any)
	visibility, ok := ui["visibility"].([]any)
	return ok && !slices.Contains(visibility, any("model"))
}

var notInAShownName = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func shownName(name string) string { return notInAShownName.ReplaceAllString(name, "_") }
