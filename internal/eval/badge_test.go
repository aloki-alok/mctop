package eval

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestBadgeShowsThePooledPassRateAndItsColor(t *testing.T) {
	for _, c := range []struct {
		runs  []Run
		text  string
		color string
	}{
		{[]Run{{Pass: true}, {Pass: true}, {Pass: true}, {Pass: true}, {Pass: true}}, "100%", badgeGreen},
		{[]Run{{Pass: true}, {Pass: true}, {Pass: true}, {Pass: true}, {Pass: false}}, "80%", badgeGreen},
		{[]Run{{Pass: true}, {Pass: true}, {Pass: true}, {Pass: false}}, "75%", badgeYellow},
		{[]Run{{Pass: true}, {Pass: false}, {Pass: false}}, "33%", badgeRed},
	} {
		svg := Badge(c.runs)
		if err := xml.Unmarshal([]byte(svg), new(struct{})); err != nil {
			t.Fatalf("badge is not valid XML: %v\n%s", err, svg)
		}
		if !strings.Contains(svg, ">"+c.text+"<") || !strings.Contains(svg, c.color) || !strings.Contains(svg, ">agent-ready<") {
			t.Fatalf("badge for %s should show %s in %s:\n%s", c.text, c.text, c.color, svg)
		}
	}
}

func TestBadgeCountsOnlyCleanRuns(t *testing.T) {
	svg := Badge([]Run{{Pass: true}, {Pass: false, Fault: FaultTimeout}, {Pass: false, Mode: ModeCode}})
	if !strings.Contains(svg, ">100%<") {
		t.Fatalf("chaos and code-mode runs should not count toward the badge:\n%s", svg)
	}
}
