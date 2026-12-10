package cli

import "testing"

func TestParseWaitArgs(t *testing.T) {
	a, err := parseWaitArgs([]string{"uvx", "server-x", "--webhook", ":9001", "-H", "K: v"})
	if err != nil {
		t.Fatal(err)
	}
	if a.target != "uvx server-x" || a.webhook != "127.0.0.1:9001" || a.conn.Headers["K"] != "v" {
		t.Fatalf("parsed %+v", a)
	}
	if d, _ := parseWaitArgs([]string{"x"}); d.webhook != defaultWebhook {
		t.Fatalf("default webhook = %q", d.webhook)
	}
	if s, err := parseWaitArgs([]string{"x", "--webhook", "0.0.0.0:9001", "--webhook-secret", "k"}); err != nil || s.secret != "k" {
		t.Fatalf("an exposed webhook with a secret should parse, got %+v, %v", s, err)
	}
	t.Setenv("MCTOP_WEBHOOK_SECRET", "")
	for _, bad := range [][]string{{}, {"x", "--webhook"}, {"x", "--config", "g.yaml"}, {"x", "--webhook", "0.0.0.0:9001"}} {
		if _, err := parseWaitArgs(bad); err == nil {
			t.Errorf("%v should be refused", bad)
		}
	}
}
