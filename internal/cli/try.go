package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aloki-alok/mctop/internal/claudecode"
	"github.com/aloki-alok/mctop/internal/oauth"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
)

const (
	tryUsage   = "usage: mctop try <target> [--report json] [--sse] [-H \"Name: value\"]"
	tryTimeout = 2 * time.Minute
)

func Try(args []string) int {
	conn, rest, err := extractConn(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	target, asJSON, err := targetAndReport(rest, tryUsage)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	report, err := check(ctx, target, conn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		if errors.Is(err, claudecode.ErrMissing) {
			return 2
		}
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(os.Stderr, "mctop:", err)
			return 1
		}
	} else {
		printTry(os.Stdout, ui.For(os.Stdout), target, report)
	}
	if report.Verdict == claudecode.Works || report.Verdict == claudecode.NeedsSignIn {
		return 0
	}
	return 1
}

func targetAndReport(rest []string, usage string) (target string, asJSON bool, err error) {
	var words []string
	for i := 0; i < len(rest); i++ {
		if rest[i] != "--report" {
			words = append(words, rest[i])
			continue
		}
		if i+1 >= len(rest) || rest[i+1] != "json" {
			return "", false, fmt.Errorf("--report takes json")
		}
		i++
		asJSON = true
	}
	if len(words) == 0 {
		return "", false, fmt.Errorf("%s", usage)
	}
	return strings.Join(words, " "), asJSON, nil
}

func check(ctx context.Context, target string, conn mcpclient.Options) (claudecode.Report, error) {
	facts, err := gather(ctx, target, conn)
	if err != nil {
		return claudecode.Report{}, err
	}
	report := claudecode.Judge(facts)
	for i, step := range report.Steps {
		report.Steps[i].Message = withoutURLKeys(step.Message, target)
		report.Steps[i].Fix = withoutURLKeys(step.Fix, target)
	}
	return report, nil
}

func gather(ctx context.Context, target string, conn mcpclient.Options) (claudecode.Facts, error) {
	var facts claudecode.Facts
	facts.Listed, facts.Error = list(ctx, target, conn, &facts)
	facts.Error = withoutURLKeys(facts.Error, target)

	as := claudecode.Target{Command: strings.Fields(target)}
	if !isHTTP(target) && len(as.Command) == 0 {
		return facts, errors.New(tryUsage)
	}
	if isHTTP(target) {
		as = claudecode.Target{URL: target, SSE: conn.SSE, Headers: conn.Headers}
	}
	seen, err := claudecode.Look(ctx, as)
	if err != nil {
		return facts, err
	}
	facts.Seen = seen
	if !isHTTP(target) || seen.Status == "connected" {
		return facts, nil
	}
	if facts.Listed && seen.Status == "needs-auth" {
		facts.Locked = refusesACall(ctx, target, conn)
	}
	if !facts.Listed || seen.Status == "needs-auth" {
		if len(conn.Headers) > 0 && !facts.Listed {
			return facts, nil
		}
		if d, err := oauth.Discover(ctx, target, &http.Client{Timeout: dialTimeout}); err == nil {
			report := oauth.Readiness(d)
			facts.SignIn = &report
		}
		if ctx.Err() != nil {
			return facts, fmt.Errorf("stopped before the check ended: %w", ctx.Err())
		}
		if !facts.Listed || facts.Locked || facts.SignIn != nil && facts.SignIn.NeedsSignIn {
			return facts, nil
		}
	}
	if conn.SSE {
		return facts, nil
	}
	err = replay(ctx, target, as, &facts)
	return facts, err
}

const noSuchTool = "mctop_no_such_tool"

func refusesACall(ctx context.Context, target string, conn mcpclient.Options) bool {
	recorder, err := claudecode.Record(target, claudecode.NoChange)
	if err != nil {
		return false
	}
	defer recorder.Close()
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	client, err := mcpclient.Connect(ctx, recorder.URL, conn)
	if err != nil {
		return false
	}
	defer client.Close()
	_, _ = client.Call(ctx, noSuchTool, nil)
	return slices.ContainsFunc(recorder.Requests(), func(q claudecode.Request) bool {
		return q.Method == "tools/call" && q.Status == http.StatusUnauthorized
	})
}

func replay(ctx context.Context, target string, as claudecode.Target, facts *claudecode.Facts) error {
	look := func(change claudecode.Change) (claudecode.Seen, []claudecode.Request, error) {
		recorder, err := claudecode.Record(target, change)
		if err != nil {
			return claudecode.Seen{}, nil, err
		}
		defer recorder.Close()
		as.URL = recorder.URL
		seen, err := claudecode.Look(ctx, as)
		return seen, recorder.Requests(), err
	}
	seen, requests, err := look(claudecode.NoChange)
	if err != nil {
		return err
	}
	facts.Requests, facts.Repeated = requests, seen.Status != "connected"
	change := claudecode.FixToTry(requests)
	if !facts.Repeated || change == claudecode.NoChange {
		return nil
	}
	tried, _, err := look(change)
	if err != nil {
		return err
	}
	if tried.Status == "connected" {
		again, _, err := look(claudecode.NoChange)
		if err != nil {
			return err
		}
		if again.Status != facts.Seen.Status {
			facts.Repeated = false
			return nil
		}
	}
	facts.Tried = &tried
	return nil
}

func withoutURLKeys(text, target string) string {
	if !isHTTP(target) {
		return text
	}
	if _, query, ok := strings.Cut(target, "?"); ok && query != "" {
		text = strings.ReplaceAll(text, "?"+query, "?...")
		for _, pair := range strings.Split(query, "&") {
			if _, value, ok := strings.Cut(pair, "="); ok && value != "" {
				text = strings.ReplaceAll(text, pair, "...")
			}
		}
	}
	if u, err := url.Parse(target); err == nil && u.User != nil {
		login := regexp.MustCompile(`://` + regexp.QuoteMeta(url.User(u.User.Username()).String()) + `(:[^@/]*)?@`)
		text = login.ReplaceAllString(text, "://")
	}
	return text
}

func list(ctx context.Context, target string, conn mcpclient.Options, facts *claudecode.Facts) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	client, err := mcpclient.Connect(ctx, target, conn)
	if err != nil {
		return false, err.Error()
	}
	defer client.Close()
	facts.Tools, err = client.Tools(ctx)
	if err != nil {
		return false, err.Error()
	}
	return true, ""
}

var tryVerdicts = map[claudecode.Verdict]string{
	claudecode.Works:       "works in Claude Code",
	claudecode.NeedsSignIn: "ready for a sign-in in Claude Code",
	claudecode.Broken:      "does not work in Claude Code",
	claudecode.Partial:     "connects, but Claude Code does not show every tool",
	claudecode.Unclear:     "no clear answer",
}

func printTry(w io.Writer, s ui.Style, target string, r claudecode.Report) {
	fmt.Fprintf(w, "%s %s\n\n", s.Bold(tryVerdicts[r.Verdict]), s.Dim(strings.TrimSpace("· "+withoutURLKeys(target, target)+" · Claude Code "+r.Version)))
	for _, step := range r.Steps {
		fmt.Fprintf(w, "  %-4s  %-8s  %s\n", step.Status, step.Name, step.Message)
		if step.Fix != "" {
			fmt.Fprintf(w, "  %-4s  %-8s  %s\n", "", "", s.Dim("fix: "+step.Fix))
		}
	}
	if len(r.Requests) > 0 {
		fmt.Fprintf(w, "\n%s\n", s.Dim("what Claude Code sent, and the answer"))
		for _, q := range r.Requests {
			fmt.Fprintf(w, "  %d  %-6s %s\n", q.Status, q.HTTP, q.Method)
		}
	}
}
