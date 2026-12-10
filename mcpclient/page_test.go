package mcpclient

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListsEveryPage(t *testing.T) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "paged", Version: "1"}, &sdk.ServerOptions{PageSize: 2})
	for i := range 5 {
		name := fmt.Sprintf("t%d", i)
		sdk.AddTool(srv, &sdk.Tool{Name: name}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{}, nil, nil
		})
		srv.AddResource(&sdk.Resource{Name: name, URI: "file:///" + name}, func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			return &sdk.ReadResourceResult{}, nil
		})
		srv.AddPrompt(&sdk.Prompt{Name: name}, func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
			return &sdk.GetPromptResult{}, nil
		})
	}
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Connect(ctx, ts.URL, Options{})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	tools, err := c.Tools(ctx)
	if err != nil || len(tools) != 5 {
		t.Fatalf("tools: got %d, err %v, want 5", len(tools), err)
	}
	resources, err := c.Resources(ctx)
	if err != nil || len(resources) != 5 {
		t.Fatalf("resources: got %d, err %v, want 5", len(resources), err)
	}
	prompts, err := c.Prompts(ctx)
	if err != nil || len(prompts) != 5 {
		t.Fatalf("prompts: got %d, err %v, want 5", len(prompts), err)
	}
}
