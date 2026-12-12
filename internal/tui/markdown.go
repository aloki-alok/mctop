package tui

import (
	"mime"
	"strings"

	"github.com/charmbracelet/glamour"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var formatByMIME = map[string]string{
	"":                       "markdown",
	"text/markdown":          "markdown",
	"text/html":              "html",
	"text/javascript":        "javascript",
	"application/javascript": "javascript",
	"text/css":               "css",
	"text/xml":               "xml",
	"application/xml":        "xml",
	"text/yaml":              "yaml",
	"application/yaml":       "yaml",
	"application/x-yaml":     "yaml",
}

func resourceFormat(r *sdk.ReadResourceResult) string {
	format := ""
	for i, c := range r.Contents {
		base, _, err := mime.ParseMediaType(c.MIMEType)
		if err != nil {
			base = c.MIMEType
		}
		f := formatByMIME[base]
		if i > 0 && f != format {
			return ""
		}
		format = f
	}
	return format
}

func renderDoc(src, format string, width int) string {
	if format == "markdown" {
		return renderMarkdown(src, width)
	}
	return renderCode(src, format, width)
}

func renderCode(src, lang string, width int) string {
	fence := "```"
	for strings.Contains(src, fence) {
		fence += "`"
	}
	out := renderMarkdown(fence+lang+"\n"+src+"\n"+fence, width)
	return wrapPlain(out, width)
}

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
