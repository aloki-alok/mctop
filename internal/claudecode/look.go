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
	"strings"
	"time"
)

const serverName = "s"

var ErrMissing = errors.New("Claude Code is not installed: https://code.claude.com/docs/en/setup")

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
		return map[string]any{"command": t.Command[0], "args": t.Command[1:]}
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

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "-p", "ok", "--strict-mcp-config", "--mcp-config", config,
		"--setting-sources", "", "--tools", "", "--no-session-persistence", "--output-format", "stream-json", "--verbose")
	cmd.Env = append(withoutLogin(os.Environ()), "CLAUDE_CONFIG_DIR="+filepath.Join(profile, "claude"))
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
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
	if !found {
		return Seen{}, fmt.Errorf("Claude Code stopped before it reported the server: %s", strings.TrimSpace(complaint.String()))
	}
	return seen, nil
}

func withoutLogin(env []string) []string {
	var kept []string
	for _, e := range env {
		if !strings.HasPrefix(e, "ANTHROPIC_") && !strings.HasPrefix(e, "CLAUDE") {
			kept = append(kept, e)
		}
	}
	return kept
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
