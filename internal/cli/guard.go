package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aloki-alok/mctop/internal/guard"
	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const guardUsage = "usage: mctop guard <target> [--config guard.yaml] [--http ADDR] [--sse] [-H \"Name: value\"]"

type guardArgs struct {
	target string
	conn   mcpclient.Options
	config string
	http   string
}

func parseGuardArgs(args []string) (guardArgs, error) {
	conn, rest, err := extractConn(args)
	if err != nil {
		return guardArgs{}, err
	}
	a := guardArgs{conn: conn}
	var target []string
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--config", "--http":
			if i+1 >= len(rest) {
				return a, fmt.Errorf("%s needs a value", rest[i])
			}
			if rest[i] == "--config" {
				a.config = rest[i+1]
			} else {
				a.http = rest[i+1]
				if strings.HasPrefix(a.http, ":") {
					a.http = "127.0.0.1" + a.http
				}
			}
			i++
		default:
			target = append(target, rest[i])
		}
	}
	a.target = strings.Join(target, " ")
	if a.target == "" {
		return a, fmt.Errorf("missing target: the server to guard")
	}
	return a, nil
}

func Guard(args []string) int {
	a, err := parseGuardArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		fmt.Fprintln(os.Stderr, guardUsage)
		return 2
	}
	var cfg guard.Config
	if a.config != "" {
		if cfg, err = guard.LoadConfig(a.config); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 2
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, flush := withTraces(ctx)
	defer flush()
	defer stop()
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	up, err := dial(dialCtx, a.target, a.conn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	defer up.Close()
	srv, err := guard.New(ctx, up, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	if tools, err := up.Tools(ctx); err == nil {
		var dry []string
		for _, t := range tools {
			if guard.IsDestructive(t) && !slices.Contains(cfg.AllowDestructive, t.Name) {
				dry = append(dry, t.Name)
			}
		}
		if len(dry) > 0 {
			fmt.Fprintf(os.Stderr, "mctop: dry run for %s; list a tool under allow_destructive to let it run\n", strings.Join(dry, ", "))
		}
	}

	if a.http == "" {
		err = srv.Run(ctx, &sdk.StdioTransport{})
	} else {
		fmt.Fprintf(os.Stderr, "mctop: guarding %s at http://%s/mcp; agents that connect there share one budget\n", a.target, a.http)
		err = serveHTTP(ctx, srv, a.http)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	return 0
}

func serveHTTP(ctx context.Context, srv *sdk.Server, addr string) error {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler(srv))
	hs := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
		return ctx.Err()
	case err := <-errc:
		return err
	}
}

const statelessProtocol = "2026-07-28"

func mcpHandler(srv *sdk.Server) http.Handler {
	serve := func(*http.Request) *sdk.Server { return srv }
	stateful := sdk.NewStreamableHTTPHandler(serve, nil)
	stateless := sdk.NewStreamableHTTPHandler(serve, &sdk.StreamableHTTPOptions{Stateless: true})
	route := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mcp-Protocol-Version") >= statelessProtocol {
			stateless.ServeHTTP(w, r)
			return
		}
		stateful.ServeHTTP(w, r)
	})
	return localOriginsOnly(route)
}

func localOriginsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !isLoopback(u.Hostname()) {
				http.Error(w, "Forbidden: unknown Origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
