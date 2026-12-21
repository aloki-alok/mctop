package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/term"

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

	var onProgress func(mcpclient.Progress)
	if term.IsTerminal(int(os.Stderr.Fd())) {
		onProgress = func(p mcpclient.Progress) {
			fmt.Fprint(os.Stderr, "\r\x1b[K"+progressLine(p))
		}
	}
	res, err := client.CallWithProgress(ctx, tool, toolArgs, onProgress)
	if onProgress != nil {
		fmt.Fprint(os.Stderr, "\r\x1b[K")
	}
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

func progressLine(p mcpclient.Progress) string {
	var done string
	switch {
	case p.Total > 0 && p.Progress == float64(int64(p.Progress)) && p.Total == float64(int64(p.Total)):
		done = fmt.Sprintf("%d/%d", int64(p.Progress), int64(p.Total))
	case p.Total > 0:
		done = fmt.Sprintf("%.0f%%", 100*p.Progress/p.Total)
	default:
		done = strconv.FormatFloat(p.Progress, 'f', -1, 64)
	}
	return strings.TrimSpace(done + "  " + p.Message)
}

func decodeArgument(raw string, dst any) error {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if strings.Trim(raw[decoder.InputOffset():], " \t\r\n") != "" {
		return fmt.Errorf("unexpected data after JSON value")
	}
	return nil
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
		if err := decodeArgument(args[1], &m); err != nil {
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
		if err := decodeArgument(raw, &val); err != nil {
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
		if p, ok := props[key].(map[string]any); ok && textOnly(p) {
			args[key] = raw
		}
	}
	return args
}

func textOnly(p map[string]any) bool {
	var types []any
	switch v := p["type"].(type) {
	case string:
		types = []any{v}
	case []any:
		types = v
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		alts, _ := p[k].([]any)
		for _, alt := range alts {
			if m, ok := alt.(map[string]any); ok {
				types = append(types, m["type"])
			}
		}
	}
	for _, t := range types {
		if t != "string" && t != "null" {
			return false
		}
	}
	return len(types) > 0
}
