package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var unsafeFileChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func SaveTranscript(dir string, run Run) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	parts := []string{unsafeFileChars.ReplaceAllString(run.Task, "_"), unsafeFileChars.ReplaceAllString(run.Model, "_")}
	if run.Mode != ModeTools {
		parts = append(parts, string(run.Mode))
	}
	if run.Fault != "" {
		parts = append(parts, string(run.Fault))
	}
	name := fmt.Sprintf("%s-%d.json", strings.Join(parts, "-"), run.Index+1)
	path := filepath.Join(dir, name)
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}
