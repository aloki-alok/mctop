package eval

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func flakyProvider(t *testing.T, failures int, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if int(calls.Add(1)) <= failures {
			w.Header().Set("Retry-After", "0")
			http.Error(w, `{"error":"busy"}`, status)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(ts.Close)
	return ts, &calls
}

func TestPostJSONRetriesRateLimitsAndServerErrors(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
		ts, calls := flakyProvider(t, 2, status)
		var out struct{ OK bool }
		if err := postJSON(context.Background(), ts.URL, nil, map[string]any{}, &out); err != nil {
			t.Fatalf("status %d: %v", status, err)
		}
		if !out.OK || calls.Load() != 3 {
			t.Fatalf("status %d: ok=%v after %d calls, want ok after 3", status, out.OK, calls.Load())
		}
	}
}

func TestPostJSONGivesUpAfterItsRetries(t *testing.T) {
	ts, calls := flakyProvider(t, 100, http.StatusTooManyRequests)
	if err := postJSON(context.Background(), ts.URL, nil, map[string]any{}, &struct{}{}); err == nil {
		t.Fatal("want an error once retries run out")
	}
	if calls.Load() != maxAttempts {
		t.Fatalf("made %d calls, want %d", calls.Load(), maxAttempts)
	}
}

func TestPostJSONDoesNotRetryABadRequest(t *testing.T) {
	ts, calls := flakyProvider(t, 100, http.StatusBadRequest)
	if err := postJSON(context.Background(), ts.URL, nil, map[string]any{}, &struct{}{}); err == nil {
		t.Fatal("want an error")
	}
	if calls.Load() != 1 {
		t.Fatalf("made %d calls for a 400, want 1", calls.Load())
	}
}
