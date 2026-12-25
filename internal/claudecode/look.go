package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	serverName = "s"
	nowhere    = "http://127.0.0.1:9"
)

var ErrMissing = errors.New("the claude command was not found, so Claude Code is not installed: https://code.claude.com/docs/en/setup")

type Target struct {
	URL     string
	SSE     bool
	Headers map[string]string
	Command []string
}

type Seen struct {
	Status  string
	Tools   []string
	Version string
}

func (t Target) config() map[string]any {
	if t.URL == "" {
		return asTheUserRunsIt(t.Command)
	}
	kind := "http"
	if t.SSE {
		kind = "sse"
	}
	config := map[string]any{"type": kind, "url": t.URL}
	if len(t.Headers) > 0 {
		config["headers"] = t.Headers
	}
	return config
}

func Look(ctx context.Context, target Target) (Seen, error) {
	program, err := exec.LookPath("claude")
	if err != nil {
		return Seen{}, ErrMissing
	}
	profile, err := os.MkdirTemp("", "mctop-try-")
	if err != nil {
		return Seen{}, err
	}
	defer os.RemoveAll(profile)
	settings, err := json.Marshal(map[string]any{"mcpServers": map[string]any{serverName: target.config()}})
	if err != nil {
		return Seen{}, err
	}
	config := filepath.Join(profile, "mcp.json")
	if err := os.WriteFile(config, settings, 0o600); err != nil {
		return Seen{}, err
	}

	stopped := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "-p", "ok", "--strict-mcp-config", "--mcp-config", config,
		"--setting-sources", "", "--tools", "", "--no-session-persistence", "--output-format", "stream-json", "--verbose")
	cmd.Env = append(withoutLogin(os.Environ()), "CLAUDE_CONFIG_DIR="+filepath.Join(profile, "claude"), "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "ANTHROPIC_BASE_URL="+nowhere)
	cmd.Cancel = func() error {
		if cmd.Process.Signal(os.Interrupt) != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
	var complaint bytes.Buffer
	cmd.Stderr = &complaint
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Seen{}, err
	}
	if err := cmd.Start(); err != nil {
		return Seen{}, err
	}
	seen, found := readInit(bufio.NewReader(out))
	cancel()
	_ = cmd.Wait()
	if !found && stopped.Err() != nil {
		return Seen{}, fmt.Errorf("stopped before Claude Code reported the server: %w", stopped.Err())
	}
	if !found {
		return Seen{}, fmt.Errorf("no report about the server from Claude Code: %s", strings.TrimSpace(complaint.String()))
	}
	return seen, nil
}

func forClaudeCode(e string) bool {
	return strings.HasPrefix(e, "ANTHROPIC_") || strings.HasPrefix(e, "CLAUDE")
}

func withoutLogin(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), forClaudeCode)
}

var setForClaudeCode = []string{"CLAUDE_CONFIG_DIR", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"}

func asTheUserRunsIt(command []string) map[string]any {
	keys := map[string]string{}
	for _, e := range os.Environ() {
		if name, value, ok := strings.Cut(e, "="); ok && forClaudeCode(e) {
			keys[name] = value
		}
	}
	var unset []string
	for _, name := range setForClaudeCode {
		if _, set := keys[name]; !set {
			unset = append(unset, name)
		}
	}
	env, noEnv := exec.LookPath("env")
	shell, noShell := exec.LookPath("sh")
	switch {
	case len(unset) == 0:
	case noEnv == nil && runtime.GOOS != "windows" && !strings.Contains(command[0], "="):
		wrapped := []string{env}
		for _, name := range unset {
			wrapped = append(wrapped, "-u", name)
		}
		command = append(wrapped, command...)
	case noShell == nil && runtime.GOOS != "windows":
		script := "unset " + strings.Join(unset, " ") + `; exec "$@"`
		command = slices.Concat([]string{shell, "-c", script, "sh"}, command)
	default:
		usual := map[string]string{"ANTHROPIC_BASE_URL": "https://api.anthropic.com"}
		if home, err := os.UserHomeDir(); err == nil {
			usual["CLAUDE_CONFIG_DIR"] = filepath.Join(home, ".claude")
		}
		for _, name := range unset {
			keys[name] = usual[name]
		}
	}
	return map[string]any{"command": command[0], "args": command[1:], "env": keys}
}

func readInit(r *bufio.Reader) (Seen, bool) {
	for {
		line, err := r.ReadBytes('\n')
		var event struct {
			Subtype string   `json:"subtype"`
			Version string   `json:"claude_code_version"`
			Tools   []string `json:"tools"`
			Servers []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"mcp_servers"`
		}
		if json.Unmarshal(line, &event) == nil && event.Subtype == "init" {
			for _, s := range event.Servers {
				if s.Name == serverName {
					return Seen{Status: s.Status, Version: event.Version, Tools: ours(event.Tools)}, true
				}
			}
			return Seen{}, false
		}
		if err != nil {
			return Seen{}, false
		}
	}
}

func ours(all []string) []string {
	var names []string
	for _, t := range all {
		if name, ok := strings.CutPrefix(t, "mcp__"+serverName+"__"); ok {
			names = append(names, name)
		}
	}
	return names
}
