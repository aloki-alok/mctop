package tui

import (
	"strings"

	"github.com/charmbracelet/glamour"
)

func renderMarkdown(src string, width int) string {
	if width < 1 {
		width = 80
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithAutoStyle(),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return wrapPlain(src, width)
	}
	out, err := r.Render(src)
	if err != nil {
		return wrapPlain(src, width)
	}
	return strings.Trim(out, "\n")
}
