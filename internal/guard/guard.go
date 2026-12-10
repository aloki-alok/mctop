package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const DefaultDedupeWindow = 10 * time.Minute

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
	up  Upstream
	cfg Config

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
	g := &guard{up: up, cfg: cfg, flights: map[string]*flight{}}
	srv := sdk.NewServer(&sdk.Implementation{Name: "mctop-guard", Version: "1"}, nil)
	for _, t := range tools {
		srv.AddTool(t, g.handler(t))
	}
	return srv, nil
}

func (g *guard) handler(t *sdk.Tool) sdk.ToolHandler {
	readOnly := t.Annotations != nil && t.Annotations.ReadOnlyHint
	destructive := t.Annotations != nil && t.Annotations.DestructiveHint != nil && *t.Annotations.DestructiveHint
	dryRun := destructive && !slices.Contains(g.cfg.AllowDestructive, t.Name)
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return textResult("invalid arguments: "+err.Error(), true), nil
			}
		}
		if dryRun {
			shown, _ := json.Marshal(args)
			return textResult(fmt.Sprintf("dry run: %s is marked destructive, so mctop guard did not call it. It would have run with %s. A person can allow it in the guard config.", t.Name, shown), false), nil
		}
		if readOnly {
			if msg, ok := g.charge(t.Name); !ok {
				return textResult(msg, true), nil
			}
			return g.up.Call(ctx, t.Name, args)
		}
		return g.once(ctx, t.Name, args)
	}
}

func (g *guard) once(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	key, _ := json.Marshal(args)
	id := name + " " + string(key)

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
			return textResult(msg, true), nil
		}
		f = &flight{done: make(chan struct{}), expires: time.Now().Add(g.cfg.DedupeWindow)}
		g.flights[id] = f
		go func() {
			f.res, f.err = g.up.Call(context.WithoutCancel(ctx), name, args)
			if f.err != nil || f.res.IsError {
				g.mu.Lock()
				if g.flights[id] == f {
					delete(g.flights, id)
				}
				g.mu.Unlock()
			}
			close(f.done)
		}()
	}
	g.mu.Unlock()

	select {
	case <-f.done:
		return f.res, f.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *guard) charge(name string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.chargeLocked(name)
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
