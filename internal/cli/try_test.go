package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/internal/claudecode"
	"github.com/aloki-alok/mctop/internal/ui"
	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const standInFlag = "MCTOP_TEST_STAND_IN_CLAUDE"

func TestMain(m *testing.M) {
	if target := os.Getenv("MCTOP_TEST_TRY"); target != "" && len(os.Args) == 1 {
		os.Exit(Try([]string{target}))
	}
	if os.Getenv(standInFlag) != "" {
		standInClaude(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func standInClaude(args []string) {
	for _, needed := range []string{"--strict-mcp-config", "--setting-sources", "--tools"} {
		if !slices.Contains(args, needed) {
			fmt.Fprintln(os.Stderr, "started without", needed)
			os.Exit(1)
		}
	}
	path := args[slices.Index(args, "--mcp-config")+1]
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		fmt.Fprintln(os.Stderr, "other users can read the settings")
		os.Exit(1)
	}
	raw, _ := os.ReadFile(path)
	var config struct {
		Servers map[string]struct {
			Type, URL string
			Headers   map[string]string
			Env       map[string]string
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &config)
	if waiting := os.Getenv("MCTOP_TEST_WAITING"); waiting != "" {
		_ = os.WriteFile(waiting, nil, 0o600)
		time.Sleep(20 * time.Second)
	}
	server := config.Servers["s"]
	post := func(method string) int {
		req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"claude-code","version":"1"}}}`))
		req.Header.Set("User-Agent", "claude-code/9")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range server.Headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	status, tools := "connected", `"mcp__s__find"`
	if server.URL == "" {
		if server.Env["ANTHROPIC_API_KEY"] == "" {
			status, tools = "failed", ""
		}
	} else {
		for _, code := range []int{post("server/discover"), post("initialize")} {
			if code == 401 {
				status, tools = "needs-auth", ""
			} else if code >= 500 {
				status, tools = "failed", ""
			}
		}
	}
	fmt.Printf(`{"type":"system","subtype":"init","claude_code_version":"9","tools":[%s],"mcp_servers":[{"name":"s","status":%q}]}`+"\n", tools, status)
}

func useStandIn(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nexec '"+os.Args[0]+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv(standInFlag, "1")
}

func mcpServer(t *testing.T, refuse func(r *http.Request, method string) int) string {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "records", Version: "1"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "find", Description: "Find a record by its id."}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		t.Error("mctop try called a tool")
		return nil, nil, nil
	})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		var message struct{ Method string }
		_ = json.Unmarshal(body, &message)
		if code := refuse(r, message.Method); code != 0 {
			w.WriteHeader(code)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func judged(t *testing.T, target string, conn mcpclient.Options) (claudecode.Report, string) {
	t.Helper()
	report, err := check(context.Background(), target, conn)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(report)
	return report, string(raw)
}

func fromClaude(r *http.Request) bool { return strings.Contains(r.UserAgent(), "claude-code") }

func TestTryProvesTheFixForAnUnknownMethod(t *testing.T) {
	useStandIn(t)
	target := mcpServer(t, func(_ *http.Request, method string) int {
		if method == "server/discover" {
			return http.StatusUnauthorized
		}
		return 0
	})
	r, said := judged(t, target, mcpclient.Options{})
	if r.Verdict != claudecode.Broken || !strings.Contains(said, "with only this change, Claude Code connects") {
		t.Errorf("got %s", said)
	}
}

func TestTryDoesNotCreditAFixWhenTheFailureStopsByItself(t *testing.T) {
	useStandIn(t)
	var refused atomic.Int32
	target := mcpServer(t, func(r *http.Request, method string) int {
		if fromClaude(r) && method == "initialize" && refused.Add(1) <= 2 {
			return http.StatusUnauthorized
		}
		return 0
	})
	_, said := judged(t, target, mcpclient.Options{})
	if strings.Contains(said, "with only this change, Claude Code connects") || strings.Contains(said, "treat every user agent the same") {
		t.Errorf("a server that recovered by itself was called fixed: %s", said)
	}
}

func TestTryNeverPassesAServerWhoseToolsItCouldNotList(t *testing.T) {
	useStandIn(t)
	target := mcpServer(t, func(_ *http.Request, method string) int {
		if method == "tools/list" {
			return http.StatusInternalServerError
		}
		return 0
	})
	if r, said := judged(t, target, mcpclient.Options{}); r.Verdict == claudecode.Works {
		t.Errorf("no tool was checked, yet it works: %s", said)
	}
}

func TestTryGivesAStdioServerTheKeysClaudeCodeMustNotHave(t *testing.T) {
	useStandIn(t)
	t.Setenv("ANTHROPIC_API_KEY", "key")
	facts, err := gather(context.Background(), "sh -c exit", mcpclient.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if facts.Seen.Status != "connected" {
		t.Error("the server lost ANTHROPIC_API_KEY, so mctop broke it")
	}
}

func TestTryDoesNotBlameARecorderItNeverRan(t *testing.T) {
	report := claudecode.Judge(claudecode.Facts{Listed: true, Seen: claudecode.Seen{Status: "failed"}})
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "recorder") {
		t.Errorf("got %s", raw)
	}
}

func TestTryKeepsURLKeysOutOfTheReport(t *testing.T) {
	useStandIn(t)
	target := mcpServer(t, func(*http.Request, string) int { return http.StatusBadGateway }) + "/mcp?key=private"
	facts, err := gather(context.Background(), target, mcpclient.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printTry(&out, ui.Style{}, target, claudecode.Judge(facts))
	if strings.Contains(out.String(), "private") {
		t.Errorf("got %s", out.String())
	}
}

func TestTryPassesHeadersToClaudeCode(t *testing.T) {
	useStandIn(t)
	target := mcpServer(t, func(r *http.Request, _ string) int {
		if r.Header.Get("Authorization") != "Bearer right" {
			return http.StatusUnauthorized
		}
		return 0
	})
	if r, said := judged(t, target, mcpclient.Options{Headers: map[string]string{"Authorization": "Bearer right"}}); r.Verdict != claudecode.Works {
		t.Errorf("got %s", said)
	}
	if r, said := judged(t, target, mcpclient.Options{Headers: map[string]string{"Authorization": "Bearer wrong"}}); r.Verdict != claudecode.Broken {
		t.Errorf("a refused key is not ready for a sign-in: %s", said)
	}
}

func TestAStoppedTryLeavesNoKeysBehind(t *testing.T) {
	useStandIn(t)
	temp, waiting := t.TempDir(), filepath.Join(t.TempDir(), "waiting")
	target := mcpServer(t, func(*http.Request, string) int { return 0 })
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MCTOP_TEST_TRY="+target, "MCTOP_TEST_WAITING="+waiting, "TMPDIR="+temp)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for began := time.Now(); time.Since(began) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(waiting); err == nil {
			break
		}
	}
	if left, _ := filepath.Glob(filepath.Join(temp, "mctop-try-*")); len(left) != 1 {
		t.Fatalf("Claude Code never started: %v", left)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err == nil {
		t.Error("a stopped check exited 0")
	}
	if left, _ := filepath.Glob(filepath.Join(temp, "mctop-try-*")); len(left) != 0 {
		t.Errorf("the keys are still in %v", left)
	}
}

func TestTryExitsZeroOnlyWhenTheServerWorks(t *testing.T) {
	useStandIn(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	fine := mcpServer(t, func(*http.Request, string) int { return 0 })
	broken := mcpServer(t, func(_ *http.Request, method string) int {
		if method == "server/discover" {
			return http.StatusUnauthorized
		}
		return 0
	})
	if code := Try([]string{fine}); code != 0 {
		t.Errorf("a working server exits %d", code)
	}
	if code := Try([]string{broken}); code != 1 {
		t.Errorf("a broken server exits %d", code)
	}
	if left, _ := filepath.Glob(filepath.Join(temp, "mctop-try-*")); len(left) != 0 {
		t.Errorf("profiles left behind: %v", left)
	}
}

func TestARefusedKeyIsNotReadyForASignIn(t *testing.T) {
	useStandIn(t)
	var base string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, base+"/mcp", base)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"response_types_supported":["code"],"code_challenge_methods_supported":["S256"]}`, base, base+"/a", base+"/t", base+"/r")
		default:
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer s.Close()
	base = s.URL
	if r, said := judged(t, base+"/mcp", mcpclient.Options{}); r.Verdict != claudecode.NeedsSignIn {
		t.Fatalf("without a key this server is ready for a sign-in: %s", said)
	}
	if r, said := judged(t, base+"/mcp", mcpclient.Options{Headers: map[string]string{"Authorization": "Bearer wrong"}}); r.Verdict != claudecode.Broken {
		t.Errorf("the key was refused, yet mctop says %s", said)
	}
}

func TestAStoppedSignInCheckMakesNoReport(t *testing.T) {
	useStandIn(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	target := mcpServer(t, func(r *http.Request, _ string) int {
		if strings.Contains(r.URL.Path, ".well-known") {
			stop()
		}
		return http.StatusUnauthorized
	})
	if facts, err := gather(ctx, target+"/mcp", mcpclient.Options{}); err == nil {
		t.Errorf("the check was stopped, yet it reports %+v", facts)
	}
}

func TestNoFormOfAURLKeyIsPrinted(t *testing.T) {
	for _, target := range []string{"https://hidden:pw@example.com/mcp", "https://hidden@example.com/mcp", "https://example.com/%zz?key=hidden", "https://example.com/mcp?key=hid%64en&a=hidden"} {
		text := `connect to "` + target + `": Post "https://hidden:xxxxx@example.com/mcp"`
		if u, err := url.Parse(target); err != nil || u.User == nil {
			text = target
		}
		if got := withoutURLKeys(text, target); strings.Contains(got, "hidden") {
			t.Errorf("%s gives %s", target, got)
		}
	}
}

func TestAnOpenToolListIsNotAnOpenServer(t *testing.T) {
	useStandIn(t)
	target := mcpServer(t, func(_ *http.Request, method string) int {
		if method == "server/discover" || method == "tools/call" {
			return http.StatusUnauthorized
		}
		return 0
	})
	r, said := judged(t, target, mcpclient.Options{})
	if r.Verdict == claudecode.Broken || strings.Contains(said, "-32601") {
		t.Errorf("tools need a sign-in here, so Claude Code is right to ask for one: %s", said)
	}
	if !strings.Contains(said, "refuses a tool call without one") {
		t.Errorf("the report does not say why the sign-in is right: %s", said)
	}
	if r.Verdict == claudecode.NeedsSignIn || !strings.Contains(said, "needs a key") {
		t.Errorf("this server publishes no sign-in, so there is none to start: %s", said)
	}
}

func withSignIn(t *testing.T, resource string, refuse func(method string) int) string {
	t.Helper()
	var base string
	server := mcpServer(t, func(_ *http.Request, method string) int { return refuse(method) })
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/.well-known/oauth-protected-resource"):
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, base+resource, base)
		case r.URL.Path == "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"response_types_supported":["code"],"code_challenge_methods_supported":["S256"]}`, base, base+"/a", base+"/t", base+"/r")
		default:
			w.Header().Del("Content-Type")
			to, _ := url.Parse(server)
			httputil.NewSingleHostReverseProxy(to).ServeHTTP(w, r)
		}
	}))
	t.Cleanup(front.Close)
	base = front.URL
	return base
}

func TestAPublishedSignInDoesNotProveToolsNeedIt(t *testing.T) {
	useStandIn(t)
	target := withSignIn(t, "/mcp", func(method string) int {
		if method == "server/discover" {
			return http.StatusUnauthorized
		}
		return 0
	}) + "/mcp"
	r, said := judged(t, target, mcpclient.Options{})
	if r.Verdict != claudecode.Unclear || !strings.Contains(said, "cannot tell") || !strings.Contains(said, "-32601") {
		t.Errorf("a call was not refused, so mctop must not call the sign-in right: %s", said)
	}
}

func TestARefusedToolCallProvesTheSignIn(t *testing.T) {
	useStandIn(t)
	target := withSignIn(t, "/mcp", func(method string) int {
		if method == "server/discover" || method == "tools/call" {
			return http.StatusUnauthorized
		}
		return 0
	}) + "/mcp"
	if r, said := judged(t, target, mcpclient.Options{}); r.Verdict != claudecode.NeedsSignIn {
		t.Errorf("got %s", said)
	}
}

func TestAForbiddenToolNameProvesNoSignIn(t *testing.T) {
	useStandIn(t)
	target := mcpServer(t, func(_ *http.Request, method string) int {
		switch method {
		case "server/discover":
			return http.StatusUnauthorized
		case "tools/call":
			return http.StatusForbidden
		}
		return 0
	})
	if _, said := judged(t, target, mcpclient.Options{}); strings.Contains(said, "refuses a tool call without one") {
		t.Errorf("403 is how a gateway refuses an unknown tool: %s", said)
	}
}

func TestASignInMessageHidesURLKeys(t *testing.T) {
	useStandIn(t)
	target := withSignIn(t, "/old", func(string) int { return http.StatusUnauthorized }) + "/mcp?key=hidden"
	if _, said := judged(t, target, mcpclient.Options{}); !strings.Contains(said, "/old") || strings.Contains(said, "hidden") {
		t.Errorf("got %s", said)
	}
}

func TestAControlRunThatFailsAnotherWayProvesNothing(t *testing.T) {
	useStandIn(t)
	var asked atomic.Int32
	target := mcpServer(t, func(r *http.Request, method string) int {
		if !fromClaude(r) || method != "server/discover" {
			return 0
		}
		if asked.Add(1) > 2 {
			return http.StatusInternalServerError
		}
		return http.StatusUnauthorized
	})
	if _, said := judged(t, target, mcpclient.Options{}); strings.Contains(said, "with only this change, Claude Code connects") {
		t.Errorf("the server changed during the check: %s", said)
	}
}

func TestARedirectDoesNotPrintAURLKey(t *testing.T) {
	got := withoutURLKeys(`Get "https://example.com/next?v=1&api_key=SECRET123": refused`, "https://example.com/mcp?api_key=SECRET123")
	if strings.Contains(got, "SECRET123") {
		t.Errorf("got %s", got)
	}
}

func TestHidingAURLKeyLeavesTheWordsAlone(t *testing.T) {
	target := "https://TOKEN:pw@example.com/mcp?tools"
	got := withoutURLKeys(`lists 3 tools; Post "https://TOKEN:***@example.com/mcp?tools"`, target)
	if want := `lists 3 tools; Post "https://example.com/mcp?..."`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
