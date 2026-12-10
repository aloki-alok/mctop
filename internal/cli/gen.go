package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aloki-alok/mctop/internal/gen/openapi"
	"github.com/aloki-alok/mctop/internal/gen/server"
	"github.com/aloki-alok/mctop/internal/gen/tool"
)

const genUsage = "usage: mctop gen <openapi.yaml | URL> [--shape endpoint|task] [--base URL] [-H \"Name: value\"] [--read-only] [--include PATTERN] [--tag TAG] [--timeout 30s] [--http ADDR]"

type genArgs struct {
	spec     string
	shape    server.Shape
	base     string
	headers  map[string]string
	readOnly bool
	filter   tool.Filter
	timeout  time.Duration
	http     string
}

func parseGenArgs(args []string) (genArgs, error) {
	conn, rest, err := extractConn(args)
	if err != nil {
		return genArgs{}, err
	}
	if conn.SSE {
		return genArgs{}, fmt.Errorf("--sse is for connecting to a server; gen serves one")
	}
	a := genArgs{shape: server.ShapeEndpoint, headers: conn.Headers, timeout: 30 * time.Second}
	for i := 0; i < len(rest); i++ {
		flag := rest[i]
		switch flag {
		case "--read-only":
			a.readOnly = true
			continue
		case "--shape", "--base", "--include", "--tag", "--timeout", "--http":
		default:
			if strings.HasPrefix(flag, "-") {
				return a, fmt.Errorf("unknown flag %q", flag)
			}
			if a.spec != "" {
				return a, fmt.Errorf("unexpected argument %q", flag)
			}
			a.spec = flag
			continue
		}
		if i+1 >= len(rest) {
			return a, fmt.Errorf("%s needs a value", flag)
		}
		i++
		val := rest[i]
		switch flag {
		case "--shape":
			a.shape = server.Shape(val)
			if a.shape != server.ShapeEndpoint && a.shape != server.ShapeTask {
				return a, fmt.Errorf("--shape is endpoint or task")
			}
		case "--base":
			a.base = val
		case "--include":
			a.filter.Include = append(a.filter.Include, val)
		case "--tag":
			a.filter.Tags = append(a.filter.Tags, val)
		case "--timeout":
			if a.timeout, err = time.ParseDuration(val); err != nil {
				return a, fmt.Errorf("--timeout takes a duration, such as 30s")
			}
		case "--http":
			a.http = val
			if strings.HasPrefix(val, ":") {
				a.http = "127.0.0.1" + val
			}
		}
	}
	if a.spec == "" {
		return a, fmt.Errorf("missing OpenAPI spec (a file or an http(s) URL)")
	}
	return a, nil
}

func Gen(version string, args []string) int {
	a, err := parseGenArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		fmt.Fprintln(os.Stderr, genUsage)
		return 2
	}
	doc, specURL, err := loadSpec(a.spec)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	for _, w := range doc.Warnings {
		fmt.Fprintln(os.Stderr, "mctop:", w)
	}
	base, err := server.ResolveBase(doc, a.base, specURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	defs := tool.Defs(doc, a.readOnly, a.filter)
	if len(defs) == 0 {
		fmt.Fprintln(os.Stderr, "mctop: no operations to serve; check --read-only, --include and --tag")
		return 1
	}
	srv := server.New(server.Config{Doc: doc, Defs: defs, BaseURL: base, Headers: a.headers, Timeout: a.timeout, Version: version, Shape: a.shape})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if a.http != "" {
		fmt.Fprintf(os.Stderr, "mctop: serving %s (%s shape) at http://%s/mcp, calling %s\n", a.spec, a.shape, a.http, base)
		err = server.RunHTTP(ctx, srv, a.http, fmt.Sprintf("MCP server for %s. Connect to /mcp.\n", a.spec))
	} else {
		err = server.RunStdio(ctx, srv)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	return 0
}

func loadSpec(spec string) (*openapi.Document, string, error) {
	var data []byte
	var specURL string
	if strings.HasPrefix(spec, "http://") || strings.HasPrefix(spec, "https://") {
		specURL = spec
		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Get(spec)
		if err != nil {
			return nil, "", fmt.Errorf("fetch spec: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("fetch spec: %s", resp.Status)
		}
		if data, err = io.ReadAll(io.LimitReader(resp.Body, 16<<20)); err != nil {
			return nil, "", fmt.Errorf("read spec: %w", err)
		}
	} else {
		var err error
		if data, err = os.ReadFile(spec); err != nil {
			return nil, "", fmt.Errorf("read spec: %w", err)
		}
	}
	doc, err := openapi.Load(data)
	return doc, specURL, err
}
