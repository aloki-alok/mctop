package tui

import (
	"mime"
	"strings"
	"sync"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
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
		glamour.WithStyles(markdownStyle()),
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

var markdownStyle = sync.OnceValue(func() ansi.StyleConfig {
	dark := lipgloss.HasDarkBackground()
	s := styles.LightStyleConfig
	if dark {
		s = styles.DarkStyleConfig
	}
	pick := func(c lipgloss.AdaptiveColor) *string {
		v := c.Light
		if dark {
			v = c.Dark
		}
		return &v
	}
	no := false
	s.Document.Color = pick(colText)
	s.Heading.Color = pick(colText)
	s.Heading.Bold = &no
	s.H1.Prefix, s.H1.Suffix = "", ""
	s.H1.Color, s.H1.BackgroundColor = pick(colAccent), nil
	s.H1.Bold = &no
	for _, h := range []*ansi.StyleBlock{&s.H2, &s.H3, &s.H4, &s.H5, &s.H6} {
		h.Prefix = ""
		h.Color = pick(colSubtle)
	}
	s.H2.Color = pick(colAccent)
	s.Code.Prefix, s.Code.Suffix = "", ""
	s.Code.Color, s.Code.BackgroundColor = pick(colGood), nil
	s.Link.Color = pick(colGood)
	s.LinkText.Color = pick(colGood)
	s.BlockQuote.Color = pick(colSubtle)
	s.Item.Color = pick(colText)
	s.HorizontalRule.Color = pick(colBorder)
	return s
})
