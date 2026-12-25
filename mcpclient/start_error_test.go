package mcpclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAFailedStartShowsTheServersOwnError(t *testing.T) {
	server := filepath.Join(t.TempDir(), "server")
	if err := os.WriteFile(server, []byte("#!/bin/sh\necho 'API_KEY is not set' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := Connect(ctx, server, Options{})
	if err == nil || !strings.Contains(err.Error(), "API_KEY is not set") {
		t.Errorf("got %v", err)
	}
}

func connectError(t *testing.T, script string) string {
	t.Helper()
	server := filepath.Join(t.TempDir(), "server")
	if err := os.WriteFile(server, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := Connect(ctx, server, Options{})
	if err == nil {
		t.Fatal("the server never answered, yet Connect worked")
	}
	return err.Error()
}

func TestAFailedStartPrefersTheErrorLineToTheLastLine(t *testing.T) {
	got := connectError(t, "printf '%s\\n' 'Error: API_KEY is not set' '    at main.js:3' '' 'Node.js v26.15.1' >&2; exit 1\n")
	if !strings.Contains(got, "API_KEY is not set") || strings.Contains(got, "Node.js") {
		t.Errorf("got %s", got)
	}
}

func TestAChildThatKeepsStderrOpenDoesNotDelayTheError(t *testing.T) {
	began := time.Now()
	got := connectError(t, "sleep 8 >/dev/null &\necho 'boom' >&2; exit 1\n")
	if !strings.Contains(got, "boom") || time.Since(began) > 5*time.Second {
		t.Errorf("after %s got %s", time.Since(began), got)
	}
}

func TestAChildThatKeepsStderrOpenDoesNotBreakClose(t *testing.T) {
	command := exec.Command("sh", "-c", "sleep 8 & exit 0")
	stderr := &lastWords{ended: make(chan struct{})}
	started := stderr.listen(command)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	started()
	began := time.Now()
	if err := command.Wait(); err != nil || time.Since(began) > 2*time.Second {
		t.Errorf("after %s got %v", time.Since(began), err)
	}
}

func TestConnectLeavesNoReaderBehind(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 5 {
		connectError(t, "sleep 8 >/dev/null &\necho boom >&2; exit 1\n")
	}
	for began := time.Now(); runtime.NumGoroutine() > before+1 && time.Since(began) < 2*time.Second; {
		time.Sleep(20 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before+1 {
		t.Errorf("%d goroutines became %d after 5 failed starts", before, after)
	}
}

func TestCloseStopsReadingAChildThatOutlivesTheServer(t *testing.T) {
	budget := discoverBudget
	discoverBudget = 200 * time.Millisecond
	t.Cleanup(func() { discoverBudget = budget })
	server := filepath.Join(t.TempDir(), "server")
	if err := os.WriteFile(server, []byte("#!/bin/sh\nsleep 8 >/dev/null &\nMCTOP_SILENT_SERVER=1 exec '"+os.Args[0]+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := Connect(context.Background(), server, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	select {
	case <-c.stderr.ended:
	case <-time.After(2 * time.Second):
		t.Error("a reader stays behind after Close")
	}
}
