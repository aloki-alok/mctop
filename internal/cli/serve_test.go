package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestServedHandlerSpeaksBothRevisions(t *testing.T) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "served", Version: "1"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "ping", Description: "reply ok"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "ok"}}}, nil, nil
	})
	ts := httptest.NewServer(mcpHandler(srv))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c, err := mcpclient.Connect(ctx, ts.URL, mcpclient.Options{Notify: func(string, any) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.ProtocolVersion() != "2026-07-28" {
		t.Fatalf("a current client negotiated %s, want 2026-07-28", c.ProtocolVersion())
	}
	if res, err := c.Call(ctx, "ping", map[string]any{}); err != nil || res.IsError {
		t.Fatalf("call over 2026-07-28: %v", err)
	}

	old := sdk.NewClient(&sdk.Implementation{Name: "old", Version: "1"}, nil)
	sess, err := old.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: ts.URL}, &sdk.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatalf("a 2025-11-25 client: %v", err)
	}
	defer sess.Close()
	if v := sess.InitializeResult().ProtocolVersion; v != "2025-11-25" {
		t.Fatalf("an older client negotiated %s", v)
	}
	if _, err := sess.CallTool(ctx, &sdk.CallToolParams{Name: "ping"}); err != nil {
		t.Fatalf("call over 2025-11-25: %v", err)
	}

	for origin, want := range map[string]int{"https://evil.example": http.StatusForbidden, "http://localhost:6274": http.StatusOK, "http://127.0.0.1:5173": http.StatusOK} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"b","version":"1"}}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("Origin %s got %d, want %d", origin, resp.StatusCode, want)
		}
	}
}
