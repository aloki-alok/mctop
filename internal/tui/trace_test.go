package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
)

func TestTraceWrapsLongLinesInsteadOfCuttingThem(t *testing.T) {
	long := strings.Repeat("validating arguments ", 20)
	frames := []mcpclient.Frame{{Dir: mcpclient.Received, Data: `{"jsonrpc":"2.0","id":6,"result":{"text":"` + long + `END"}}`, At: time.Unix(0, 0)}}
	out := stripANSI(renderFrames(frames, 60))
	for _, ln := range strings.Split(out, "\n") {
		if w := len([]rune(ln)); w > 60 {
			t.Fatalf("trace line is %d wide, want at most 60: %q", w, ln)
		}
	}
	if !strings.Contains(strings.ReplaceAll(out, "\n", ""), "END") {
		t.Fatalf("the end of a long line was cut off:\n%s", out)
	}
}
