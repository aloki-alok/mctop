package clients

const checked = "2026-12-11"

const (
	claudeCodeDocs = "https://code.claude.com/docs/en/mcp"
	connectorDocs  = "https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp"
	messagesDocs   = "https://platform.claude.com/docs/en/agents-and-tools/mcp-connector"
	vsCodeDocs     = "https://zuplo.com/learn/mcp/compatibility/clients/vs-code.md"
	cursorDocs     = "https://zuplo.com/learn/mcp/compatibility/clients/cursor.md"
	codexDocs      = "https://learn.chatgpt.com/docs/extend/mcp?surface=cli"
	chatGPTDocs    = "https://developers.openai.com/plugins/build/mcp-server"
	geminiDocs     = "https://geminicli.com/docs/tools/mcp-server/"
	zedDocs        = "https://zed.dev/docs/ai/mcp"
	gooseDocs      = "https://goose-docs.ai/docs/getting-started/using-extensions"
)

var table = []Client{
	{Name: "Claude Code", Limits: []Limit{
		{Kind: NoToolCap, Source: claudeCodeDocs, Checked: checked},
		{Kind: NameLength, Max: 128, Source: claudeCodeDocs, Checked: checked},
		{Kind: DescriptionLength, Max: 4096, Source: claudeCodeDocs, Checked: checked},
		{Kind: InstructionsRead, Max: 4096, Source: claudeCodeDocs, Checked: checked},
		{Kind: AnyTransport, Source: claudeCodeDocs, Checked: checked},
	}},
	{Name: "claude.ai", Limits: []Limit{
		{Kind: PublicHTTPS, Source: connectorDocs, Checked: checked},
	}},
	{Name: "Messages API", Limits: []Limit{
		{Kind: PublicURL, Source: messagesDocs, Checked: checked},
	}},
	{Name: "VS Code", Limits: []Limit{
		{Kind: ToolCount, Max: 128, Source: vsCodeDocs, Checked: checked},
		{Kind: AnyTransport, Source: vsCodeDocs, Checked: checked},
	}},
	{Name: "Cursor", Note: "tool cap: 40 is often cited and 80+ reported working, neither confirmed", Limits: []Limit{
		{Kind: AnyTransport, Source: cursorDocs, Checked: checked},
	}},
	{Name: "Codex", Limits: []Limit{
		{Kind: InstructionsRead, Max: 512, Source: codexDocs, Checked: checked},
		{Kind: NoSSE, Source: codexDocs, Checked: checked},
	}},
	{Name: "ChatGPT", Limits: []Limit{
		{Kind: InstructionsRead, Max: 512, Source: chatGPTDocs, Checked: checked},
		{Kind: PublicHTTPS, Source: chatGPTDocs, Checked: checked},
		{Kind: NoSSE, Source: chatGPTDocs, Checked: checked},
	}},
	{Name: "Gemini CLI", Limits: []Limit{
		{Kind: PrefixedNameLength, Max: 63, Source: geminiDocs, Checked: checked},
		{Kind: AnyTransport, Source: geminiDocs, Checked: checked},
	}},
	{Name: "Windsurf", Note: "its 100-tool cap left the docs when Windsurf became Devin Local"},
	{Name: "Zed", Limits: []Limit{
		{Kind: NoSSE, Source: zedDocs, Checked: checked},
	}},
	{Name: "Goose", Limits: []Limit{
		{Kind: NoSSE, Source: gooseDocs, Checked: checked},
	}},
}
