package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aloki-alok/mctop/internal/wait"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	waitUsage      = "usage: mctop wait <target> [--webhook ADDR] [--webhook-secret S] [--http ADDR] [--sse] [-H \"Name: value\"]"
	defaultWebhook = "127.0.0.1:8790"
)

type waitArgs struct {
	guardArgs
	webhook string
	secret  string
}

func parseWaitArgs(args []string) (waitArgs, error) {
	a := waitArgs{webhook: defaultWebhook, secret: os.Getenv("MCTOP_WEBHOOK_SECRET")}
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] != "--webhook" && args[i] != "--webhook-secret" {
			rest = append(rest, args[i])
			continue
		}
		if i+1 >= len(args) {
			return a, fmt.Errorf("%s needs a value", args[i])
		}
		if args[i] == "--webhook-secret" {
			a.secret = args[i+1]
		} else {
			a.webhook = args[i+1]
			if strings.HasPrefix(a.webhook, ":") {
				a.webhook = "127.0.0.1" + a.webhook
			}
		}
		i++
	}
	if host, _, err := net.SplitHostPort(a.webhook); err == nil && a.secret == "" && !isLoopback(host) {
		return a, fmt.Errorf("a webhook on %s takes anyone's POST into the agent's context; set --webhook-secret", a.webhook)
	}
	g, err := parseGuardArgs(rest)
	if err != nil {
		return a, err
	}
	if g.config != "" {
		return a, fmt.Errorf("--config belongs to mctop guard")
	}
	a.guardArgs = g
	return a, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func Wait(args []string) int {
	a, err := parseWaitArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		fmt.Fprintln(os.Stderr, waitUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	hub := wait.NewHub()
	ln, err := net.Listen("tcp", a.webhook)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop: webhook listener:", err)
		return 1
	}
	hooks := &http.Server{Handler: wait.WebhooksWithSecret(hub, a.secret), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hooks.Serve(ln) }()
	defer hooks.Close()
	fmt.Fprintf(os.Stderr, "mctop: webhooks at http://%s/hook/NAME\n", ln.Addr())

	a.conn.Notify = func(method string, params any) {
		hub.Publish(wait.Event{Source: wait.SourceServer, Name: method, Body: params})
	}
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	up, err := dial(dialCtx, a.target, a.conn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	defer up.Close()
	srv, err := wait.New(ctx, up, hub, up.CanSubscribe())
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	if a.http == "" {
		err = srv.Run(ctx, &sdk.StdioTransport{})
	} else {
		err = serveHTTP(ctx, srv, a.http)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	return 0
}
