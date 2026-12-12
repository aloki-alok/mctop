package mcpclient

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRenderResourceTextAndBlob(t *testing.T) {
	out := RenderResource(&sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{
		{Text: "hello"},
		{Blob: []byte{1, 2, 3}, MIMEType: "image/png"},
	}})
	if !strings.Contains(out, "hello") {
		t.Errorf("missing text content: %q", out)
	}
	if !strings.Contains(out, "3 bytes of image/png") {
		t.Errorf("blob not summarized: %q", out)
	}
}

func TestRenderResultPrefersStructure(t *testing.T) {
	jsonText := `{"records":[{"id":1}]}`
	if got := RenderResult(&sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: jsonText}}}); got != jsonText {
		t.Errorf("json text block = %q, want %q", got, jsonText)
	}

	fenced := "```json\n{\"a\":1}\n```"
	if got := RenderResult(&sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: fenced}}}); got != `{"a":1}` {
		t.Errorf("fenced json = %q, want %q", got, `{"a":1}`)
	}

	res := &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: "Here are your results."}},
		StructuredContent: map[string]any{"total": 2},
	}
	if got := RenderResult(res); got != `{"total":2}` {
		t.Errorf("structured fallback = %q, want %q", got, `{"total":2}`)
	}

	prose := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "all good"}}}
	if got := RenderResult(prose); got != "all good" {
		t.Errorf("prose = %q, want %q", got, "all good")
	}
}

func TestUnwrapJSON(t *testing.T) {
	cases := map[string]string{
		"```json\n{\"a\":1}\n```": `{"a":1}`,
		"```\n[1,2]\n```":         `[1,2]`,
		"  {\"a\":1}  ":           `{"a":1}`,
		"plain text":              "plain text",
	}
	for in, want := range cases {
		if got := unwrapJSON(in); got != want {
			t.Errorf("unwrapJSON(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderPromptRolesAndText(t *testing.T) {
	out := RenderPrompt(&sdk.GetPromptResult{Messages: []*sdk.PromptMessage{
		{Role: "user", Content: &sdk.TextContent{Text: "summarize this"}},
	}})
	if !strings.Contains(out, "## user") || !strings.Contains(out, "summarize this") {
		t.Errorf("prompt not rendered: %q", out)
	}
}

func TestRenderContentSummarizesBinaryAndLinks(t *testing.T) {
	img := make([]byte, 2800)
	out := RenderContent([]sdk.Content{
		&sdk.TextContent{Text: "here you go"},
		&sdk.ImageContent{MIMEType: "image/png", Data: img},
		&sdk.AudioContent{MIMEType: "audio/wav", Data: []byte{1, 2, 3}},
		&sdk.ResourceLink{URI: "demo://text/2", Name: "Text Resource 2", MIMEType: "text/plain"},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "demo://text/1", MIMEType: "text/plain", Text: "Resource 1 body"}},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "demo://blob/1", MIMEType: "application/octet-stream", Blob: []byte{9, 9}}},
	})
	for _, want := range []string{
		"here you go",
		"[image image/png, 2.7 KB]",
		"[audio audio/wav, 3 bytes]",
		"link: Text Resource 2 <demo://text/2> text/plain",
		"Resource 1 body",
		"[resource demo://blob/1, 2 bytes of application/octet-stream]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, `"data"`) || len(out) > 400 {
		t.Errorf("binary data leaked into the text (%d chars):\n%s", len(out), out)
	}
}
