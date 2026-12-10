package tracetest

import (
	"encoding/json"
	"net/http"
	"sync"
)

type attr struct {
	Key   string `json:"key"`
	Value value  `json:"value"`
}

type value struct {
	String *string  `json:"stringValue"`
	Bool   *bool    `json:"boolValue"`
	Int    *string  `json:"intValue"`
	Double *float64 `json:"doubleValue"`
}

func (v value) get() any {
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

type Collector struct {
	mu      sync.Mutex
	Spans   []Received
	Headers []http.Header
}

type Received struct {
	TraceID, SpanID, ParentSpanID, Name string
	Attrs                               map[string]any
	Status                              int
	StatusMessage                       string
}

func (c *Collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ResourceSpans []struct {
			Resource struct {
				Attributes []attr `json:"attributes"`
			} `json:"resource"`
			ScopeSpans []struct {
				Spans []struct {
					TraceID      string `json:"traceId"`
					SpanID       string `json:"spanId"`
					ParentSpanID string `json:"parentSpanId"`
					Name         string `json:"name"`
					Start        string `json:"startTimeUnixNano"`
					End          string `json:"endTimeUnixNano"`
					Attributes   []attr `json:"attributes"`
					Status       struct {
						Code    int    `json:"code"`
						Message string `json:"message"`
					} `json:"status"`
				} `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	if r.URL.Path != "/v1/traces" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Headers = append(c.Headers, r.Header.Clone())
	for _, rs := range body.ResourceSpans {
		for _, ss := range rs.ScopeSpans {
			for _, s := range ss.Spans {
				attrs := map[string]any{}
				for _, a := range append(rs.Resource.Attributes, s.Attributes...) {
					attrs[a.Key] = a.Value.get()
				}
				if s.Start == "" || s.End == "" {
					http.Error(w, "missing times", http.StatusBadRequest)
					return
				}
				c.Spans = append(c.Spans, Received{s.TraceID, s.SpanID, s.ParentSpanID, s.Name, attrs, s.Status.Code, s.Status.Message})
			}
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (c *Collector) Received() []Received {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Received(nil), c.Spans...)
}

func (c *Collector) Traces() map[string][]Received {
	out := map[string][]Received{}
	for _, s := range c.Received() {
		out[s.TraceID] = append(out[s.TraceID], s)
	}
	return out
}
