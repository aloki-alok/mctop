package spec

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Recorder accumulates the tool calls of a live session into a Spec, so an
// interactive run can be replayed as a CI contract. It is safe for concurrent
// Record calls, which arrive from the TUI's background commands.
type Recorder struct {
	mu      sync.Mutex
	server  Server
	calls   []Call
	schemas map[string]any
}

func NewRecorder(target string, headers map[string]string, sse bool) *Recorder {
	srv := Server{SSE: sse}
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		srv.URL = target
	} else {
		srv.Command = target
	}
	if len(headers) > 0 {
		srv.Headers = make(map[string]string, len(headers))
		for name := range headers {
			srv.Headers[name] = "$" + envName(name)
		}
	}
	return &Recorder{server: srv}
}

func envName(header string) string {
	up := strings.ToUpper(header)
	return strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, up)
}

func (r *Recorder) Record(tool string, args map[string]any, isError bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := Call{Tool: tool, Args: args}
	if isError {
		f := false
		c.Assert.NotError = &f
	}
	r.calls = append(r.calls, c)
}

func (r *Recorder) PinSchemas(schemas map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.schemas = schemas
}

func (r *Recorder) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *Recorder) Spec() *Spec {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[string]bool)
	var tools []string
	var schemas map[string]any
	for _, c := range r.calls {
		if seen[c.Tool] {
			continue
		}
		seen[c.Tool] = true
		tools = append(tools, c.Tool)
		if schema, ok := r.schemas[c.Tool]; ok {
			if schemas == nil {
				schemas = make(map[string]any)
			}
			schemas[c.Tool] = schema
		}
	}
	return &Spec{Server: r.server, Expect: Expect{Tools: tools, Schemas: schemas}, Calls: r.calls}
}

func (r *Recorder) Write(path string) error {
	data, err := yaml.Marshal(r.Spec())
	if err != nil {
		return err
	}
	head := "# Recorded by mctop record. Each call asserts its observed error status;\n" +
		"# add assert.contains where it strengthens the contract.\n"
	if err := os.WriteFile(path, []byte(head+string(data)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
