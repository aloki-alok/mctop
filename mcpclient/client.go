// Package mcpclient wraps the official MCP Go SDK into the small surface mctop needs:
// connect to a server, list its tools/resources/prompts, and call a tool. It
// hides the SDK so the rest of mctop (subcommands, TUI) depends on one seam.
package mcpclient

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Client is a connected, initialized MCP session.
type Client struct {
	sess     *sdk.ClientSession
	rec      *recorder
	progress *progressRoutes
	stderr   *lastWords
}

type Progress struct {
	Progress float64
	Total    float64
	Message  string
}

type progressRoutes struct {
	mu   sync.Mutex
	next int
	byID map[string]func(Progress)
}

func (r *progressRoutes) add(fn func(Progress)) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	token := fmt.Sprintf("mctop-%d", r.next)
	if r.byID == nil {
		r.byID = map[string]func(Progress){}
	}
	r.byID[token] = fn
	return token
}

func (r *progressRoutes) remove(token string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.byID, token)
}

func (r *progressRoutes) deliver(p *sdk.ProgressNotificationParams) {
	r.mu.Lock()
	fn := r.byID[fmt.Sprint(p.ProgressToken)]
	r.mu.Unlock()
	if fn != nil {
		fn(Progress{Progress: p.Progress, Total: p.Total, Message: p.Message})
	}
}

// Options tunes how Connect dials a target.
type Options struct {
	// Headers are sent on every HTTP request, the place a bearer token or other
	// auth lives. They are ignored for stdio targets, which have no request
	// headers.
	Headers map[string]string

	// SSE selects the legacy HTTP+SSE transport instead of streamable HTTP for an
	// http(s):// target. It is for older servers that only speak SSE; modern
	// servers use streamable HTTP, the default. Ignored for stdio targets.
	SSE bool

	Notify func(method string, params any)
}

var discoverBudget = 10 * time.Second

const (
	legacyProtocol    = "2025-11-25"
	statelessProtocol = "2026-07-28"
)

// Connect dials a target and returns an initialized client. A target is either
// an http(s):// URL served over the streamable HTTP transport or a command to
// spawn over stdio (for example "uvx mcp-server-time"). Every JSON-RPC frame is
// recorded so the trace view can show the protocol after the fact.
func Connect(ctx context.Context, target string, opts Options) (*Client, error) {
	probeCtx, cancel := context.WithTimeout(ctx, discoverBudget)
	defer cancel()
	c, err := connectAt(probeCtx, target, opts, nil)
	if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		c, err = connectAt(ctx, target, opts, &sdk.ClientSessionOptions{ProtocolVersion: legacyProtocol})
	}
	if err != nil {
		return nil, fmt.Errorf("connect to %q: %w", target, err)
	}
	return c, nil
}

func connectAt(ctx context.Context, target string, opts Options, session *sdk.ClientSessionOptions) (*Client, error) {
	transport, err := transportFor(target, opts)
	if err != nil {
		return nil, err
	}
	stderr := &lastWords{ended: make(chan struct{})}
	started := func() {}
	if command, ok := transport.(*sdk.CommandTransport); ok {
		started = stderr.listen(command.Command)
	} else {
		close(stderr.ended)
	}
	rec := &recorder{}
	routes := &progressRoutes{}
	copts := notifyOptions(opts.Notify)
	copts.ProgressNotificationHandler = func(_ context.Context, r *sdk.ProgressNotificationClientRequest) {
		routes.deliver(r.Params)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "mctop", Version: "dev"}, copts)
	if opts.Notify == nil {
		transport = &sdk.LoggingTransport{Transport: transport, Writer: rec}
	}
	sess, err := client.Connect(ctx, transport, session)
	started()
	if err != nil {
		said := stderr.line()
		stderr.stop()
		if said != "" {
			return nil, fmt.Errorf("the server said %q: %w", said, err)
		}
		return nil, err
	}
	return &Client{sess: sess, rec: rec, progress: routes, stderr: stderr}, nil
}

func notifyOptions(notify func(string, any)) *sdk.ClientOptions {
	if notify == nil {
		return &sdk.ClientOptions{}
	}
	return &sdk.ClientOptions{
		ToolListChangedHandler: func(_ context.Context, r *sdk.ToolListChangedRequest) {
			notify("notifications/tools/list_changed", r.Params)
		},
		PromptListChangedHandler: func(_ context.Context, r *sdk.PromptListChangedRequest) {
			notify("notifications/prompts/list_changed", r.Params)
		},
		ResourceListChangedHandler: func(_ context.Context, r *sdk.ResourceListChangedRequest) {
			notify("notifications/resources/list_changed", r.Params)
		},
		ResourceUpdatedHandler: func(_ context.Context, r *sdk.ResourceUpdatedNotificationRequest) {
			notify("notifications/resources/updated", r.Params)
		},
		LoggingMessageHandler: func(_ context.Context, r *sdk.LoggingMessageRequest) {
			notify("notifications/message", r.Params)
		},
	}
}

func (c *Client) CanSubscribe() bool {
	r := c.sess.InitializeResult()
	return r != nil && r.Capabilities != nil && r.Capabilities.Resources != nil && r.Capabilities.Resources.Subscribe
}

func (c *Client) Subscribe(ctx context.Context, uri string) error {
	if c.ProtocolVersion() >= statelessProtocol {
		if _, err := c.ReadResource(ctx, uri); err != nil {
			return err
		}
	}
	return c.sess.Subscribe(ctx, &sdk.SubscribeParams{URI: uri})
}

func transportFor(target string, opts Options) (sdk.Transport, error) {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		var httpClient *http.Client
		if len(opts.Headers) > 0 {
			httpClient = &http.Client{Transport: headerRoundTripper{headers: opts.Headers}}
		}
		if opts.SSE {
			return &sdk.SSEClientTransport{Endpoint: target, HTTPClient: httpClient}, nil
		}
		return &sdk.StreamableClientTransport{Endpoint: target, HTTPClient: httpClient}, nil
	}
	argv := strings.Fields(target)
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	return &sdk.CommandTransport{Command: exec.Command(argv[0], argv[1:]...)}, nil
}

const (
	keptStderr = 4096
	stderrWait = 500 * time.Millisecond
)

var errorLine = regexp.MustCompile(`(?i)^([\w.]*(error|exception)|fatal|panic)\b[^:]*:`)

type lastWords struct {
	mu    sync.Mutex
	kept  []byte
	ended chan struct{}
	pipe  *os.File
}

func (l *lastWords) stop() {
	if l != nil && l.pipe != nil {
		_ = l.pipe.Close()
	}
}

func (l *lastWords) listen(command *exec.Cmd) (started func()) {
	r, w, err := os.Pipe()
	if err != nil {
		close(l.ended)
		return func() {}
	}
	command.Stderr, l.pipe = w, r
	go func() {
		defer close(l.ended)
		_, _ = io.Copy(l, r)
	}()
	return func() { _ = w.Close() }
}

func (l *lastWords) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept = append(l.kept, p...)
	if extra := len(l.kept) - keptStderr; extra > 0 {
		l.kept = l.kept[extra:]
	}
	return len(p), nil
}

func (l *lastWords) line() string {
	select {
	case <-l.ended:
	case <-time.After(stderrWait):
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	last, failure := "", ""
	for _, line := range strings.Split(string(l.kept), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			continue
		}
		last = strings.TrimSpace(line)
		if errorLine.MatchString(line) {
			failure = line
		}
	}
	return cmp.Or(failure, last)
}

// Trace returns the JSON-RPC frames recorded so far, oldest first.
func (c *Client) Trace() []Frame { return c.rec.snapshot() }

type headerRoundTripper struct {
	headers map[string]string
}

func (h headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(req)
}

// Close ends the session and stops the spawned server.
func (c *Client) Close() error {
	defer c.stderr.stop()
	return c.sess.Close()
}

// Server reports the connected server's name and version, if it advertised them.
func (c *Client) Server() (name, version string) {
	if r := c.sess.InitializeResult(); r != nil && r.ServerInfo != nil {
		return r.ServerInfo.Name, r.ServerInfo.Version
	}
	return "", ""
}

func (c *Client) Icons() []sdk.Icon {
	if r := c.sess.InitializeResult(); r != nil && r.ServerInfo != nil {
		return r.ServerInfo.Icons
	}
	return nil
}

func (c *Client) ProtocolVersion() string {
	if r := c.sess.InitializeResult(); r != nil {
		return r.ProtocolVersion
	}
	return ""
}

func (c *Client) HasLogging() bool {
	r := c.sess.InitializeResult()
	return r != nil && r.Capabilities != nil && r.Capabilities.Logging != nil
}

func (c *Client) Instructions() string {
	if r := c.sess.InitializeResult(); r != nil {
		return r.Instructions
	}
	return ""
}

// HasResources reports whether the server advertised the resources capability.
// Calling resources/list on a server that lacks it can error and, over HTTP,
// tear down the session, so callers gate on this.
func (c *Client) HasResources() bool {
	r := c.sess.InitializeResult()
	return r != nil && r.Capabilities != nil && r.Capabilities.Resources != nil
}

// HasPrompts reports whether the server advertised the prompts capability.
func (c *Client) HasPrompts() bool {
	r := c.sess.InitializeResult()
	return r != nil && r.Capabilities != nil && r.Capabilities.Prompts != nil
}

// Tools lists the server's tools.
func (c *Client) Tools(ctx context.Context) ([]*sdk.Tool, error) {
	return collect(c.sess.Tools(ctx, nil))
}

// Resources lists the server's resources.
func (c *Client) Resources(ctx context.Context) ([]*sdk.Resource, error) {
	return collect(c.sess.Resources(ctx, nil))
}

// Prompts lists the server's prompts.
func (c *Client) Prompts(ctx context.Context) ([]*sdk.Prompt, error) {
	return collect(c.sess.Prompts(ctx, nil))
}

func collect[T any](items iter.Seq2[T, error]) ([]T, error) {
	var out []T
	for item, err := range items {
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// Call invokes a tool by name with JSON-able arguments and returns the result.
func (c *Client) Call(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	return c.CallWithProgress(ctx, name, args, nil)
}

func (c *Client) CallWithProgress(ctx context.Context, name string, args map[string]any, onProgress func(Progress)) (*sdk.CallToolResult, error) {
	if args == nil {
		args = map[string]any{}
	}
	params := &sdk.CallToolParams{Name: name, Arguments: args}
	if onProgress == nil {
		return c.sess.CallTool(ctx, params)
	}
	token := c.progress.add(onProgress)
	defer c.progress.remove(token)
	params.SetProgressToken(token)
	return c.sess.CallTool(ctx, params)
}

// ReadResource fetches a resource's contents by URI.
func (c *Client) ReadResource(ctx context.Context, uri string) (*sdk.ReadResourceResult, error) {
	return c.sess.ReadResource(ctx, &sdk.ReadResourceParams{URI: uri})
}

// GetPrompt renders a prompt by name with the given arguments.
func (c *Client) GetPrompt(ctx context.Context, name string, args map[string]string) (*sdk.GetPromptResult, error) {
	return c.sess.GetPrompt(ctx, &sdk.GetPromptParams{Name: name, Arguments: args})
}

// RenderResource flattens a resource's contents to text, showing binary blobs
// as a size note rather than dumping bytes.
func RenderResource(r *sdk.ReadResourceResult) string {
	var b strings.Builder
	for i, c := range r.Contents {
		if i > 0 {
			b.WriteString("\n")
		}
		switch {
		case c.Text != "":
			b.WriteString(c.Text)
		case len(c.Blob) > 0:
			fmt.Fprintf(&b, "<%d bytes of %s>", len(c.Blob), c.MIMEType)
		}
	}
	return b.String()
}

// RenderPrompt flattens a prompt's messages into markdown: each message's role
// becomes a heading above its content, so the result view can render it with the
// message bodies (which are often markdown themselves) formatted.
func RenderPrompt(r *sdk.GetPromptResult) string {
	var b strings.Builder
	for i, m := range r.Messages {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "## %s\n\n%s", m.Role, RenderContent([]sdk.Content{m.Content}))
	}
	return b.String()
}

// RenderResult turns a tool result into the text mctop displays, choosing the
// most structured form available so the insight view can lay it out. Text that
// already is JSON (optionally inside a markdown fence) passes through; otherwise
// the server's structured payload is used when present, falling back to the
// plain text blocks.
func RenderResult(res *sdk.CallToolResult) string {
	text := RenderContent(res.Content)
	if s := unwrapJSON(text); json.Valid([]byte(s)) {
		return s
	}
	if res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil && json.Valid(raw) {
			return string(raw)
		}
	}
	return text
}

func unwrapJSON(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") {
		return t
	}
	if nl := strings.IndexByte(t, '\n'); nl >= 0 {
		t = t[nl+1:]
	}
	t = strings.TrimSpace(t)
	t = strings.TrimSuffix(t, "```")
	return strings.TrimSpace(t)
}

// RenderContent flattens a tool result's content blocks into readable text.
// Text blocks pass through; other block types are shown as their JSON so nothing
// is silently dropped.
func RenderContent(content []sdk.Content) string {
	var b strings.Builder
	for i, block := range content {
		if i > 0 {
			b.WriteString("\n")
		}
		switch v := block.(type) {
		case *sdk.TextContent:
			b.WriteString(v.Text)
		case *sdk.ImageContent:
			fmt.Fprintf(&b, "[image %s, %s]", v.MIMEType, byteSize(len(v.Data)))
		case *sdk.AudioContent:
			fmt.Fprintf(&b, "[audio %s, %s]", v.MIMEType, byteSize(len(v.Data)))
		case *sdk.ResourceLink:
			fmt.Fprintf(&b, "link: %s <%s>", cmp.Or(v.Title, v.Name), v.URI)
			if v.MIMEType != "" {
				b.WriteString(" " + v.MIMEType)
			}
		case *sdk.EmbeddedResource:
			switch r := v.Resource; {
			case r == nil:
				b.WriteString("[resource]")
			case r.Blob == nil:
				b.WriteString(r.Text)
			default:
				fmt.Fprintf(&b, "[resource %s, %d bytes of %s]", r.URI, len(r.Blob), r.MIMEType)
			}
		default:
			if raw, err := json.Marshal(block); err == nil {
				b.Write(raw)
			} else {
				fmt.Fprintf(&b, "%v", block)
			}
		}
	}
	return b.String()
}

func byteSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}
