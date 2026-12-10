package trace

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	statusOK         = 1
	statusError      = 2
	spanKindInternal = 1
	exportTimeout    = 10 * time.Second
)

type Tracer struct {
	url     string
	headers map[string]string
	client  *http.Client

	mu      sync.Mutex
	pending map[string][]*Span
	sends   sync.WaitGroup
	errs    []error
}

func New(endpoint string, headers map[string]string) *Tracer {
	return newTracer(strings.TrimRight(endpoint, "/")+"/v1/traces", headers)
}

func newTracer(traceURL string, headers map[string]string) *Tracer {
	return &Tracer{url: traceURL, headers: headers, client: &http.Client{Timeout: exportTimeout}, pending: map[string][]*Span{}}
}

func FromEnv() *Tracer {
	headers := parseHeaders(os.Getenv("OTEL_EXPORTER_OTLP_HEADERS"))
	if u := os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"); u != "" {
		return newTracer(u, headers)
	}
	if u := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); u != "" {
		return New(u, headers)
	}
	return nil
}

func parseHeaders(s string) map[string]string {
	headers := map[string]string{}
	for pair := range strings.SplitSeq(s, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		if decoded, err := url.QueryUnescape(strings.TrimSpace(v)); err == nil {
			v = decoded
		}
		headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return headers
}

type tracerKey struct{}
type spanKey struct{}

func With(ctx context.Context, t *Tracer) context.Context {
	if t == nil {
		return ctx
	}
	return context.WithValue(ctx, tracerKey{}, t)
}

func From(ctx context.Context) *Tracer {
	t, _ := ctx.Value(tracerKey{}).(*Tracer)
	return t
}

type Span struct {
	tracer  *Tracer
	traceID string
	spanID  string
	parent  string
	name    string
	start   time.Time
	end     time.Time
	attrs   []kv
	err     error
}

func Start(ctx context.Context, name string) (context.Context, *Span) {
	t := From(ctx)
	if t == nil {
		return ctx, nil
	}
	s := &Span{tracer: t, spanID: randomHex(8), name: name, start: time.Now()}
	if parent, ok := ctx.Value(spanKey{}).(*Span); ok {
		s.traceID, s.parent = parent.traceID, parent.spanID
	} else {
		s.traceID = randomHex(16)
	}
	return context.WithValue(ctx, spanKey{}, s), s
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Span) Set(key string, value any) {
	if s == nil {
		return
	}
	s.attrs = append(s.attrs, kv{Key: key, Value: valueOf(value)})
}

func (s *Span) End(err error) {
	if s == nil {
		return
	}
	s.end, s.err = time.Now(), err
	t := s.tracer
	t.mu.Lock()
	t.pending[s.traceID] = append(t.pending[s.traceID], s)
	var done []*Span
	if s.parent == "" {
		done = t.pending[s.traceID]
		delete(t.pending, s.traceID)
	}
	t.mu.Unlock()
	if done == nil {
		return
	}
	t.sends.Add(1)
	go func() {
		defer t.sends.Done()
		if err := t.send(done); err != nil {
			t.mu.Lock()
			t.errs = append(t.errs, err)
			t.mu.Unlock()
		}
	}()
}

func (t *Tracer) Flush(ctx context.Context) error {
	if t == nil {
		return nil
	}
	done := make(chan struct{})
	go func() {
		t.sends.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	err := errors.Join(t.errs...)
	t.errs = nil
	return err
}

func (t *Tracer) send(spans []*Span) error {
	out := make([]otlpSpan, len(spans))
	for i, s := range spans {
		status := otlpStatus{Code: statusOK}
		if s.err != nil {
			status = otlpStatus{Code: statusError, Message: s.err.Error()}
		}
		out[i] = otlpSpan{
			TraceID: s.traceID, SpanID: s.spanID, ParentSpanID: s.parent, Name: s.name, Kind: spanKindInternal,
			Start: strconv.FormatInt(s.start.UnixNano(), 10), End: strconv.FormatInt(s.end.UnixNano(), 10),
			Attributes: s.attrs, Status: status,
		}
	}
	body, err := json.Marshal(otlpRequest{ResourceSpans: []resourceSpans{{
		Resource:   resource{Attributes: []kv{{Key: "service.name", Value: valueOf("mctop")}}},
		ScopeSpans: []scopeSpans{{Scope: scope{Name: "mctop"}, Spans: out}},
	}}})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, t.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("send traces to %s: %w", t.url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("send traces to %s: %s", t.url, resp.Status)
	}
	return nil
}

type otlpRequest struct {
	ResourceSpans []resourceSpans `json:"resourceSpans"`
}

type resourceSpans struct {
	Resource   resource     `json:"resource"`
	ScopeSpans []scopeSpans `json:"scopeSpans"`
}

type resource struct {
	Attributes []kv `json:"attributes"`
}

type scopeSpans struct {
	Scope scope      `json:"scope"`
	Spans []otlpSpan `json:"spans"`
}

type scope struct {
	Name string `json:"name"`
}

type otlpSpan struct {
	TraceID      string     `json:"traceId"`
	SpanID       string     `json:"spanId"`
	ParentSpanID string     `json:"parentSpanId,omitempty"`
	Name         string     `json:"name"`
	Kind         int        `json:"kind"`
	Start        string     `json:"startTimeUnixNano"`
	End          string     `json:"endTimeUnixNano"`
	Attributes   []kv       `json:"attributes,omitempty"`
	Status       otlpStatus `json:"status"`
}

type otlpStatus struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type kv struct {
	Key   string `json:"key"`
	Value value  `json:"value"`
}

type value struct {
	String *string  `json:"stringValue,omitempty"`
	Bool   *bool    `json:"boolValue,omitempty"`
	Int    *string  `json:"intValue,omitempty"`
	Double *float64 `json:"doubleValue,omitempty"`
}

func (v value) any() any {
	switch {
	case v.String != nil:
		return *v.String
	case v.Bool != nil:
		return *v.Bool
	case v.Int != nil:
		return *v.Int
	case v.Double != nil:
		return *v.Double
	}
	return nil
}

func valueOf(x any) value {
	switch v := x.(type) {
	case string:
		return value{String: &v}
	case bool:
		return value{Bool: &v}
	case int:
		s := strconv.Itoa(v)
		return value{Int: &s}
	case float64:
		return value{Double: &v}
	}
	s := fmt.Sprint(x)
	return value{String: &s}
}
