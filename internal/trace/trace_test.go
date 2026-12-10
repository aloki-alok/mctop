package trace

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aloki-alok/mctop/internal/trace/tracetest"
)

func TestATraceIsSentWhenItsRootEnds(t *testing.T) {
	col := &tracetest.Collector{}
	ts := httptest.NewServer(col)
	defer ts.Close()
	tr := New(ts.URL, map[string]string{"x-team": "a"})
	ctx := With(context.Background(), tr)

	ctx, root := Start(ctx, "eval run")
	root.Set("task", "sum")
	_, call := Start(ctx, "tools/call add")
	call.Set("steps", 2)
	call.End(nil)
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(col.Received()) != 0 {
		t.Fatal("spans were sent before the root ended")
	}
	root.Set("pass", false)
	root.End(errors.New("wrong answer"))
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	got := col.Received()
	if len(got) != 2 {
		t.Fatalf("got %d spans, want 2: %+v", len(got), got)
	}
	r, c := got[1], got[0]
	if r.Name != "eval run" {
		r, c = c, r
	}
	if len(r.TraceID) != 32 || len(r.SpanID) != 16 || r.ParentSpanID != "" {
		t.Fatalf("root ids: %+v", r)
	}
	if c.TraceID != r.TraceID || c.ParentSpanID != r.SpanID {
		t.Fatalf("child %+v is not under root %+v", c, r)
	}
	if r.Attrs["task"] != "sum" || r.Attrs["pass"] != false || c.Attrs["steps"] != "2" || r.Attrs["service.name"] != "mctop" {
		t.Fatalf("attributes: root %v child %v", r.Attrs, c.Attrs)
	}
	if r.Status != 2 || c.Status != 1 {
		t.Fatalf("status root %d child %d, want error 2 and ok 1", r.Status, c.Status)
	}
	if col.Headers[0].Get("x-team") != "a" {
		t.Fatal("configured headers were not sent")
	}
}

func TestTwoRootsAreTwoTraces(t *testing.T) {
	col := &tracetest.Collector{}
	ts := httptest.NewServer(col)
	defer ts.Close()
	tr := New(ts.URL, nil)
	ctx := With(context.Background(), tr)
	for range 2 {
		_, s := Start(ctx, "run")
		s.End(nil)
	}
	_ = tr.Flush(context.Background())
	if got := col.Received(); len(got) != 2 || got[0].TraceID == got[1].TraceID {
		t.Fatalf("want two spans in two traces, got %+v", got)
	}
}

func TestNoTracerIsANoOp(t *testing.T) {
	ctx, s := Start(context.Background(), "run")
	s.Set("a", 1)
	s.End(nil)
	if From(ctx) != nil {
		t.Fatal("a context without a tracer should stay without one")
	}
}

func TestFromEnv(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	if FromEnv() != nil {
		t.Fatal("no endpoint should mean no tracer")
	}
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://c:4318/")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "authorization=Bearer%20k, x-a = b")
	tr := FromEnv()
	if tr == nil || tr.url != "http://c:4318/v1/traces" || tr.headers["authorization"] != "Bearer k" || tr.headers["x-a"] != "b" {
		t.Fatalf("tracer = %+v", tr)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "http://t:4318/custom")
	if tr := FromEnv(); tr.url != "http://t:4318/custom" {
		t.Fatalf("the traces endpoint is used as is, got %q", tr.url)
	}
}

func TestAFailedExportIsReported(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer ts.Close()
	tr := New(ts.URL, nil)
	_, s := Start(With(context.Background(), tr), "run")
	s.End(nil)
	if err := tr.Flush(context.Background()); err == nil {
		t.Fatal("a 503 from the collector should surface from Flush")
	}
}

func TestHeaderValuesArePercentDecodedOnly(t *testing.T) {
	if got := parseHeaders("authorization=Bearer%20ab+cd")["authorization"]; got != "Bearer ab+cd" {
		t.Fatalf("got %q; a + in a token must survive", got)
	}
}

func TestFlushWhileSpansEndIsRaceFree(t *testing.T) {
	col := &tracetest.Collector{}
	ts := httptest.NewServer(col)
	defer ts.Close()
	tr := New(ts.URL, nil)
	ctx := With(context.Background(), tr)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			_, s := Start(ctx, "run")
			s.End(nil)
		}
	}()
	for range 5 {
		_ = tr.Flush(context.Background())
	}
	<-done
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(col.Received()); n != 50 {
		t.Fatalf("collector got %d of 50 traces", n)
	}
}

func TestADownCollectorKeepsOneErrorAndABoundedQueue(t *testing.T) {
	arrived, block := make(chan struct{}, 1), make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-block
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ts.Close()
	var unblock sync.Once
	defer unblock.Do(func() { close(block) })
	tr := New(ts.URL, nil)
	ctx := With(context.Background(), tr)
	_, first := Start(ctx, "run")
	first.End(nil)
	<-arrived
	for range maxQueued + 5 {
		_, s := Start(ctx, "run")
		s.End(nil)
	}
	tr.mu.Lock()
	queued, dropped := tr.queuedTraces, tr.dropped
	tr.mu.Unlock()
	if queued != maxQueued || dropped != 5 {
		t.Fatalf("queued %d dropped %d; want %d queued and 5 dropped", queued, dropped, maxQueued)
	}
	unblock.Do(func() { close(block) })
	err := tr.Flush(context.Background())
	if err == nil || !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), fmt.Sprintf("%d traces not sent", maxQueued+6)) {
		t.Fatalf("err = %v", err)
	}
}
