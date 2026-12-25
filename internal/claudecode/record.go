package claudecode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Request struct {
	HTTP   string `json:"http"`
	Method string `json:"method,omitempty"`
	Status int    `json:"status"`
}

type Change int

const (
	NoChange Change = iota
	AnswerUnknownMethods
	MctopUserAgent
)

const (
	mctopUserAgent = "Go-http-client/1.1"
	largestRewrite = 1 << 20
)

type Recorder struct {
	URL    string
	server *http.Server
	mu     sync.Mutex
	seen   []Request
}

func Record(target string, change Change) (*Recorder, error) {
	upstream, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	local := *upstream
	local.Scheme, local.Host = "http", listener.Addr().String()
	rec := &Recorder{URL: local.String()}
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = upstream.Scheme, upstream.Host, upstream.Host
			r.Out.Header.Del("Accept-Encoding")
			if change == MctopUserAgent {
				r.Out.Header.Set("User-Agent", mctopUserAgent)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			return moveAddress(res, upstream.Scheme+"://"+upstream.Host, "http://"+listener.Addr().String())
		},
	}
	rec.server = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.Unmarshal(body, &message)
		at := rec.add(Request{HTTP: r.Method, Method: message.Method})
		if change == AnswerUnknownMethods && len(message.ID) > 0 && unknownToOldServers(message.Method) {
			rec.answered(at, http.StatusBadRequest)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"Method not found"}}`, message.ID)
			return
		}
		proxy.ServeHTTP(&statusWriter{ResponseWriter: w, set: func(code int) { rec.answered(at, code) }}, r)
	})}
	go func() { _ = rec.server.Serve(listener) }()
	return rec, nil
}

func moveAddress(res *http.Response, from, to string) error {
	for _, name := range []string{"Www-Authenticate", "Location"} {
		if v := res.Header.Get(name); v != "" {
			res.Header.Set(name, strings.ReplaceAll(v, from, to))
		}
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") || res.ContentLength > largestRewrite {
		return nil
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	body = bytes.ReplaceAll(body, []byte(from), []byte(to))
	res.Body = io.NopCloser(bytes.NewReader(body))
	res.ContentLength = int64(len(body))
	res.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

func (r *Recorder) add(q Request) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, q)
	return len(r.seen) - 1
}

func (r *Recorder) answered(at, code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen[at].Status = code
}

func (r *Recorder) Requests() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seen)
}

func (r *Recorder) Close() { _ = r.server.Close() }

type statusWriter struct {
	http.ResponseWriter
	set func(int)
}

func (w *statusWriter) WriteHeader(code int) {
	w.set(code)
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
