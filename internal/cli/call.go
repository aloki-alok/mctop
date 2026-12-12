package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aloki-alok/mctop/mcpclient"
)

func Call(args []string) int {
	opts, rest, err := extractConn(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, callUsage)
		return 2
	}
	target, tool := rest[0], rest[1]

	toolArgs, err := parseToolArgs(rest[2:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()

	client, err := dial(ctx, target, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		hintLogin(target, err)
		return 1
	}
	defer client.Close()

	if len(rest) > 2 && rest[2] != "--json" {
		if tools, err := client.Tools(ctx); err == nil {
			for _, t := range tools {
				if t.Name == tool {
					toolArgs = textByType(toolArgs, rest[2:], t)
				}
			}
		}
	}

	res, err := client.Call(ctx, tool, toolArgs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop: call:", err)
		return 1
	}

	out := mcpclient.RenderResult(res)
	if res.IsError {
		fmt.Fprintln(os.Stderr, out)
		return 1
	}
	fmt.Println(out)
	return 0
}

func parseToolArgs(args []string) (map[string]any, error) {
	if len(args) == 0 {
		return nil, nil
	}
	if args[0] == "--json" {
		if len(args) != 2 {
			return nil, fmt.Errorf("--json takes exactly one object argument")
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(args[1]), &m); err != nil {
			return nil, fmt.Errorf("invalid --json: %w", err)
		}
		return m, nil
	}

	m := make(map[string]any, len(args))
	for _, pair := range args {
		key, raw, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("argument %q must be key=value", pair)
		}
		var val any
		if err := json.Unmarshal([]byte(raw), &val); err != nil {
			val = raw
		}
		m[key] = val
	}
	return m, nil
}

func textByType(args map[string]any, pairs []string, tool *sdk.Tool) map[string]any {
	if len(pairs) > 0 && pairs[0] == "--json" {
		return args
	}
	schema, _ := tool.InputSchema.(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	for _, pair := range pairs {
		key, raw, _ := strings.Cut(pair, "=")
		if p, ok := props[key].(map[string]any); ok && textOnly(p["type"]) {
			args[key] = raw
		}
	}
	return args
}

func textOnly(t any) bool {
	switch v := t.(type) {
	case string:
		return v == "string"
	case []any:
		for _, e := range v {
			if e != "string" && e != "null" {
				return false
			}
		}
		return len(v) > 0
	}
	return false
}
