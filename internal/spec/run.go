package spec

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultReplyTokens = 10_000

var cutMarker = regexp.MustCompile(`(?i)[\[(<]\s*(?:\w+\s+)?truncated\b[^\])>\n]{0,40}[\])>]|(?:\.\.\.|…)\s*\d+\s+(?:more\s+)?(?:chars|characters|bytes)\b`)

const replyFix = "return whole parts and name the next call (a cursor, a range or a page)"

type Result struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

func Run(ctx context.Context, c *mcpclient.Client, s *Spec) []Result {
	var results []Result
	results = append(results, checkTools(ctx, c, s.Expect.Tools)...)
	results = append(results, checkSchemas(ctx, c, s.Expect.Schemas)...)
	for _, call := range s.Calls {
		results = append(results, CheckCall(ctx, c, call))
	}
	return results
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
	name := "call " + call.Tool
	res, err := c.Call(ctx, call.Tool, call.Args)
	if err != nil {
		return Result{Name: name, Pass: false, Detail: "call failed: " + err.Error()}
	}

	output := mcpclient.RenderContent(res.Content)
	wantNoError := call.Assert.NotError == nil || *call.Assert.NotError
	switch {
	case wantNoError && res.IsError:
		return Result{Name: name, Pass: false, Detail: "tool returned an error: " + output}
	case !wantNoError && !res.IsError:
		return Result{Name: name, Pass: false, Detail: "expected an error but the call succeeded"}
	}

	if call.Assert.Contains != "" && !strings.Contains(output, call.Assert.Contains) {
		return Result{Name: name, Pass: false, Detail: fmt.Sprintf("result does not contain %q", call.Assert.Contains)}
	}
	if marker := cutMarker.FindString(output); marker != "" {
		return Result{Name: name, Pass: false, Detail: fmt.Sprintf("the reply cuts text in place (%q), so an agent that writes it back loses data; fix: %s", marker, replyFix)}
	}
	budget := call.Assert.MaxTokens
	if budget == 0 {
		budget = defaultReplyTokens
	}
	if n := (len(output) + 3) / 4; n > budget {
		return Result{Name: name, Pass: false, Detail: fmt.Sprintf("the reply is about %d tokens, over the %d-token budget; fix: %s", n, budget, replyFix)}
	}
	return Result{Name: name, Pass: true, Detail: "ok"}
}
