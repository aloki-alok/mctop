package eval

import (
	"fmt"
	"math"
)

const (
	badgeGreen  = "#3fb950"
	badgeYellow = "#d29922"
	badgeRed    = "#f85149"
	badgeGrey   = "#555"

	greenFrom  = 0.8
	yellowFrom = 0.5
)

func Badge(runs []Run) string {
	passes, total := 0, 0
	for _, r := range runs {
		if r.Fault != "" || r.Mode != ModeTools {
			continue
		}
		total++
		if r.Pass {
			passes++
		}
	}
	value, color := "no runs", badgeGrey
	if total > 0 {
		rate := float64(passes) / float64(total)
		value = fmt.Sprintf("%.0f%%", math.Round(rate*100))
		switch {
		case rate >= greenFrom:
			color = badgeGreen
		case rate >= yellowFrom:
			color = badgeYellow
		default:
			color = badgeRed
		}
	}
	const label = "agent-ready"
	lw, vw := textWidth(label), textWidth(value)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s"><title>%s: %s of %d runs passed (mctop eval)</title><rect width="%d" height="20" fill="%s"/><rect x="%d" width="%d" height="20" fill="%s"/><g fill="#fff" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11" text-anchor="middle"><text x="%d" y="14">%s</text><text x="%d" y="14">%s</text></g></svg>`+"\n",
		lw+vw, label, value, label, value, total, lw, badgeGrey, lw, vw, color, lw/2, label, lw+vw/2, value)
}

func textWidth(s string) int {
	const charWidth, padding = 7, 12
	return len(s)*charWidth + padding
}
