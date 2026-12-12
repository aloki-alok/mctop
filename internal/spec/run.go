package spec

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultReplyTokens = 10_000

var cutMarker = regexp.MustCompile(`(?im)` + strings.Join([]string{
	`(?:\.\.\.|…)\s*[\[(<]\s*(?:\w+\s+)?truncated\b[^\])>\n]{0,40}[\])>]`,
	`[\[(<]\s*(?:(?:\.\.\.|…)\s*)?(?:\w+\s+)?truncated\s+\d+[^\])>\n]{0,30}[\])>]`,
	`(?:^|\s)[\[(<]\s*(?:\w+\s+)?truncated[^\])>\n]{0,40}[\])>]\s*(?:"|$)`,
	`[\[(<]\s*\d+\s+(?:more\s+)?(?:chars|characters|bytes|lines)\s+(?:omitted|truncated|cut|clipped)\s*[\])>]`,
	`<response clipped>`,
	`(?:\.\.\.|…)\s*\d+\s+(?:more\s+)?(?:chars|characters|bytes)\b`,
}, "|"))

const replyFix = "return whole parts and name the next call (a cursor, a range or a page)"

type Result struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

type Reconnect func(context.Context) (*mcpclient.Client, error)

func Run(ctx context.Context, c *mcpclient.Client, s *Spec, reconnect Reconnect) []Result {
	var results []Result
	results = append(results, checkTools(ctx, c, s.Expect.Tools)...)
	results = append(results, checkSchemas(ctx, c, s.Expect.Schemas)...)
	before := frozenList{}
	before.tools, before.err = c.Tools(ctx)
	calls, links := runCalls(ctx, c, s.Calls)
	results = append(results, calls...)
	return append(results, behaviorChecks(ctx, c, s, links, before, reconnect)...)
}

const checkTimeout = time.Minute

func behaviorChecks(ctx context.Context, c *mcpclient.Client, s *Spec, links []*sdk.ResourceLink, before frozenList, reconnect Reconnect) []Result {
	var results []Result
	own := func(check func(context.Context)) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkTimeout)
		defer cancel()
		check(ctx)
	}
	if s.Checks.on(s.Checks.BadArguments) {
		own(func(ctx context.Context) { results = append(results, checkBadArguments(ctx, c)) })
	}
	if s.Checks.on(s.Checks.ResourceLinks) {
		own(func(ctx context.Context) {
			if r := checkResourceLinks(ctx, c, links); r != nil {
				results = append(results, *r)
			}
		})
	}
	if s.Checks.on(s.Checks.StableList) && reconnect != nil {
		own(func(ctx context.Context) { results = append(results, stableAcrossConnections(ctx, before, reconnect)) })
	}
	if s.Checks.on(s.Checks.Origin) {
		own(func(ctx context.Context) {
			if r := checkOrigin(ctx, s.Server.URL, s.Server.Headers, s.Server.SSE); r != nil {
				results = append(results, *r)
			}
		})
	}
	return results
}

type frozenList struct {
	tools []*sdk.Tool
	err   error
}

func (f frozenList) Tools(context.Context) ([]*sdk.Tool, error) { return f.tools, f.err }

func stableAcrossConnections(ctx context.Context, before frozenList, reconnect Reconnect) Result {
	second, err := reconnect(ctx)
	if err != nil {
		return Result{Name: "tool list is the same on a second connection", Detail: "second connection: " + err.Error()}
	}
	defer second.Close()
	return checkStableList(ctx, before, second)
}

func runCalls(ctx context.Context, c Caller, calls []Call) ([]Result, []*sdk.ResourceLink) {
	results := make([]Result, len(calls))
	var links []*sdk.ResourceLink
	for i, call := range calls {
		r, res := assertCall(ctx, c, call)
		output, size := "", 0
		if res != nil {
			output = mcpclient.RenderContent(res.Content)
			size = len(output) + binarySize(res.Content)
			links = append(links, resourceLinks(res)...)
		}
		if r.Pass && expectsSuccess(call) {
			if problem := replyProblem(output, size, call.Assert.MaxTokens); problem != "" {
				r.Pass, r.Detail = false, problem
			}
		}
		results[i] = r
	}
	return results, links
}

func resourceLinks(res *sdk.CallToolResult) []*sdk.ResourceLink {
	var out []*sdk.ResourceLink
	for _, c := range res.Content {
		if l, ok := c.(*sdk.ResourceLink); ok {
			out = append(out, l)
		}
	}
	return out
}

func replyProblem(output string, size, budget int) string {
	if marker := strings.TrimSpace(cutMarker.FindString(output)); marker != "" {
		return fmt.Sprintf("the reply cuts text in place (%q), so an agent that writes it back loses data; fix: %s", marker, replyFix)
	}
	if budget == 0 {
		budget = defaultReplyTokens
	}
	if n := (size + 3) / 4; n > budget {
		return fmt.Sprintf("the reply is about %d tokens, over the %d-token budget; fix: %s", n, budget, replyFix)
	}
	return ""
}

func binarySize(content []sdk.Content) int {
	n := 0
	for _, block := range content {
		switch v := block.(type) {
		case *sdk.ImageContent:
			n += base64.StdEncoding.EncodedLen(len(v.Data))
		case *sdk.AudioContent:
			n += base64.StdEncoding.EncodedLen(len(v.Data))
		case *sdk.EmbeddedResource:
			if v.Resource != nil {
				n += base64.StdEncoding.EncodedLen(len(v.Resource.Blob))
			}
		}
	}
	return n
}

func checkTools(ctx context.Context, c *mcpclient.Client, want []string) []Result {
	if len(want) == 0 {
		return nil
	}
	tools, err := c.Tools(ctx)
	if err != nil {
		return []Result{{Name: "list tools", Pass: false, Detail: err.Error()}}
	}
	present := make(map[string]bool, len(tools))
	for _, t := range tools {
		present[t.Name] = true
	}

	results := make([]Result, len(want))
	for i, name := range want {
		results[i] = Result{Name: "tool " + name, Pass: present[name], Detail: "missing"}
		if present[name] {
			results[i].Detail = "present"
		}
	}
	return results
}

func checkSchemas(ctx context.Context, c *mcpclient.Client, want map[string]any) []Result {
	if len(want) == 0 {
		return nil
	}
	tools, err := c.Tools(ctx)
	if err != nil {
		return []Result{{Name: "list tools", Pass: false, Detail: err.Error()}}
	}
	live := make(map[string]any, len(tools))
	for _, t := range tools {
		live[t.Name] = t.InputSchema
	}

	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)

	results := make([]Result, len(names))
	for i, name := range names {
		r := Result{Name: "schema " + name, Pass: true, Detail: "unchanged"}
		got, ok := live[name]
		diffs, err := SchemaDiff(want[name], got)
		switch {
		case !ok:
			r.Pass, r.Detail = false, "tool missing"
		case err != nil:
			r.Pass, r.Detail = false, err.Error()
		case len(diffs) > 0:
			r.Pass, r.Detail = false, "drifted: "+strings.Join(diffs, "; ")
		}
		results[i] = r
	}
	return results
}

type Caller interface {
	Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error)
}

func CheckCall(ctx context.Context, c Caller, call Call) Result {
	r, _ := assertCall(ctx, c, call)
	return r
}

func expectsSuccess(call Call) bool {
	return call.Assert.NotError == nil || *call.Assert.NotError
}

func assertCall(ctx context.Context, c Caller, call Call) (Result, *sdk.CallToolResult) {
	name := "call " + call.Tool
	res, err := c.Call(ctx, call.Tool, call.Args)
	if err != nil {
		return Result{Name: name, Pass: false, Detail: "call failed: " + err.Error()}, nil
	}

	output := mcpclient.RenderContent(res.Content)
	switch {
	case expectsSuccess(call) && res.IsError:
		return Result{Name: name, Pass: false, Detail: "tool returned an error: " + output}, res
	case !expectsSuccess(call) && !res.IsError:
		return Result{Name: name, Pass: false, Detail: "expected an error but the call succeeded"}, res
	}

	if call.Assert.Contains != "" && !strings.Contains(output, call.Assert.Contains) {
		return Result{Name: name, Pass: false, Detail: fmt.Sprintf("result does not contain %q", call.Assert.Contains)}, res
	}
	return Result{Name: name, Pass: true, Detail: "ok"}, res
}
