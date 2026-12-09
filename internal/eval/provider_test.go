package eval

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func fakeAPI(t *testing.T, path, reply string, got *map[string]any, header *http.Header) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.Error(w, "wrong path "+r.URL.Path, http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, got); err != nil {
			t.Errorf("request is not JSON: %v", err)
		}
		*header = r.Header.Clone()
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

var history = []Message{
	{Role: RoleUser, Text: "What is 2 + 40?"},
	{Role: RoleAssistant, Calls: []ToolCall{{ID: "c1", Name: "math_add", Args: map[string]any{"a": 2.0, "b": 40.0}}}},
	{Role: RoleTool, CallID: "c1", Text: "42"},
}

var addDef = []ToolDef{{Name: "math_add", Description: "Add.", Schema: map[string]any{"type": "object"}}}

func TestOpenAIRoundTrip(t *testing.T) {
	var req map[string]any
	var hdr http.Header
	url := fakeAPI(t, "/v1/chat/completions", `{
		"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"c2","type":"function","function":{"name":"math_add","arguments":"{\"a\":1,\"b\":2}"}}]}}],
		"usage":{"prompt_tokens":50,"completion_tokens":7}}`, &req, &hdr)

	m := &OpenAI{BaseURL: url + "/v1", Key: "sk-test", Model: "gpt-test"}
	turn, err := m.Next(context.Background(), history, addDef)
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Get("Authorization") != "Bearer sk-test" || req["model"] != "gpt-test" {
		t.Fatalf("auth %q model %v", hdr.Get("Authorization"), req["model"])
	}
	msgs := req["messages"].([]any)
	call := msgs[1].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]any)
	if call["name"] != "math_add" || call["arguments"] != `{"a":2,"b":40}` {
		t.Fatalf("assistant tool call sent as %v", call)
	}
	if msgs[2].(map[string]any)["tool_call_id"] != "c1" || msgs[2].(map[string]any)["role"] != "tool" {
		t.Fatalf("tool result sent as %v", msgs[2])
	}
	if len(turn.Calls) != 1 || turn.Calls[0].ID != "c2" || turn.Calls[0].Args["b"] != 2.0 {
		t.Fatalf("parsed calls %+v", turn.Calls)
	}
	if turn.Usage != (Usage{InputTokens: 50, OutputTokens: 7}) {
		t.Fatalf("usage %+v", turn.Usage)
	}
}

func TestAnthropicRoundTrip(t *testing.T) {
	var req map[string]any
	var hdr http.Header
	url := fakeAPI(t, "/v1/messages", `{
		"content":[{"type":"text","text":"Adding."},{"type":"tool_use","id":"t2","name":"math_add","input":{}}],
		"usage":{"input_tokens":60,"output_tokens":9}}`, &req, &hdr)

	m := &Anthropic{BaseURL: url, Key: "ak-test", Model: "claude-test"}
	turn, err := m.Next(context.Background(), history, addDef)
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Get("x-api-key") != "ak-test" || hdr.Get("anthropic-version") == "" {
		t.Fatalf("headers %v", hdr)
	}
	msgs := req["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %v, want user, assistant, user", msgs)
	}
	use := msgs[1].(map[string]any)["content"].([]any)[0].(map[string]any)
	if use["type"] != "tool_use" || use["id"] != "c1" || use["input"].(map[string]any)["a"] != 2.0 {
		t.Fatalf("tool_use sent as %v", use)
	}
	result := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "c1" || result["content"] != "42" {
		t.Fatalf("tool_result sent as %v", result)
	}
	if turn.Text != "Adding." || len(turn.Calls) != 1 || turn.Calls[0].ID != "t2" || turn.Calls[0].Args == nil {
		t.Fatalf("parsed turn %+v", turn)
	}
	if turn.Usage != (Usage{InputTokens: 60, OutputTokens: 9}) {
		t.Fatalf("usage %+v", turn.Usage)
	}
}

func TestAnthropicSendsEmptyInputForANoArgumentCall(t *testing.T) {
	msgs := toAnthropic([]Message{{Role: RoleAssistant, Calls: []ToolCall{{ID: "c", Name: "ping"}}}})
	data, _ := json.Marshal(msgs)
	if string(data) != `[{"role":"assistant","content":[{"type":"tool_use","id":"c","name":"ping","input":{}}]}]` {
		t.Fatalf("got %s", data)
	}
}

func TestOpenAINullArgumentsBecomeAnEmptyObject(t *testing.T) {
	var req map[string]any
	var hdr http.Header
	url := fakeAPI(t, "/chat/completions", `{"choices":[{"message":{"tool_calls":[{"id":"c","type":"function","function":{"name":"ping","arguments":"null"}}]}}]}`, &req, &hdr)
	turn, err := (&OpenAI{BaseURL: url, Model: "m"}).Next(context.Background(), history[:1], nil)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Calls[0].Args == nil {
		t.Fatal("args are nil, want an empty object so the MCP call sends {}")
	}
}
