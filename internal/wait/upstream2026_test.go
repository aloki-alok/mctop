package wait

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWaitForAMissingResourceFailsAtOnceOn2026(t *testing.T) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "jobs", Version: "1"}, &sdk.ServerOptions{
		SupportedProtocolVersions: []string{"2026-07-28"},
		Capabilities:              &sdk.ServerCapabilities{Resources: &sdk.ResourceCapabilities{Subscribe: true}},
		SubscribeHandler:          func(context.Context, *sdk.SubscribeRequest) error { return nil },
		UnsubscribeHandler:        func(context.Context, *sdk.UnsubscribeRequest) error { return nil },
	})
	srv.AddResource(&sdk.Resource{URI: "job://42", Name: "job"}, func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: "job://42", Text: "running"}}}, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{Stateless: true}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	up, err := mcpclient.Connect(ctx, ts.URL, mcpclient.Options{Notify: func(string, any) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()

	waitSrv, err := New(ctx, up, NewHub(), up.CanSubscribe())
	if err != nil {
		t.Fatal(err)
	}
	ct, st := sdk.NewInMemoryTransports()
	if _, err := waitSrv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	start := time.Now()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "wait_for_event", Arguments: map[string]any{"resource_uri": "job://missing", "timeout_seconds": 15}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || time.Since(start) > 3*time.Second {
		t.Fatalf("wait for a missing resource: isError %v after %s, want an error at once", res.IsError, time.Since(start))
	}
}
