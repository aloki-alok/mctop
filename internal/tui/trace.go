package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/aloki-alok/mctop/mcpclient"
)

func (m model) traceBody() string {
	return renderFrames(m.client.Trace(), m.width)
}

func renderFrames(frames []mcpclient.Frame, width int) string {
	if len(frames) == 0 {
		return lipgloss.NewStyle().Padding(1, 3).Render(dim.Render("No protocol frames yet. Run a call, then reopen this view."))
	}
	inner := width - 6
	var b strings.Builder
	for i, f := range frames {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(traceLine(f) + "\n")
		body := f.Data
		if pretty, ok := indentJSON(f.Data); ok {
			body = pretty
		}
		b.WriteString(dim.Render(wrapPlain(indent(body), inner)) + "\n")
	}
	return lipgloss.NewStyle().Padding(1, 3).Render(strings.TrimRight(b.String(), "\n"))
}

func traceLine(f mcpclient.Frame) string {
	arrow, label, style := "→", "sent", accent
	switch f.Dir {
	case mcpclient.Received:
		arrow, label, style = "←", "received", good
	case mcpclient.Failed:
		arrow, label, style = "×", "error", bad
	}
	head := style.Render(arrow + " " + label)
	if s := frameSummary(f.Data); s != "" {
		head += dim.Render("  " + s)
	}
	return head + dim.Render("  "+f.At.Format("15:04:05.000"))
}

func frameSummary(data string) string {
	var msg struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
		Error  json.RawMessage `json:"error"`
	}
	if json.Unmarshal([]byte(data), &msg) != nil {
		return ""
	}
	switch {
	case msg.Method != "":
		return msg.Method
	case msg.Error != nil:
		return "error response"
	case len(msg.ID) > 0:
		return "response"
	}
	return ""
}

func (m model) viewTrace() string {
	right := dim.Render(fmt.Sprintf("%d frames", len(m.client.Trace())))
	if m.traceVP.TotalLineCount() > m.traceVP.Height {
		right += dim.Render(fmt.Sprintf("  ·  %d%%", int(m.traceVP.ScrollPercent()*100)))
	}
	footer := m.rule() + "\n" + keyHints("↑↓", "scroll", "esc", "close")
	return m.layout(m.header("trace", right), m.traceVP.View(), footer)
}
