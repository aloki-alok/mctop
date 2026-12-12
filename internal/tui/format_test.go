package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/viewport"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const appHTML = `<!doctype html>
<html>
  <body>
    <button>Reload</button>
    <script>
      let nextId = 1;
      function send(msg) {
        window.parent.postMessage(msg, "*");
      }
    </script>
  </body>
</html>`

func resultModel(output, format string) model {
	m := model{screen: result, width: 100, height: 40}
	m.vp = viewport.New(100, 30)
	m.output, m.format = output, format
	return m
}

func TestResourceFormatFromMIME(t *testing.T) {
	cases := map[string]string{
		"text/html;profile=mcp-app": "html",
		"text/html":                 "html",
		"text/markdown":             "markdown",
		"":                          "markdown",
		"text/plain":                "",
		"application/javascript":    "javascript",
		"text/css":                  "css",
		"application/xml":           "xml",
		"application/yaml":          "yaml",
		"image/png":                 "",
	}
	for mime, want := range cases {
		res := &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: "x", MIMEType: mime, Text: "a"}}}
		if got := resourceFormat(res); got != want {
			t.Errorf("resourceFormat(%q) = %q, want %q", mime, got, want)
		}
	}
	mixed := &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{
		{URI: "a", MIMEType: "text/html", Text: "x"},
		{URI: "b", MIMEType: "text/css", Text: "y"},
	}}
	if got := resourceFormat(mixed); got != "" {
		t.Errorf("mixed MIME types should render plain, got %q", got)
	}
}

func TestHTMLResourceKeepsTagsAndLines(t *testing.T) {
	out := stripANSI(resultModel(appHTML, "html").renderOutput())
	for _, want := range []string{"<!doctype html>", "<button>Reload</button>", "<script>", "let nextId = 1;", `window.parent.postMessage(msg, "*");`} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML lost %q:\n%s", want, out)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < strings.Count(appHTML, "\n")+1 {
		t.Errorf("rendered HTML merged lines: %d lines, want at least %d:\n%s", len(lines), strings.Count(appHTML, "\n")+1, out)
	}
	blank := 0
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			blank++
		}
	}
	if blank > 2 {
		t.Errorf("rendered HTML has %d blank lines, want at most 2:\n%s", blank, out)
	}
}

func TestPlainTextKeepsLineBreaks(t *testing.T) {
	out := stripANSI(resultModel("line one\nline two\nline three", "").renderOutput())
	if !strings.Contains(out, "line one\n") || !strings.Contains(out, "line two\n") {
		t.Errorf("plain text lost its line breaks:\n%s", out)
	}
}

func TestMarkdownStillRenders(t *testing.T) {
	src := "# Title\n\nsome **bold** text"
	if got, want := resultModel(src, "markdown").renderOutput(), renderMarkdown(src, 96); got != want {
		t.Errorf("markdown resources should go through the markdown renderer:\ngot  %q\nwant %q", got, want)
	}
	if strings.Contains(stripANSI(resultModel(src, "markdown").renderOutput()), "```") {
		t.Error("markdown was rendered as a code block")
	}
}

func TestRawToggleShowsSourceForCode(t *testing.T) {
	m := resultModel(appHTML, "html")
	m.jsonView = true
	if out := m.renderOutput(); !strings.Contains(out, "<button>Reload</button>") || strings.Contains(out, "\x1b[") {
		t.Errorf("raw view should be the plain source:\n%s", out)
	}
}
