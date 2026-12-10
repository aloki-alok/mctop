package mcpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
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
