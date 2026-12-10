package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aloki-alok/mctop/internal/trace"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	DefaultDedupeWindow = 10 * time.Minute
	maxWriteTime        = 10 * time.Minute
)

type Upstream interface {
	Tools(ctx context.Context) ([]*sdk.Tool, error)
	Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error)
}

type Config struct {
	BudgetUSD        float64            `yaml:"budget_usd"`
	Prices           map[string]float64 `yaml:"prices"`
	AllowDestructive []string           `yaml:"allow_destructive"`
	DedupeWindow     time.Duration      `yaml:"dedupe_window"`
}

type guard struct {
	up     Upstream
	cfg    Config
	tracer *trace.Tracer

	mu      sync.Mutex
	spent   float64
	flights map[string]*flight
}

type flight struct {
	done    chan struct{}
	res     *sdk.CallToolResult
	err     error
	expires time.Time
}

func New(ctx context.Context, up Upstream, cfg Config) (*sdk.Server, error) {
	tools, err := up.Tools(ctx)
	if err != nil {
		return nil, fmt.Errorf("list upstream tools: %w", err)
	}
	if cfg.DedupeWindow == 0 {
		cfg.DedupeWindow = DefaultDedupeWindow
	}
	if unknown := unknownNames(tools, cfg); len(unknown) > 0 {
		return nil, fmt.Errorf("the guard config names tools the server does not have: %s", strings.Join(unknown, ", "))
	}
	g := &guard{up: up, cfg: cfg, flights: map[string]*flight{}, tracer: trace.From(ctx)}
	srv := sdk.NewServer(&sdk.Implementation{Name: "mctop-guard", Version: "1"}, nil)
	for _, t := range tools {
		srv.AddTool(t, g.handler(t))
	}
	return srv, nil
}

func (g *guard) handler(t *sdk.Tool) sdk.ToolHandler {
	readOnly := t.Annotations != nil && t.Annotations.ReadOnlyHint
	dryRun := IsDestructive(t) && !slices.Contains(g.cfg.AllowDestructive, t.Name)
	call := g.call(t.Name, readOnly, dryRun)
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		ctx, span := trace.Start(trace.With(ctx, g.tracer), "tools/call "+t.Name)
		span.Set("mcp.method.name", "tools/call")
		span.Set("gen_ai.tool.name", t.Name)
		res, outcome, err := call(ctx, req)
		span.Set("mctop.guard.outcome", outcome)
		status := err
		if err == nil && res != nil && res.IsError {
			status = errors.New(outcome)
		}
		span.End(status)
		return res, err
	}
}

func (g *guard) call(name string, readOnly, dryRun bool) func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, string, error) {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, string, error) {
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return textResult("invalid arguments: "+err.Error(), true), "invalid arguments", nil
			}
		}
		if dryRun {
			shown, _ := json.Marshal(args)
			return textResult(fmt.Sprintf("dry run: %s can change or delete data, so mctop guard did not call it. It would have run with %s. A person can allow it in the guard config.", name, shown), false), "dry run", nil
		}
		if readOnly {
			if msg, ok := g.charge(name); !ok {
				return textResult(msg, true), "over budget", nil
			}
			res, err := g.up.Call(ctx, name, args)
			if err != nil || res.IsError {
				g.refund(name)
			}
			return res, "called", err
		}
		return g.once(ctx, req.Session.ID(), name, args)
	}
}

func IsDestructive(t *sdk.Tool) bool {
	a := t.Annotations
	if a == nil {
		return true
	}
	if a.ReadOnlyHint {
		return false
	}
	return a.DestructiveHint == nil || *a.DestructiveHint
}

func unknownNames(tools []*sdk.Tool, cfg Config) []string {
	have := map[string]bool{}
	for _, t := range tools {
		have[t.Name] = true
	}
	var unknown []string
	for _, name := range append(slices.Sorted(maps.Keys(cfg.Prices)), cfg.AllowDestructive...) {
		if !have[name] {
			unknown = append(unknown, name)
		}
	}
	return unknown
}

func (g *guard) once(ctx context.Context, session, name string, args map[string]any) (*sdk.CallToolResult, string, error) {
	key, _ := json.Marshal(args)
	id := session + " " + name + " " + string(key)

	g.mu.Lock()
	now := time.Now()
	for k, old := range g.flights {
		if now.After(old.expires) {
			delete(g.flights, k)
		}
	}
	f, ok := g.flights[id]
	if !ok {
		if msg, paid := g.chargeLocked(name); !paid {
			g.mu.Unlock()
			return textResult(msg, true), "over budget", nil
		}
		f = &flight{done: make(chan struct{}), expires: now.Add(g.cfg.DedupeWindow)}
		g.flights[id] = f
		go func() {
			callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), maxWriteTime)
			defer cancel()
			f.res, f.err = g.up.Call(callCtx, name, args)
			g.mu.Lock()
			if f.err != nil || f.res.IsError {
				g.refundLocked(name)
				if g.flights[id] == f {
					delete(g.flights, id)
				}
			} else {
				f.expires = time.Now().Add(g.cfg.DedupeWindow)
			}
			g.mu.Unlock()
			close(f.done)
		}()
	}
	outcome := "called"
	if ok {
		outcome = "repeat"
	}
	g.mu.Unlock()

	select {
	case <-f.done:
		return f.res, outcome, f.err
	case <-ctx.Done():
		return nil, outcome, ctx.Err()
	}
}

func (g *guard) charge(name string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.chargeLocked(name)
}

func (g *guard) refund(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refundLocked(name)
}

func (g *guard) refundLocked(name string) {
	g.spent -= g.cfg.Prices[name]
}

func (g *guard) chargeLocked(name string) (string, bool) {
	price := g.cfg.Prices[name]
	if price == 0 {
		return "", true
	}
	if g.spent+price > g.cfg.BudgetUSD+1e-9 {
		return fmt.Sprintf("budget reached: $%.2f of $%.2f spent, and %s costs $%.2f. A person can raise budget_usd in the guard config.", g.spent, g.cfg.BudgetUSD, name, price), false
	}
	g.spent += price
	return "", true
}

func textResult(text string, isErr bool) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: isErr, Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}
