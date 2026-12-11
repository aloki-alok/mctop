package cli

import "testing"

func TestParseLintArgs(t *testing.T) {
	a, err := parseLintArgs([]string{"uvx", "srv", "--min-score", "80", "--report", "json", "--sse"})
	if err != nil {
		t.Fatal(err)
	}
	if a.target != "uvx srv" || a.minScore != 80 || !a.json || !a.conn.SSE {
		t.Fatalf("parsed %+v", a)
	}
	for _, bad := range [][]string{
		{},
		{"srv", "--min-score"},
		{"srv", "--min-score", "101"},
		{"srv", "--min-score", "x"},
		{"srv", "--report", "yaml"},
	} {
		if _, err := parseLintArgs(bad); err == nil {
			t.Errorf("parseLintArgs(%q) should fail", bad)
		}
	}
}

func TestParseClientsArgs(t *testing.T) {
	a, err := parseClientsArgs([]string{"uvx", "srv", "--report", "json", "--sse"})
	if err != nil {
		t.Fatal(err)
	}
	if a.target != "uvx srv" || !a.json || !a.conn.SSE {
		t.Fatalf("parsed %+v", a)
	}
	for _, bad := range [][]string{{}, {"srv", "--report"}, {"srv", "--report", "yaml"}} {
		if _, err := parseClientsArgs(bad); err == nil {
			t.Errorf("parseClientsArgs(%q) should fail", bad)
		}
	}
}
