//go:build js && wasm

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoIn struct {
	Text string `json:"text"`
}

func TestScoreThenCallAServer(t *testing.T) {
	ctx := context.Background()
	if _, err := call(ctx, []string{"echo", "{}"}); err == nil {
		t.Fatal("called a tool before any server was connected")
	}
	if _, err := score(ctx, []string{"uvx some-server"}); err == nil {
		t.Fatal("accepted a command as a web address")
	}

	srv := sdk.NewServer(&sdk.Implementation{Name: "demo", Version: "1.2", Icons: []sdk.Icon{{Source: "https://example.com/logo.png"}}}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "echo", Description: "Echo the text back to the caller."}, func(_ context.Context, _ *sdk.CallToolRequest, in echoIn) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: in.Text}}}, nil, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))

	out, err := score(ctx, []string{ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	got := out.(scored)
	if got.Name != "demo" || got.Version != "1.2" || len(got.Tools) != 1 || len(got.Icons) != 1 || got.Report.Score <= 0 || len(got.Clients) == 0 {
		t.Errorf("unexpected result: %+v", got)
	}

	res, err := call(ctx, []string{"echo", `{"text":"hi"}`})
	if err != nil {
		t.Fatal(err)
	}
	if reply := res.(called); reply.Text != "hi" || reply.IsError {
		t.Errorf("unexpected reply: %+v", reply)
	}
}
