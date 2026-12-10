package eval

import (
	"context"
	"encoding/json"
	"fmt"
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
		out = append(out, f)
	}
	return out, nil
}

func isFault(f Fault) bool {
	for _, known := range Faults {
		if f == known {
			return true
		}
	}
	return false
}

type faulty struct {
	Server
	fault      Fault
	hit        map[string]bool
	delivered  map[string]bool
	repeats    int
	lastLanded bool
}

func (f *faulty) Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	f.lastLanded = false
	key := callKey(name, args)
	if f.delivered[key] {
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
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text[:len(text)/2]}}}, nil
	}
	return res, nil
}

func callKey(name string, args map[string]any) string {
	b, _ := json.Marshal(args)
	return name + " " + string(b)
}

func errorResult(text string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}

func RunTaskWithFault(ctx context.Context, srv Server, model Model, task Task, index int, fault Fault) Run {
	f := &faulty{Server: srv, fault: fault, hit: map[string]bool{}, delivered: map[string]bool{}}
	start := time.Now()
	run := runTask(ctx, srv, f, model, task, Run{Task: task.Name, Model: model.Name(), Index: index, Fault: fault})
	run.Duration = time.Since(start)
	run.DuplicateWrites = f.repeats
	return run
}
