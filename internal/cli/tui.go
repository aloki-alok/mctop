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

func TUI(args []string) int {
	return runTUI(args, "")
}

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

	var rec *spec.Recorder
	if recordPath != "" {
		rec = spec.NewRecorder(target, opts.Headers, opts.SSE)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	opts.Headers = withAuth(ctx, target, opts.Headers)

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
