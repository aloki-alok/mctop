package claudecode

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fakeClaude(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func TestLookReadsWhatClaudeCodeSaw(t *testing.T) {
	fakeClaude(t, `echo '{"type":"system","subtype":"init","claude_code_version":"2.1.358","tools":["Read","mcp__s__a","mcp__s__b"],"mcp_servers":[{"name":"s","status":"connected"}]}'
sleep 20
`)
	began := time.Now()
	seen, err := Look(context.Background(), Target{URL: "https://example.com/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if seen.Status != "connected" || !slices.Equal(seen.Tools, []string{"a", "b"}) || seen.Version != "2.1.358" {
		t.Errorf("got %+v", seen)
	}
	if time.Since(began) > 10*time.Second {
		t.Error("Look waited for the model turn, which costs money")
	}
}

func TestLookKeepsTheUsersLoginAndKeysOut(t *testing.T) {
	out := filepath.Join(t.TempDir(), "env")
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "secret")
	t.Setenv("SERVER_KEY", "kept")
	t.Setenv("LOOK_OUT", out)
	fakeClaude(t, `env > "$LOOK_OUT"; echo "$@" >> "$LOOK_OUT"
echo '{"type":"system","subtype":"init","tools":[],"mcp_servers":[{"name":"s","status":"connected"}]}'
`)
	if _, err := Look(context.Background(), Target{URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer hidden-header"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "secret") || strings.Contains(got, "hidden-header") {
		t.Error("a login, key or header reached the environment or the command line")
	}
	if !strings.Contains(got, "ANTHROPIC_BASE_URL=http://127.0.0.1:9") {
		t.Error("a model turn could reach the API and cost money")
	}
	if !strings.Contains(got, "SERVER_KEY=kept") || !strings.Contains(got, "CLAUDE_CONFIG_DIR=") {
		t.Error("the server lost its own settings, or Claude Code ran in the user's profile")
	}
}

func TestLookDoesNotDependOnAFirstSession(t *testing.T) {
	fakeClaude(t, `[ "$CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC" = 1 ] && tools='"mcp__s__a","mcp__s__union"' || tools='"mcp__s__a"'
echo '{"type":"system","subtype":"init","tools":['"$tools"'],"mcp_servers":[{"name":"s","status":"connected"}]}'
`)
	seen, err := Look(context.Background(), Target{URL: "https://example.com/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(seen.Tools, "union") {
		t.Error("a new profile that waits for feature flags hides tools that a normal session shows")
	}
}

func TestLookSaysWhenClaudeCodeIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := Look(context.Background(), Target{URL: "https://example.com/mcp"}); err == nil || !strings.Contains(err.Error(), "Claude Code is not installed") {
		t.Errorf("got %v", err)
	}
}

func TestRecorderNamesEachRequestAndItsAnswer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "server/discover") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(r.URL.Path + "?" + r.URL.RawQuery + " " + string(body)))
	}))
	defer upstream.Close()
	rec, err := Record(upstream.URL+"/api/mcp?team=1", NoChange)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	post := func(body string) string {
		res, err := http.Post(rec.URL, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	post(`{"method":"server/discover"}`)
	if got := post(`{"method":"initialize"}`); got != `/api/mcp?team=1 {"method":"initialize"}` {
		t.Errorf("the server saw a changed request: %q", got)
	}
	want := []Request{{HTTP: "POST", Method: "server/discover", Status: 401}, {HTTP: "POST", Method: "initialize", Status: 200}}
	if got := rec.Requests(); !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLookPassesOnWhyClaudeCodeStopped(t *testing.T) {
	fakeClaude(t, `echo 'Invalid MCP configuration' >&2; exit 1`)
	if _, err := Look(context.Background(), Target{URL: "https://example.com/mcp"}); err == nil || !strings.Contains(err.Error(), "Invalid MCP configuration") {
		t.Errorf("got %v", err)
	}
}

func TestAServerWithoutHeadersHasNoHeadersSetting(t *testing.T) {
	if _, set := (Target{URL: "https://example.com/mcp"}).config()["headers"]; set {
		t.Error("Claude Code refuses a config whose headers are null")
	}
}

func throughRecorder(t *testing.T, change Change, handler http.HandlerFunc, body string) (int, string) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	defer upstream.Close()
	rec, err := Record(upstream.URL+"/mcp", change)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	req, _ := http.NewRequest(http.MethodPost, rec.URL, strings.NewReader(body))
	req.Header.Set("User-Agent", "claude-code/2")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, strings.ReplaceAll(string(b), strings.TrimSuffix(rec.URL, "/mcp"), "RECORDER")
}

func TestRecorderPointsSignInAddressesAtItself(t *testing.T) {
	_, body := throughRecorder(t, NoChange, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"resource":"http://` + r.Host + `/mcp"}`))
	}, `{}`)
	if body != `{"resource":"RECORDER/mcp"}` {
		t.Errorf("Claude Code refuses metadata for another address, got %s", body)
	}
}

func TestRecorderAnswersOnlyUnknownMethodsItself(t *testing.T) {
	refuse := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }
	if code, body := throughRecorder(t, AnswerUnknownMethods, refuse, `{"id":"probe-1","method":"server/discover"}`); code == 401 || !strings.Contains(body, "-32601") || !strings.Contains(body, `"probe-1"`) {
		t.Errorf("got %d %s", code, body)
	}
	if code, _ := throughRecorder(t, AnswerUnknownMethods, refuse, `{"id":1,"method":"initialize"}`); code != 401 {
		t.Errorf("a real 401 was hidden: got %d", code)
	}
}

func TestRecorderCanSendMctopsUserAgent(t *testing.T) {
	echo := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.UserAgent())) }
	if _, got := throughRecorder(t, MctopUserAgent, echo, `{}`); got != "Go-http-client/1.1" {
		t.Errorf("got %q", got)
	}
	if _, got := throughRecorder(t, NoChange, echo, `{}`); got != "claude-code/2" {
		t.Errorf("got %q", got)
	}
}

func TestAServerGetsTheSettingsItWouldHaveWithoutMctop(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_BASE_URL", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "ANTHROPIC_API_KEY"} {
		if value, set := os.LookupEnv(name); set {
			t.Setenv(name, value)
			_ = os.Unsetenv(name)
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "mine")
	config := Target{Command: []string{"env"}}.config()
	cmd := exec.Command(config["command"].(string), config["args"].([]string)...)
	cmd.Env = append(withoutLogin(os.Environ()), "ANTHROPIC_BASE_URL=http://127.0.0.1:9", "CLAUDE_CONFIG_DIR=/throwaway", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
	for name, value := range config["env"].(map[string]string) {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if !strings.Contains(got, "ANTHROPIC_API_KEY=mine") {
		t.Error("the server lost its key")
	}
	for _, name := range []string{"ANTHROPIC_BASE_URL=", "CLAUDE_CONFIG_DIR=", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="} {
		if strings.Contains(got, name) {
			t.Errorf("the server got %s from mctop, which the user never set", name)
		}
	}
}

func TestACommandPathMayHoldAnEqualsSign(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "e=q")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	server := filepath.Join(dir, "server")
	if err := os.WriteFile(server, []byte("#!/bin/sh\necho \"ran $1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := Target{Command: []string{server, "a b"}}.config()
	out, err := exec.Command(config["command"].(string), config["args"].([]string)...).Output()
	if err != nil || string(out) != "ran a b\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestWithoutAShellAServerStillGetsTheRealAPIAddress(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANTHROPIC_BASE_URL", "")
	_ = os.Unsetenv("ANTHROPIC_BASE_URL")
	config := Target{Command: []string{"server"}}.config()
	if got := config["env"].(map[string]string)["ANTHROPIC_BASE_URL"]; config["command"] != "server" || got != "https://api.anthropic.com" {
		t.Errorf("got %v", config)
	}
}

func TestAServerKeepsOddlyNamedSettingsWhereShIsDash(t *testing.T) {
	dir := t.TempDir()
	for name, program := range map[string]string{"sh": "/bin/dash", "env": "/usr/bin/env"} {
		if _, err := os.Stat(program); err != nil {
			t.Skip("this machine has no " + program)
		}
		if err := os.Symlink(program, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	config := Target{Command: []string{"/usr/bin/env"}}.config()
	cmd := exec.Command(config["command"].(string), config["args"].([]string)...)
	cmd.Env = append(withoutLogin(os.Environ()), "spring.profiles.active=prod")
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "spring.profiles.active=prod") {
		t.Errorf("the server lost a setting: %v", err)
	}
}
