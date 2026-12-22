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

func serve(t *testing.T, name string) string {
	srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1.2", Icons: []sdk.Icon{{Source: "https://example.com/logo.png"}}}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "echo", Description: "Echo the text back to the caller."}, func(_ context.Context, _ *sdk.CallToolRequest, in echoIn) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: name + " " + in.Text}}}, nil, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	return ts.URL
}

func TestEachCallReachesTheServerItNames(t *testing.T) {
	ctx := context.Background()
	first, second := serve(t, "first"), serve(t, "second")
	if _, err := call(ctx, []string{first, "echo", "{}"}); err == nil {
		t.Fatal("called a tool before the server was connected")
	}
	if _, err := score(ctx, []string{"uvx some-server"}); err == nil {
		t.Fatal("accepted a command as a web address")
	}

	out, err := score(ctx, []string{first})
	if err != nil {
		t.Fatal(err)
	}
	got := out.(scored)
	if got.Name != "first" || got.Version != "1.2" || len(got.Tools) != 1 || len(got.Icons) != 1 || got.Report.Score <= 0 || len(got.Clients) == 0 {
		t.Errorf("unexpected result: %+v", got)
	}
	if _, err := score(ctx, []string{second}); err != nil {
		t.Fatal(err)
	}

	for target, want := range map[string]string{first: "first hi", second: "second hi"} {
		res, err := call(ctx, []string{target, "echo", `{"text":"hi"}`})
		if err != nil {
			t.Fatal(err)
		}
		if reply := res.(called); reply.Text != want || reply.IsError {
			t.Errorf("got %+v, want %q", reply, want)
		}
	}
}
