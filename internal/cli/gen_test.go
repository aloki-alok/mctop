package cli

import (
	"testing"
	"time"

	"github.com/aloki-alok/mctop/internal/gen/server"
)

func TestParseGenArgs(t *testing.T) {
	a, err := parseGenArgs([]string{"api.yaml", "--shape", "task", "-H", "Authorization: Bearer x", "--read-only", "--tag", "pets", "--timeout", "5s"})
	if err != nil {
		t.Fatal(err)
	}
	if a.spec != "api.yaml" || a.shape != server.ShapeTask || a.headers["Authorization"] != "Bearer x" || !a.readOnly || a.filter.Tags[0] != "pets" || a.timeout != 5*time.Second {
		t.Fatalf("parsed %+v", a)
	}
	if d, _ := parseGenArgs([]string{"api.yaml"}); d.shape != server.ShapeEndpoint {
		t.Fatalf("default shape = %q, want endpoint", d.shape)
	}
	for _, bad := range [][]string{{}, {"api.yaml", "--shape", "blob"}, {"api.yaml", "--frobnicate"}, {"a.yaml", "b.yaml"}} {
		if _, err := parseGenArgs(bad); err == nil {
			t.Errorf("%v should be refused", bad)
		}
	}
}

func TestGenRefusesSSEAndBindsLocalhost(t *testing.T) {
	if _, err := parseGenArgs([]string{"api.yaml", "--sse"}); err == nil {
		t.Fatal("--sse means nothing to gen and should be refused")
	}
	a, err := parseGenArgs([]string{"api.yaml", "--http", ":8811"})
	if err != nil || a.http != "127.0.0.1:8811" {
		t.Fatalf("http = %q, %v; want a bare port bound to localhost", a.http, err)
	}
	if b, _ := parseGenArgs([]string{"api.yaml", "--http", "0.0.0.0:8811"}); b.http != "0.0.0.0:8811" {
		t.Fatalf("an explicit host should stay, got %q", b.http)
	}
}
