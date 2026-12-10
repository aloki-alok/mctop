package mcpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNotifyReceivesServerNotificationsAndSubscribedUpdates(t *testing.T) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "s", Version: "1"}, &sdk.ServerOptions{
		SubscribeHandler:   func(context.Context, *sdk.SubscribeRequest) error { return nil },
		UnsubscribeHandler: func(context.Context, *sdk.UnsubscribeRequest) error { return nil },
	})
	srv.AddResource(&sdk.Resource{URI: "job://42", Name: "job"}, func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: "job://42", Text: "done"}}}, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	defer ts.Close()

	var mu sync.Mutex
	got := map[string]any{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Connect(ctx, ts.URL, Options{Notify: func(method string, params any) {
		mu.Lock()
		got[method] = params
		mu.Unlock()
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Subscribe(ctx, "job://42"); err != nil {
		t.Fatal(err)
	}
	if err := srv.ResourceUpdated(ctx, &sdk.ResourceUpdatedNotificationParams{URI: "job://42"}); err != nil {
		t.Fatal(err)
	}
	srv.AddTool(&sdk.Tool{Name: "late", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) { return nil, nil })

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		_, updated := got["notifications/resources/updated"]
		_, changed := got["notifications/tools/list_changed"]
		mu.Unlock()
		if updated && changed {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("notifications seen: %v", got)
}
