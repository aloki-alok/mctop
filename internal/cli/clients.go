package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/aloki-alok/mctop/internal/clients"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
)

const shownBreaks = 3

const clientsUsage = "usage: mctop clients <target> [--report json] [--sse] [-H \"Name: value\"]"

type clientsArgs struct {
	target string
	conn   mcpclient.Options
	json   bool
}

func parseClientsArgs(args []string) (clientsArgs, error) {
	conn, rest, err := extractConn(args)
	if err != nil {
		return clientsArgs{}, err
	}
	a := clientsArgs{conn: conn}
	var target []string
	for i := 0; i < len(rest); i++ {
		if rest[i] != "--report" {
			target = append(target, rest[i])
			continue
		}
		if i+1 >= len(rest) || rest[i+1] != "json" {
			return clientsArgs{}, fmt.Errorf("--report takes json")
		}
		i++
		a.json = true
	}
	if len(target) == 0 {
		return clientsArgs{}, fmt.Errorf("%s", clientsUsage)
	}
	a.target = strings.Join(target, " ")
	return a, nil
}

func Clients(args []string) int {
	a, err := parseClientsArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	client, err := dial(ctx, a.target, a.conn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		hintLogin(a.target, err)
		return 1
	}
	defer client.Close()

	tools, err := client.Tools(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop: list tools:", err)
		return 1
	}
	name, version := client.Server()
	results := clients.Check(clients.Server{
		Name:         name,
		Target:       a.target,
		SSE:          a.conn.SSE,
		Instructions: client.Instructions(),
		Tools:        tools,
	})

	if a.json {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		report := struct {
			Server   string           `json:"server"`
			Version  string           `json:"version"`
			Protocol string           `json:"protocol"`
			Tools    int              `json:"tools"`
			Clients  []clients.Result `json:"clients"`
		}{name, version, client.ProtocolVersion(), len(tools), results}
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
		return 0
	}
	printClients(os.Stdout, ui.For(os.Stdout), name+" "+version, client.ProtocolVersion(), len(tools), results)
	return 0
}

func printClients(w io.Writer, s ui.Style, server, protocol string, tools int, results []clients.Result) {
	fmt.Fprintf(w, "%s %s\n", s.Bold(strings.TrimSpace(server)), s.Dim(fmt.Sprintf("· MCP %s · %d tools", protocol, tools)))
	fmt.Fprintln(w)
	for _, r := range results {
		switch r.Status() {
		case clients.Works:
			fmt.Fprintf(w, "  %s  %s\n", s.Accent(fmt.Sprintf("%-7s", clients.Works)), r.Client)
		case clients.Unknown:
			fmt.Fprintf(w, "  %-7s  %-13s  %s\n", "unknown", r.Client, s.Dim("no published limit for "+strings.Join(r.Unknown, ", ")))
			if r.Note != "" {
				fmt.Fprintf(w, "  %-7s  %-13s  %s\n", "", "", s.Dim(r.Note))
			}
		default:
			for i, b := range r.Breaks[:min(len(r.Breaks), shownBreaks)] {
				label, client := "", ""
				if i == 0 {
					label, client = string(clients.Breaks), r.Client
				}
				fmt.Fprintf(w, "  %-7s  %-13s  %s\n", label, client, b.Message)
				fmt.Fprintf(w, "  %-7s  %-13s  %s\n", "", "", s.Dim("fix: "+b.Fix))
			}
			if more := len(r.Breaks) - shownBreaks; more > 0 {
				fmt.Fprintf(w, "  %-7s  %-13s  %s\n", "", "", s.Dim(fmt.Sprintf("and %d more (--report json lists all)", more)))
			}
			if len(r.Unknown) > 0 {
				fmt.Fprintf(w, "  %-7s  %-13s  %s\n", "", "", s.Dim("no published limit for "+strings.Join(r.Unknown, ", ")))
			}
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, s.Dim("unknown is never a pass: it means the client has not published that limit"))
}
