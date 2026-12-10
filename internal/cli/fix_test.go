package cli

import "testing"

func TestParseFixArgs(t *testing.T) {
	a, err := parseFixArgs([]string{"t.yaml", "--model", "openai:a", "--runs", "6", "--out", "p.json"})
	if err != nil || a.path != "t.yaml" || a.model != "openai:a" || a.proposer != "openai:a" || a.runs != 6 || a.out != "p.json" {
		t.Fatalf("got %+v, %v", a, err)
	}
	if a, _ := parseFixArgs([]string{"t.yaml", "-m", "openai:a", "--proposer", "anthropic:b"}); a.proposer != "anthropic:b" {
		t.Fatalf("proposer = %q", a.proposer)
	}
	if a, _ := parseFixArgs([]string{"t.yaml", "-m", "openai:a", "--patch", "p.json"}); a.patchFile != "p.json" {
		t.Fatalf("patch file = %q", a.patchFile)
	}
	for _, bad := range [][]string{{}, {"t.yaml"}, {"t.yaml", "-m", "openai:a", "--runs", "0"}, {"t.yaml", "-m", "openai:a", "--model", "openai:b"}, {"t.yaml", "-m", "openai:a", "--patch", "p.json", "--proposer", "openai:b"}} {
		if _, err := parseFixArgs(bad); err == nil {
			t.Errorf("%v should be refused", bad)
		}
	}
}
