package wait

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHubKeepsEventsThatArriveBeforeTheWait(t *testing.T) {
	h := NewHub()
	h.Publish(Event{Source: SourceWebhook, Name: "deploy", Body: "v1"})
	ev, err := h.Next(context.Background(), Filter{})
	if err != nil || ev.Body != "v1" {
		t.Fatalf("event = %+v, %v", ev, err)
	}
}

func TestHubFiltersBySourceAndName(t *testing.T) {
	h := NewHub()
	h.Publish(Event{Source: SourceServer, Name: "notifications/tools/list_changed"})
	h.Publish(Event{Source: SourceWebhook, Name: "ci", Body: "red"})
	h.Publish(Event{Source: SourceWebhook, Name: "deploy", Body: "v2"})
	ev, err := h.Next(context.Background(), Filter{Source: SourceWebhook, Name: "deploy"})
	if err != nil || ev.Body != "v2" {
		t.Fatalf("event = %+v, %v", ev, err)
	}
	if ev, _ := h.Next(context.Background(), Filter{Source: SourceWebhook}); ev.Name != "ci" {
		t.Fatalf("the ci event should still be queued, got %+v", ev)
	}
}

func TestHubBlocksUntilAnEventOrTimeout(t *testing.T) {
	h := NewHub()
	go func() {
		time.Sleep(50 * time.Millisecond)
		h.Publish(Event{Source: SourceWebhook, Name: "deploy"})
	}()
	start := time.Now()
	if _, err := h.Next(context.Background(), Filter{}); err != nil || time.Since(start) < 40*time.Millisecond {
		t.Fatalf("err %v after %s, want to block until the event", err, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := h.Next(ctx, Filter{}); err == nil {
		t.Fatal("want a timeout with no event")
	}
}

func TestHubDropsTheOldestPastItsLimit(t *testing.T) {
	h := NewHub()
	for i := range maxQueued + 5 {
		h.Publish(Event{Source: SourceWebhook, Name: "n", Body: i})
	}
	ev, _ := h.Next(context.Background(), Filter{})
	if ev.Body != 5 {
		t.Fatalf("first event body = %v, want 5 after dropping the 5 oldest", ev.Body)
	}
}

func TestWebhookPublishesTheBody(t *testing.T) {
	h := NewHub()
	ts := httptest.NewServer(Webhooks(h))
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/hook/deploy", "application/json", strings.NewReader(`{"version":"1.4.2","ok":true}`))
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("post = %v, %v", resp, err)
	}
	ev, _ := h.Next(context.Background(), Filter{Name: "deploy"})
	body, _ := ev.Body.(map[string]any)
	if ev.Source != SourceWebhook || body["version"] != "1.4.2" {
		t.Fatalf("event = %+v", ev)
	}
	if r, _ := http.Get(ts.URL + "/hook/deploy"); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", r.StatusCode)
	}
}

type upstream struct{ subscribed *[]string }

func (upstream) Tools(context.Context) ([]*sdk.Tool, error) {
	return []*sdk.Tool{{Name: "job_status", InputSchema: map[string]any{"type": "object"}}}, nil
}

func (upstream) Call(_ context.Context, name string, _ map[string]any) (*sdk.CallToolResult, error) {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: name + ": running"}}}, nil
}

func (u upstream) Subscribe(_ context.Context, uri string) error {
	if u.subscribed != nil {
		*u.subscribed = append(*u.subscribed, uri)
	}
	return nil
}

func connect(t *testing.T, h *Hub) *sdk.ClientSession {
	return connectTo(t, h, upstream{})
}

func connectTo(t *testing.T, h *Hub, up upstream) *sdk.ClientSession {
	t.Helper()
	srv, err := New(context.Background(), up, h, up.subscribed != nil)
	if err != nil {
		t.Fatal(err)
	}
	ct, st := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestWaitToolReturnsTheEventAndPassesTheRestThrough(t *testing.T) {
	h := NewHub()
	cs := connect(t, h)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("tools = %v, %v; want job_status and wait_for_event", tools, err)
	}
	if res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "job_status"}); err != nil || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "running") {
		t.Fatalf("passthrough = %v, %v", res, err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		h.Publish(Event{Source: SourceWebhook, Name: "deploy", Body: map[string]any{"version": "1.4.2"}})
	}()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "wait_for_event", Arguments: map[string]any{"name": "deploy", "timeout_seconds": 5}})
	if err != nil || res.IsError {
		t.Fatalf("wait = %+v, %v", res, err)
	}
	var ev Event
	raw, _ := json.Marshal(res.StructuredContent)
	if json.Unmarshal(raw, &ev) != nil || ev.Name != "deploy" || !strings.Contains(string(raw), "1.4.2") {
		t.Fatalf("wait result = %s", raw)
	}
}

func TestWaitToolTimesOutAsAnErrorResult(t *testing.T) {
	cs := connect(t, NewHub())
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "wait_for_event", Arguments: map[string]any{"timeout_seconds": 1}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "no event") {
		t.Fatalf("result = %+v, %v; want a 'no event' error result", res, err)
	}
}

func TestWaitForAResourceSubscribesAndWakesOnlyForIt(t *testing.T) {
	h := NewHub()
	var subscribed []string
	cs := connectTo(t, h, upstream{subscribed: &subscribed})
	go func() {
		time.Sleep(50 * time.Millisecond)
		h.Publish(Event{Source: SourceServer, Name: ResourceUpdated, Body: &sdk.ResourceUpdatedNotificationParams{URI: "job://7"}})
		h.Publish(Event{Source: SourceServer, Name: ResourceUpdated, Body: &sdk.ResourceUpdatedNotificationParams{URI: "job://42"}})
	}()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "wait_for_event", Arguments: map[string]any{"resource_uri": "job://42", "timeout_seconds": 5}})
	if err != nil || res.IsError {
		t.Fatalf("wait = %+v, %v", res, err)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(raw), "job://42") || strings.Join(subscribed, ",") != "job://42" {
		t.Fatalf("result %s, subscribed %v; want the job://42 update after subscribing to it", raw, subscribed)
	}
}

func waitSchema(t *testing.T, cs *sdk.ClientSession) string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range res.Tools {
		if tl.Name == "wait_for_event" {
			raw, _ := json.Marshal(tl.InputSchema)
			return string(raw)
		}
	}
	t.Fatal("no wait_for_event tool")
	return ""
}

func TestResourceURIIsOfferedOnlyWhenTheServerCanSubscribe(t *testing.T) {
	if s := waitSchema(t, connect(t, NewHub())); strings.Contains(s, "resource_uri") {
		t.Fatalf("schema offers resource_uri on a server without subscriptions: %s", s)
	}
	var subscribed []string
	if s := waitSchema(t, connectTo(t, NewHub(), upstream{subscribed: &subscribed})); !strings.Contains(s, "resource_uri") {
		t.Fatalf("schema should offer resource_uri: %s", s)
	}
}

func TestTimeoutNamesTheEventsThatDidArrive(t *testing.T) {
	h := NewHub()
	h.Publish(Event{Source: SourceWebhook, Name: "deploy"})
	cs := connect(t, h)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "wait_for_event", Arguments: map[string]any{"name": "build", "timeout_seconds": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if text := res.Content[0].(*sdk.TextContent).Text; !res.IsError || !strings.Contains(text, "deploy") || !strings.Contains(text, "waiting") {
		t.Fatalf("result %q, want a timeout that names the waiting deploy event", text)
	}
}

func TestNamesMatchByWholeWords(t *testing.T) {
	for asked, want := range map[string]bool{
		"deploy": true, "Deploy": true, "deploy_webhook": true, "deploy-hook": true, "deploy event": true,
		"d": false, "deploy-staging": false, "redeploy": false, "": false,
	} {
		if got := sameName(asked, "deploy"); got != want {
			t.Errorf("sameName(%q, deploy) = %v, want %v", asked, got, want)
		}
	}
	if sameName("deploy", "deploy-staging") {
		t.Error("a wait for deploy must not wake on deploy-staging")
	}
}

func TestAFloodOfOtherNamesKeepsTheAwaitedEvent(t *testing.T) {
	h := NewHub()
	h.Publish(Event{Source: SourceWebhook, Name: "want", Body: "yes"})
	for i := range maxQueued + 10 {
		h.Publish(Event{Source: SourceWebhook, Name: "noise", Body: i})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if ev, err := h.Next(ctx, Filter{Name: "want"}); err != nil || ev.Body != "yes" {
		t.Fatalf("event %+v, %v; the awaited event was evicted", ev, err)
	}
}

func TestWebhookSecret(t *testing.T) {
	h := NewHub()
	ts := httptest.NewServer(WebhooksWithSecret(h, "s3cret"))
	defer ts.Close()
	post := func(auth string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/hook/deploy", strings.NewReader("{}"))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	if c := post(""); c != http.StatusUnauthorized {
		t.Fatalf("no secret: %d, want 401", c)
	}
	if c := post("Bearer wrong"); c != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %d, want 401", c)
	}
	if c := post("Bearer s3cret"); c != http.StatusAccepted {
		t.Fatalf("right secret: %d, want 202", c)
	}
	if names := h.Names(); len(names) != 1 {
		t.Fatalf("only the authorized post should publish, got %v", names)
	}
}

func TestOversizedWebhookIsRefused(t *testing.T) {
	h := NewHub()
	ts := httptest.NewServer(Webhooks(h))
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/hook/big", "text/plain", strings.NewReader(strings.Repeat("x", maxBodyBytes+1)))
	if err != nil || resp.StatusCode != http.StatusRequestEntityTooLarge || len(h.Names()) != 0 {
		t.Fatalf("status %v, err %v, queued %v; want 413 and nothing published", resp.StatusCode, err, h.Names())
	}
}

func TestAPendingWaitEndsWhenTheServerStops(t *testing.T) {
	life, stop := context.WithCancel(context.Background())
	srv, err := New(life, upstream{}, NewHub(), false)
	if err != nil {
		t.Fatal(err)
	}
	ct, st := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	done := make(chan struct{})
	go func() {
		_, _ = cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "wait_for_event", Arguments: map[string]any{"timeout_seconds": 60}})
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the wait outlived the server")
	}
}
