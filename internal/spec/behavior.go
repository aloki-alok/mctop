package spec

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/aloki-alok/mctop/internal/clients"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Checks struct {
	BadArguments  *bool `yaml:"bad_arguments,omitempty"`
	ResourceLinks *bool `yaml:"resource_links,omitempty"`
	StableList    *bool `yaml:"stable_list,omitempty"`
	Origin        *bool `yaml:"origin,omitempty"`
}

func (Checks) on(flag *bool) bool { return flag == nil || *flag }

type lister interface {
	Tools(ctx context.Context) ([]*sdk.Tool, error)
}

type session interface {
	Caller
	lister
	ReadResource(ctx context.Context, uri string) (*sdk.ReadResourceResult, error)
}

const foreignOrigin = "https://mctop-origin-check.invalid"

func checkBadArguments(ctx context.Context, s session) Result {
	const name = "bad arguments come back as tool errors"
	tools, err := s.Tools(ctx)
	if err != nil {
		return Result{Name: name, Detail: "list tools: " + err.Error()}
	}
	var protocol, accepted []string
	tried, skipped := 0, 0
	for _, t := range tools {
		if !needsArgument(t.InputSchema) {
			continue
		}
		if t.Annotations == nil || !t.Annotations.ReadOnlyHint {
			skipped++
			continue
		}
		tried++
		res, err := s.Call(ctx, t.Name, map[string]any{})
		switch {
		case ctx.Err() != nil:
			return Result{Name: name, Detail: fmt.Sprintf("ran out of time after %d tools; raise the timeout or turn the check off", tried-1)}
		case err != nil:
			protocol = append(protocol, t.Name)
		case !res.IsError:
			accepted = append(accepted, t.Name)
		}
	}
	var problems []string
	if len(protocol) > 0 {
		problems = append(problems, "answered with a protocol error: "+strings.Join(protocol, ", "))
	}
	if len(accepted) > 0 {
		problems = append(problems, "succeeded with a required argument missing: "+strings.Join(accepted, ", "))
	}
	if len(problems) > 0 {
		return Result{Name: name, Detail: strings.Join(problems, "; ") +
			"; fix: return a tool result with isError and say which argument is wrong, so the agent can retry (SEP-1303)"}
	}
	return Result{Name: name, Pass: true, Detail: fmt.Sprintf("%d tools tried, %d skipped because they are not marked read-only", tried, skipped)}
}

func needsArgument(schema any) bool {
	m, _ := schema.(map[string]any)
	required, _ := m["required"].([]any)
	props, _ := m["properties"].(map[string]any)
	for _, r := range required {
		name, _ := r.(string)
		prop, _ := props[name].(map[string]any)
		if _, hasDefault := prop["default"]; !hasDefault {
			return true
		}
	}
	return false
}

func checkResourceLinks(ctx context.Context, s session, links []*sdk.ResourceLink) *Result {
	if len(links) == 0 {
		return nil
	}
	const name = "resource links open"
	var broken []string
	for _, l := range links {
		if _, err := s.ReadResource(ctx, l.URI); err != nil {
			broken = append(broken, l.URI)
		}
	}
	if len(broken) > 0 {
		return &Result{Name: name, Detail: "resources/read cannot open " + strings.Join(broken, ", ") +
			"; fix: return links only to resources the server serves"}
	}
	return &Result{Name: name, Pass: true, Detail: fmt.Sprintf("%d links opened", len(links))}
}

func checkStableList(ctx context.Context, first, second lister) Result {
	const name = "tool list is the same on a second connection"
	a, errA := names(ctx, first)
	b, errB := names(ctx, second)
	if err := cmpErr(errA, errB); err != nil {
		return Result{Name: name, Detail: "list tools: " + err.Error()}
	}
	const fix = "; fix: list the same tools in a fixed order for every connection, so clients can cache the list (SEP-2549)"
	if !slices.Equal(sorted(a), sorted(b)) {
		return Result{Name: name, Detail: fmt.Sprintf("first connection listed %s, second listed %s", strings.Join(a, ", "), strings.Join(b, ", ")) + fix}
	}
	if !slices.Equal(a, b) {
		return Result{Name: name, Detail: "the same tools came back in a different order" + fix}
	}
	return Result{Name: name, Pass: true, Detail: fmt.Sprintf("%d tools, same order", len(a))}
}

func names(ctx context.Context, s lister) ([]string, error) {
	tools, err := s.Tools(ctx)
	out := make([]string, len(tools))
	for i, t := range tools {
		out[i] = t.Name
	}
	return out, err
}

func sorted(xs []string) []string {
	out := slices.Clone(xs)
	slices.Sort(out)
	return out
}

func cmpErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func checkOrigin(ctx context.Context, target string, headers map[string]string, sse bool) *Result {
	u, err := url.Parse(target)
	if sse || err != nil || (u.Scheme != "http" && u.Scheme != "https") || !clients.PrivateHost(u.Hostname()) {
		return nil
	}
	const name = "a foreign Origin gets 403"
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"mctop","version":"0"}}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return &Result{Name: name, Detail: err.Error()}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Origin", foreignOrigin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return &Result{Name: name, Detail: err.Error()}
	}
	resp.Body.Close()
	endSession(ctx, target, headers, resp.Header.Get("Mcp-Session-Id"))
	switch resp.StatusCode {
	case http.StatusForbidden:
		return &Result{Name: name, Pass: true, Detail: "403"}
	case http.StatusUnauthorized, http.StatusNotFound, http.StatusMethodNotAllowed:
		return nil
	}
	return &Result{Name: name, Detail: fmt.Sprintf("a request with Origin %s got %d instead of 403, so the server did not check where it came from and a web page could reach it (DNS rebinding); fix: reject unknown origins with 403 (in Go: wrap the handler with http.NewCrossOriginProtection().Handler)", foreignOrigin, resp.StatusCode)}
}

func endSession(ctx context.Context, target string, headers map[string]string, id string) {
	if id == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if err != nil {
		return
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Mcp-Session-Id", id)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
}
