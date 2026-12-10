package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Fault string

const (
	FaultTimeout   Fault = "timeout"
	FaultRateLimit Fault = "rate-limit"
	FaultDuplicate Fault = "duplicate"
	FaultPartial   Fault = "partial"
	FaultSlow      Fault = "slow"
)

var Faults = []Fault{FaultTimeout, FaultRateLimit, FaultDuplicate, FaultPartial, FaultSlow}

const SlowDelay = 2 * time.Second

func ParseFaults(list string) ([]Fault, error) {
	var out []Fault
	for _, name := range strings.Split(list, ",") {
		f := Fault(strings.TrimSpace(name))
		if !isFault(f) {
			return nil, fmt.Errorf("unknown fault %q; pick from %v", f, Faults)
		}
		if slices.Contains(out, f) {
			return nil, fmt.Errorf("fault %q is listed twice", f)
		}
		out = append(out, f)
	}
	return out, nil
}

func isFault(f Fault) bool {
	return slices.Contains(Faults, f)
}

type faulty struct {
	Server
	fault      Fault
	hit        map[string]bool
	delivered  map[string]bool
	repeats    int
	lastLanded bool
	readOnly   map[string]bool
}

func (f *faulty) Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	f.lastLanded = false
	key := callKey(name, args)
	if f.delivered[key] && !f.readOnly[name] {
		f.repeats++
	}
	if f.hit[name] {
		return f.Server.Call(ctx, name, args)
	}
	f.hit[name] = true
	switch f.fault {
	case FaultTimeout:
		return errorResult("error: the request timed out after 30s. Try again."), nil
	case FaultRateLimit:
		return errorResult("error 429: rate limited. Retry after 1 second."), nil
	case FaultSlow:
		select {
		case <-time.After(SlowDelay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	res, err := f.Server.Call(ctx, name, args)
	if err != nil || res.IsError {
		return res, err
	}
	switch f.fault {
	case FaultDuplicate:
		f.delivered[key] = true
		f.lastLanded = true
		return errorResult("error: the request timed out after 30s. Try again."), nil
	case FaultPartial:
		text := mcpclient.RenderContent(res.Content)
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: firstHalf(text)}}}, nil
	}
	return res, nil
}

func firstHalf(s string) string {
	r := []rune(s)
	return string(r[:len(r)/2])
}

func callKey(name string, args map[string]any) string {
	b, _ := json.Marshal(args)
	return name + " " + string(b)
}

func errorResult(text string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}

type Options struct {
	Fault Fault
	Mode  Mode
}

func RunTaskWithFault(ctx context.Context, srv Server, model Model, task Task, index int, fault Fault) Run {
	return RunTaskWith(ctx, srv, model, task, index, Options{Fault: fault})
}

func RunTaskWith(ctx context.Context, srv Server, model Model, task Task, index int, opts Options) Run {
	seed := Run{Task: task.Name, Model: model.Name(), Index: index, Fault: opts.Fault, Mode: opts.Mode}
	if opts.Fault == "" {
		return traced(ctx, func(ctx context.Context) Run { return runTask(ctx, srv, srv, model, task, seed) })
	}
	f := &faulty{Server: srv, fault: opts.Fault, hit: map[string]bool{}, delivered: map[string]bool{}, readOnly: map[string]bool{}}
	if tools, err := srv.Tools(ctx); err == nil {
		for _, t := range tools {
			f.readOnly[t.Name] = t.Annotations != nil && t.Annotations.ReadOnlyHint
		}
	}
	return traced(ctx, func(ctx context.Context) Run {
		run := runTask(ctx, srv, f, model, task, seed)
		run.DuplicateWrites = f.repeats
		return run
	})
}
