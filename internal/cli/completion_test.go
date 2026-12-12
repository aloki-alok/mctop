package cli

import (
	"io"
	"os"
	"strings"
	"testing"
)

func runCompletion(t *testing.T, args ...string) (string, int) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := Completion(args)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = old
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func TestCompletionScriptsContainSubcommands(t *testing.T) {
	markers := map[string]string{
		"bash": "complete -F _mctop mctop",
		"zsh":  "#compdef mctop",
		"fish": "complete -c mctop",
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		script, code := runCompletion(t, shell)
		if code != 0 {
			t.Fatalf("%s: exit %d, want 0", shell, code)
		}
		if !strings.Contains(script, markers[shell]) {
			t.Errorf("%s: script does not contain %q:\n%s", shell, markers[shell], script)
		}
		for _, c := range commands {
			if !strings.Contains(script, c.name) {
				t.Errorf("%s: script does not contain command %q:\n%s", shell, c.name, script)
			}
		}
	}
}

func TestCompletionUnknownShell(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"powershell"},
		{"bash", "extra"},
	} {
		if _, code := runCompletion(t, args...); code != 2 {
			t.Errorf("Completion(%q): exit %d, want 2", strings.Join(args, " "), code)
		}
	}
}

func TestCompletionQuotesDescriptionsWithApostrophes(t *testing.T) {
	zsh, _ := completionScript("zsh")
	if want := `'help:show every command, or one command'\''s flags and examples'`; !strings.Contains(zsh, want) {
		t.Errorf("zsh entry for help not quoted; want %s in:\n%s", want, zsh)
	}
	fish, _ := completionScript("fish")
	if want := `-d 'show every command, or one command\'s flags and examples'`; !strings.Contains(fish, want) {
		t.Errorf("fish entry for help not quoted; want %s in:\n%s", want, fish)
	}
}
