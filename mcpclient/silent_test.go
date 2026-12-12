package mcpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("MCTOP_SILENT_SERVER") == "1" {
		serveIgnoringUnknownMethods()
		return
	}
	os.Exit(m.Run())
}

func serveIgnoringUnknownMethods() {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
				Meta      struct {
					ProgressToken any `json:"progressToken"`
				} `json:"_meta"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		var result any
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "silent", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "ping", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			if a := string(msg.Params.Arguments); a == "" || a == "null" {
				out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32602, "message": "Invalid input: expected record, received null"}})
				fmt.Println(string(out))
				continue
			}
			if msg.Params.Name == "slow" && msg.Params.Meta.ProgressToken != nil {
				for i, m := range []string{"gathering", "writing"} {
					out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progressToken": msg.Params.Meta.ProgressToken, "progress": i + 1, "total": 2, "message": m}})
					fmt.Println(string(out))
				}
				time.Sleep(200 * time.Millisecond)
			}
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "pong"}}}
		default:
			continue
		}
		out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
		fmt.Println(string(out))
	}
}

func TestConnectFallsBackWhenAServerIgnoresDiscover(t *testing.T) {
	t.Setenv("MCTOP_SILENT_SERVER", "1")
	defer func(old time.Duration) { discoverBudget = old }(discoverBudget)
	discoverBudget = 300 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	c, err := Connect(ctx, os.Args[0], Options{})
	if err != nil {
		t.Fatalf("connect to a server that ignores server/discover: %v", err)
	}
	defer c.Close()
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("connect took %s, want the discover budget plus a handshake", took)
	}
	if got := c.ProtocolVersion(); got != "2025-06-18" {
		t.Fatalf("negotiated %q, want the legacy 2025-06-18", got)
	}
	tools, err := c.Tools(ctx)
	if err != nil || len(tools) != 1 {
		t.Fatalf("tools = %v, %v", tools, err)
	}
}

func TestCallWithoutArgumentsSendsAnEmptyObject(t *testing.T) {
	t.Setenv("MCTOP_SILENT_SERVER", "1")
	defer func(old time.Duration) { discoverBudget = old }(discoverBudget)
	discoverBudget = 300 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Connect(ctx, os.Args[0], Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := c.Call(ctx, "ping", nil)
	if err != nil {
		t.Fatalf("a tool with no arguments must be callable with nil args: %v", err)
	}
	if got := RenderResult(res); got != "pong" {
		t.Fatalf("result = %q", got)
	}
}

func TestCallWithProgressReportsEachStep(t *testing.T) {
	t.Setenv("MCTOP_SILENT_SERVER", "1")
	defer func(old time.Duration) { discoverBudget = old }(discoverBudget)
	discoverBudget = 300 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Connect(ctx, os.Args[0], Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var mu sync.Mutex
	var got []Progress
	res, err := c.CallWithProgress(ctx, "slow", nil, func(p Progress) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, p)
	})
	if err != nil || RenderResult(res) != "pong" {
		t.Fatalf("call: %v %v", res, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0].Message != "gathering" || got[1].Progress != 2 || got[1].Total != 2 {
		t.Fatalf("progress = %+v, want gathering 1/2 then writing 2/2", got)
	}
	if _, err := c.CallWithProgress(ctx, "ping", nil, nil); err != nil {
		t.Fatalf("a nil progress callback must be allowed: %v", err)
	}
}
