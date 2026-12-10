package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

var unsafeFileChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func SaveTranscript(dir string, run Run) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s-%d.json", unsafeFileChars.ReplaceAllString(run.Task, "_"), unsafeFileChars.ReplaceAllString(run.Model, "_"), run.Index+1)
	if run.Fault != "" {
		name = fmt.Sprintf("%s-%s-%s-%d.json", unsafeFileChars.ReplaceAllString(run.Task, "_"), unsafeFileChars.ReplaceAllString(run.Model, "_"), run.Fault, run.Index+1)
	}
	path := filepath.Join(dir, name)
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}
