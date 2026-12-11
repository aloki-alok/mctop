package mcpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func serverOn(t *testing.T, versions ...string) string {
	t.Helper()
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		srv := sdk.NewServer(&sdk.Implementation{Name: "versioned", Version: "1"}, &sdk.ServerOptions{SupportedProtocolVersions: versions, Instructions: "call ping first"})
		sdk.AddTool(srv, &sdk.Tool{Name: "ping", Description: "reply ok"},
			func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "ok"}}}, nil, nil
			})
		return srv
	}, &sdk.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestConnectNegotiatesEachProtocolRevision(t *testing.T) {
	for _, version := range []string{"2026-07-28", "2025-11-25"} {
		for _, traced := range []bool{false, true} {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			opts := Options{}
			if !traced {
				opts.Notify = func(string, any) {}
			}
			c, err := Connect(ctx, serverOn(t, version), opts)
			if err != nil {
				cancel()
				t.Fatalf("MCP %s, traced %v: connect: %v", version, traced, err)
			}
			if got := c.ProtocolVersion(); got != version {
				t.Errorf("MCP %s, traced %v: negotiated %q", version, traced, got)
			}
			if name, _ := c.Server(); name != "versioned" {
				t.Errorf("MCP %s, traced %v: server name %q", version, traced, name)
			}
			if got := c.Instructions(); got != "call ping first" {
				t.Errorf("MCP %s, traced %v: instructions %q", version, traced, got)
			}
			if res, err := c.Call(ctx, "ping", map[string]any{}); err != nil || res.IsError {
				t.Errorf("MCP %s, traced %v: call ping: %v", version, traced, err)
			}
			c.Close()
			cancel()
		}
	}
}

func TestHasLoggingReadsTheServerCapability(t *testing.T) {
	for _, logging := range []bool{false, true} {
		caps := &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}}
		if logging {
			caps.Logging = &sdk.LoggingCapabilities{}
		}
		handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
			return sdk.NewServer(&sdk.Implementation{Name: "logs", Version: "1"}, &sdk.ServerOptions{Capabilities: caps})
		}, &sdk.StreamableHTTPOptions{Stateless: true})
		ts := httptest.NewServer(handler)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		c, err := Connect(ctx, ts.URL, Options{Notify: func(string, any) {}})
		if err != nil {
			cancel()
			ts.Close()
			t.Fatalf("connect: %v", err)
		}
		if got := c.HasLogging(); got != logging {
			t.Errorf("HasLogging() = %v, server advertised logging %v", got, logging)
		}
		c.Close()
		cancel()
		ts.Close()
	}
}
