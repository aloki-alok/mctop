package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aloki-alok/mctop/internal/spec"
	"github.com/aloki-alok/mctop/internal/tui"
	"github.com/aloki-alok/mctop/mcpclient"
)

// TUI connects to a target and opens the interactive browser. It is what a bare
// "mctop <target>" runs.
func TUI(args []string) int {
	return runTUI(args, "")
}

// runTUI opens the interactive browser, recording the session's tool calls into
// a spec at recordPath when one is given.
func runTUI(args []string, recordPath string) int {
	opts, rest, err := extractConn(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "usage: mctop <target>")
		return 2
	}
	target := strings.Join(rest, " ")

	// The recorder sees only the headers the user passed, captured before the
	// token cache injects an Authorization header: a cached OAuth token is this
	// machine's session, not part of the server's contract.
	var rec *spec.Recorder
	if recordPath != "" {
		rec = spec.NewRecorder(target, opts.Headers, opts.SSE)
	}

	// ctx lives for the whole session and owns in-session calls, so it is only
	// cancelled when the program exits.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	opts.Headers = withAuth(ctx, target, opts.Headers)

	// Bound the initial connect by wall clock. The SDK's transports detach the
	// context handed to Connect (so a live session survives a connect deadline),
	// which also means a stalled handshake does not honor that deadline and would
	// otherwise freeze the TUI forever (the DESIGN's cardinal failure). Race the
	// connect against a timer and bail with an error instead.
	fmt.Fprintf(os.Stderr, "connecting to %s ...\n", target)
	type dialResult struct {
		client *mcpclient.Client
		err    error
	}
	dialed := make(chan dialResult, 1)
	go func() {
		c, e := mcpclient.Connect(ctx, target, opts)
		dialed <- dialResult{c, e}
	}()

	var client *mcpclient.Client
	select {
	case d := <-dialed:
		client, err = d.client, d.err
	case <-time.After(dialTimeout):
		fmt.Fprintf(os.Stderr, "mctop: timed out connecting to %s after %s\n", target, dialTimeout)
		return 1
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		hintLogin(target, err)
		return 1
	}
	defer client.Close()

	// Only request resources and prompts when the server advertises them: asking
	// a server that does not can return an error that closes the session.
	loadCtx, loadCancel := context.WithTimeout(ctx, dialTimeout)
	tools, err := client.Tools(loadCtx)
	var resources []*sdk.Resource
	var prompts []*sdk.Prompt
	if client.HasResources() {
		resources, _ = client.Resources(loadCtx)
	}
	if client.HasPrompts() {
		prompts, _ = client.Prompts(loadCtx)
	}
	loadCancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop: list tools:", err)
		return 1
	}

	var onCall tui.CallHook
	if rec != nil {
		schemas := make(map[string]any, len(tools))
		for _, t := range tools {
			schemas[t.Name] = t.InputSchema
		}
		rec.PinSchemas(schemas)
		onCall = rec.Record
	}
	program := tea.NewProgram(tui.New(ctx, target, client, tools, resources, prompts, onCall), tea.WithAltScreen())
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	if rec != nil {
		if rec.Len() == 0 {
			fmt.Fprintln(os.Stderr, "mctop: no tool calls made, nothing recorded")
			return 0
		}
		if err := rec.Write(recordPath); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
		fmt.Printf("recorded %d call(s) to %s. run it with: mctop test %s\n", rec.Len(), recordPath, recordPath)
	}
	return 0
}
