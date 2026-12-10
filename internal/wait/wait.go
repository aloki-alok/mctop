package wait

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	SourceWebhook = "webhook"
	SourceServer  = "server"

	ResourceUpdated = "notifications/resources/updated"

	maxQueued      = 100
	maxBodyBytes   = 64 << 10
	defaultTimeout = 300
	maxTimeout     = 3600
)

type Event struct {
	Source string    `json:"source"`
	Name   string    `json:"name"`
	Body   any       `json:"body,omitempty"`
	At     time.Time `json:"at"`
}

type Filter struct {
	Source   string
	Name     string
	Resource string
}

func (f Filter) matches(e Event) bool {
	if f.Resource != "" {
		p, ok := e.Body.(*sdk.ResourceUpdatedNotificationParams)
		return ok && e.Name == ResourceUpdated && p.URI == f.Resource
	}
	return (f.Source == "" || f.Source == e.Source) && (f.Name == "" || sameName(f.Name, e.Name))
}

func sameName(asked, got string) bool {
	a, g := words(asked), words(got)
	if n := len(a); n > 1 && slices.Contains([]string{"webhook", "hook", "event"}, a[n-1]) {
		a = a[:n-1]
	}
	return len(a) > 0 && slices.Equal(a, g)
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

type Hub struct {
	mu      sync.Mutex
	queue   []Event
	arrived chan struct{}
}

func NewHub() *Hub {
	return &Hub{arrived: make(chan struct{})}
}

func (h *Hub) Publish(e Event) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queue = append(h.queue, e)
	same := 0
	for i := len(h.queue) - 1; i >= 0; i-- {
		if h.queue[i].Name != e.Name {
			continue
		}
		if same++; same > maxQueued {
			h.queue = append(h.queue[:i], h.queue[i+1:]...)
			break
		}
	}
	close(h.arrived)
	h.arrived = make(chan struct{})
}

func (h *Hub) Next(ctx context.Context, f Filter) (Event, error) {
	for {
		h.mu.Lock()
		for i, e := range h.queue {
			if f.matches(e) {
				h.queue = append(h.queue[:i], h.queue[i+1:]...)
				h.mu.Unlock()
				return e, nil
			}
		}
		arrived := h.arrived
		h.mu.Unlock()
		select {
		case <-arrived:
		case <-ctx.Done():
			return Event{}, ctx.Err()
		}
	}
}

func (h *Hub) Names() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var names []string
	for _, e := range h.queue {
		if !slices.Contains(names, e.Name) {
			names = append(names, e.Name)
		}
	}
	return names
}

func Webhooks(h *Hub) http.Handler {
	return WebhooksWithSecret(h, "")
}

func WebhooksWithSecret(h *Hub, secret string) http.Handler {
	want := []byte("Bearer " + secret)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hook/{name}", func(w http.ResponseWriter, r *http.Request) {
		if secret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "missing or wrong Authorization: Bearer secret", http.StatusUnauthorized)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
		if err != nil {
			http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(data) > maxBodyBytes {
			http.Error(w, fmt.Sprintf("body over %d bytes", maxBodyBytes), http.StatusRequestEntityTooLarge)
			return
		}
		var body any = string(data)
		var parsed any
		if json.Unmarshal(data, &parsed) == nil {
			body = parsed
		}
		h.Publish(Event{Source: SourceWebhook, Name: r.PathValue("name"), Body: body})
		w.WriteHeader(http.StatusAccepted)
	})
	return mux
}

type Upstream interface {
	Tools(ctx context.Context) ([]*sdk.Tool, error)
	Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error)
	Subscribe(ctx context.Context, uri string) error
}

type waitIn struct {
	Source         string `json:"source,omitempty" jsonschema:"webhook or server; leave empty for either"`
	Name           string `json:"name,omitempty" jsonschema:"the exact NAME from /hook/NAME, or a server notification method; leave empty to take the next event of any name"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"how long to wait, at most 3600; defaults to 300"`
}

type waitResourceIn struct {
	waitIn
	ResourceURI string `json:"resource_uri,omitempty" jsonschema:"the URI of one of this server's resources; returns when the server reports it changed"`
}

const waitDescription = "Wait until an event arrives, then return it: a webhook (POST /hook/NAME) or a notification from the server. Use this instead of calling a status tool again and again."

func New(life context.Context, up Upstream, h *Hub, canSubscribe bool) (*sdk.Server, error) {
	tools, err := up.Tools(life)
	if err != nil {
		return nil, fmt.Errorf("list upstream tools: %w", err)
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: "mctop-wait", Version: "1"}, nil)
	for _, t := range tools {
		srv.AddTool(t, passthrough(up, t.Name))
	}
	tool := &sdk.Tool{Name: "wait_for_event", Description: waitDescription, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}
	if !canSubscribe {
		sdk.AddTool(srv, tool, func(ctx context.Context, _ *sdk.CallToolRequest, in waitIn) (*sdk.CallToolResult, Event, error) {
			ev, err := next(ctx, life, h, in, "")
			return nil, ev, err
		})
		return srv, nil
	}
	sdk.AddTool(srv, tool, func(ctx context.Context, _ *sdk.CallToolRequest, in waitResourceIn) (*sdk.CallToolResult, Event, error) {
		if in.ResourceURI != "" {
			if err := up.Subscribe(ctx, in.ResourceURI); err != nil {
				return nil, Event{}, fmt.Errorf("subscribe to %s: %w", in.ResourceURI, err)
			}
		}
		ev, err := next(ctx, life, h, in.waitIn, in.ResourceURI)
		return nil, ev, err
	})
	return srv, nil
}

func next(ctx, life context.Context, h *Hub, in waitIn, resource string) (Event, error) {
	timeout := in.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	timeout = min(timeout, maxTimeout)
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	stopWithServer := context.AfterFunc(life, cancel)
	defer stopWithServer()
	ev, err := h.Next(waitCtx, Filter{Source: in.Source, Name: in.Name, Resource: resource})
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && life.Err() == nil {
		msg := fmt.Sprintf("no event within %ds", timeout)
		if names := h.Names(); len(names) > 0 {
			msg += fmt.Sprintf("; events waiting under other names: %s", strings.Join(names, ", "))
		}
		return Event{}, errors.New(msg + "; call wait_for_event again to keep waiting")
	}
	return ev, err
}

func passthrough(up Upstream, name string) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "invalid arguments: " + err.Error()}}}, nil
			}
		}
		return up.Call(ctx, name, args)
	}
}
