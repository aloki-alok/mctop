package cli

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aloki-alok/mctop/internal/ui"
)

func TestListRowsAlignToTheLongestName(t *testing.T) {
	rows := [][2]string{
		{"echo", "Echoes back the input string"},
		{"trigger-long-running-operation", "Toggles simulated logging on or off."},
	}
	lines := listRows(ui.Style{}, rows, 0)
	col := strings.Index(lines[0], "Echoes")
	if got := strings.Index(lines[1], "Toggles"); got != col {
		t.Fatalf("descriptions start at %d and %d, want one column:\n%s", col, got, strings.Join(lines, "\n"))
	}
	if strings.Contains(lines[1], "operationToggles") {
		t.Fatalf("name ran into its description: %q", lines[1])
	}
}

func TestVeryLongNamesPutTheDescriptionBelow(t *testing.T) {
	long := "demo://resource/static/document/architecture.md"
	lines := listRows(ui.Style{}, [][2]string{{"echo", "short"}, {long, "Static document"}}, 0)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, long+"\n") || !strings.Contains(joined, "Static document") {
		t.Fatalf("a long name should sit on its own line:\n%s", joined)
	}
	if len(lines) != 3 || lines[1] != "  "+long {
		t.Fatalf("want the long name alone on line 2:\n%s", joined)
	}
	if col, under := strings.Index(lines[0], "short"), strings.Index(lines[2], "Static document"); col != under || col != 8 {
		t.Fatalf("descriptions at %d and %d, want both at 8 (the short name's column):\n%s", col, under, joined)
	}
}

func TestDescriptionsFitTheTerminal(t *testing.T) {
	lines := listRows(ui.Style{}, [][2]string{{"gzip-file-as-resource", strings.Repeat("Compresses a single file. ", 10)}}, 80)
	for _, ln := range lines {
		if n := utf8.RuneCountInString(ln); n > 80 {
			t.Fatalf("line is %d wide, want at most 80: %q", n, ln)
		}
	}
	if !strings.HasSuffix(lines[0], "…") {
		t.Fatalf("a cut description should end with …: %q", lines[0])
	}
}
