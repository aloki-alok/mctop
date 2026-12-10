package cli

import "testing"

func TestParseGuardArgs(t *testing.T) {
	a, err := parseGuardArgs([]string{"npx", "-y", "server-x", "--config", "g.yaml", "--http", ":8800", "-H", "X-Key: k"})
	if err != nil {
		t.Fatal(err)
	}
	if a.target != "npx -y server-x" || a.config != "g.yaml" || a.http != "127.0.0.1:8800" || a.conn.Headers["X-Key"] != "k" {
		t.Fatalf("parsed %+v", a)
	}
	if _, err := parseGuardArgs([]string{"--config", "g.yaml"}); err == nil {
		t.Fatal("a missing target should be refused")
	}
}
