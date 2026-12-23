//go:build js && wasm

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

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

type watched struct {
	url    string
	closed chan struct{}
	slow   atomic.Bool
	broken atomic.Bool
}

func watch(t *testing.T) *watched {
	w := &watched{closed: make(chan struct{}, 8)}
	srv := sdk.NewServer(&sdk.Implementation{Name: "watched", Version: "1"}, nil)
	srv.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method == "tools/list" && w.broken.Load() {
				return nil, errors.New("no tools today")
			}
			if method == "tools/list" && w.slow.Load() {
				time.Sleep(600 * time.Millisecond)
			}
			return next(ctx, method, req)
		}
	})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mcp-Method") == "server/discover" {
			http.Error(rw, "unknown method", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodDelete {
			w.closed <- struct{}{}
		}
		handler.ServeHTTP(rw, r)
	}))
	w.url = ts.URL
	return w
}

func (w *watched) wantClosed(t *testing.T, when string) {
	t.Helper()
	select {
	case <-w.closed:
	case <-time.After(2 * time.Second):
		t.Fatalf("the session was not closed %s", when)
	}
}

func TestASessionIsClosedWhenItIsReplaced(t *testing.T) {
	w := watch(t)
	for range 2 {
		if _, err := score(context.Background(), []string{w.url}); err != nil {
			t.Fatal(err)
		}
	}
	w.wantClosed(t, "when it was replaced")
}

func TestASessionIsClosedWhenItsToolsCannotBeRead(t *testing.T) {
	w := watch(t)
	w.broken.Store(true)
	if _, err := score(context.Background(), []string{w.url}); err == nil {
		t.Fatal("scored a server with no tool list")
	}
	w.wantClosed(t, "after the failure")
}

func TestAScoreThatRunsOutOfTimeChangesNothing(t *testing.T) {
	w := watch(t)
	if _, err := score(context.Background(), []string{w.url}); err != nil {
		t.Fatal(err)
	}
	kept := sessions[w.url]
	w.slow.Store(true)
	start := time.Now()
	if _, err := score(context.Background(), []string{w.url, "150"}); err == nil {
		t.Fatal("a score outlived its time limit")
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("gave up after %v, want about 150ms", took)
	}
	time.Sleep(700 * time.Millisecond)
	if sessions[w.url] != kept {
		t.Error("the late score replaced the session")
	}
	if _, err := score(context.Background(), []string{w.url, "soon"}); err == nil {
		t.Error("accepted a time limit that is not a number")
	}
}
