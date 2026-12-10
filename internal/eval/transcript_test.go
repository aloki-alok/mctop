package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveTranscriptWritesTheRunAsJSON(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "runs")
	run := Run{Task: "add then echo", Model: "openai:qwen2.5/0.5b", Index: 2, Failure: &Failure{Kind: GaveUp, Step: 1, Detail: "d"},
		Transcript: []Message{{Role: RoleUser, Text: "hi"}}}
	path, err := SaveTranscript(dir, run)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir || filepath.Base(path) != "add_then_echo-openai_qwen2.5_0.5b-3.json" {
		t.Fatalf("path = %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var back Run
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Failure.Kind != GaveUp || len(back.Transcript) != 1 || back.Transcript[0].Text != "hi" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestTranscriptsOfEachModeAndFaultDoNotCollide(t *testing.T) {
	dir := t.TempDir()
	seen := map[string]bool{}
	for _, r := range []Run{{Task: "a", Model: "m"}, {Task: "a", Model: "m", Mode: ModeCode}, {Task: "a", Model: "m", Fault: FaultTimeout}, {Task: "a", Model: "m", Mode: ModeCode, Fault: FaultTimeout}} {
		path, err := SaveTranscript(dir, r)
		if err != nil || seen[path] {
			t.Fatalf("%+v saved to %q (%v), which another run already used", r, path, err)
		}
		seen[path] = true
	}
}
