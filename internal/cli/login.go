package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/aloki-alok/mctop/internal/oauth"
	"github.com/aloki-alok/mctop/internal/ui"
)

func Login(args []string) int {
	if len(args) != 1 || !isHTTP(args[0]) {
		fmt.Fprintln(os.Stderr, loginUsage)
		return 2
	}
	target := args[0]

	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	defer cancel()

	creds, err := oauth.Login(ctx, target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	if err := oauth.Save(target, creds); err != nil {
		fmt.Fprintln(os.Stderr, "mctop: save credentials:", err)
		return 1
	}
	fmt.Println("logged in to", target)
	fmt.Printf("next: mctop %s to explore it, or mctop ls %s to list its tools\n", target, target)
	return 0
}

func Logout(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, logoutUsage)
		return 2
	}
	if err := oauth.Delete(args[0]); err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	fmt.Println("logged out of", args[0])
	return 0
}

func Auth(args []string) int {
	jsonOut := false
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--report" && i+1 < len(args) && args[i+1] == "json" {
			jsonOut = true
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	if len(rest) != 1 || !isHTTP(rest[0]) {
		fmt.Fprintln(os.Stderr, authUsage)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	d, err := oauth.Discover(ctx, rest[0], &http.Client{Timeout: dialTimeout})
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 1
	}
	r := oauth.Readiness(d)
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
	} else {
		printAuth(os.Stdout, ui.For(os.Stdout), r)
	}
	for _, c := range r.Checks {
		if c.Status == oauth.Fail {
			return 1
		}
	}
	return 0
}

func printAuth(w io.Writer, s ui.Style, r oauth.Report) {
	fmt.Fprintln(w, s.Bold(r.Server))
	fmt.Fprintln(w)
	if !r.NeedsSignIn {
		fmt.Fprintln(w, "  this server answers without sign-in, so there is nothing to check")
		return
	}
	for _, c := range r.Checks {
		mark := s.Green("pass")
		switch c.Status {
		case oauth.Warn:
			mark = s.Accent("warn")
		case oauth.Fail:
			mark = s.Red("fail")
		}
		fmt.Fprintf(w, "  %s  %-18s  %s\n", mark, c.ID, c.Message)
		if c.Fix != "" {
			fmt.Fprintf(w, "  %4s  %-18s  %s\n", "", "", s.Dim("fix: "+c.Fix))
		}
	}
}
