package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aloki-alok/mctop/internal/config"
	"github.com/aloki-alok/mctop/mcpclient"
)

const chromeHeight = 4

type section int

const (
	secTools section = iota
	secResources
	secPrompts
)

func (s section) String() string {
	return [...]string{"tools", "resources", "prompts"}[s]
}

type screen int

const (
	browse screen = iota
	form
	result
)

var (
	colText    = lipgloss.AdaptiveColor{Light: "#1d3f7c", Dark: "#e6eaf2"}
	colSubtle  = lipgloss.AdaptiveColor{Light: "#425e91", Dark: "#9aa6c0"}
	colMuted   = lipgloss.AdaptiveColor{Light: "#5f749c", Dark: "#7c88a5"}
	colAccent  = lipgloss.AdaptiveColor{Light: "#a8470f", Dark: "#df6a22"}
	colGood    = lipgloss.AdaptiveColor{Light: "#2f63c0", Dark: "#9cb7ec"}
	colBad     = lipgloss.AdaptiveColor{Light: "#a8470f", Dark: "#f0874a"}
	colWarn    = lipgloss.AdaptiveColor{Light: "#8a5a12", Dark: "#f2b27a"}
	colOverlay = lipgloss.AdaptiveColor{Light: "#dde3ee", Dark: "#1d2b4d"}
	colBorder  = lipgloss.AdaptiveColor{Light: "#c3cbda", Dark: "#2c3753"}

	accent = lipgloss.NewStyle().Foreground(colAccent)
	fg     = lipgloss.NewStyle().Foreground(colText)
	subtle = lipgloss.NewStyle().Foreground(colSubtle)
	dim    = lipgloss.NewStyle().Foreground(colMuted)
	bad    = lipgloss.NewStyle().Foreground(colBad)
	good   = lipgloss.NewStyle().Foreground(colGood)
	warn   = lipgloss.NewStyle().Foreground(colWarn)
	barS   = lipgloss.NewStyle().Foreground(colAccent)
	selRow = lipgloss.NewStyle().Foreground(colText).Background(colOverlay)
)

func newSpinner() spinner.Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = accent
	return s
}

type CallHook func(tool string, args map[string]any, isError bool)

type model struct {
	ctx       context.Context
	server    string
	client    *mcpclient.Client
	tools     []*sdk.Tool
	resources []*sdk.Resource
	prompts   []*sdk.Prompt
	onCall    CallHook

	screen    screen
	section   section
	cursor    int
	query     string
	searching bool
	showHelp  bool
	showTrace bool
	vim       bool

	width, height int

	formTool    *sdk.Tool
	formPrompt  *sdk.Prompt
	inputs      []formInput
	focus       int
	formMsg     string
	running     bool
	resultTitle string
	lastCmd     tea.Cmd
	output      string
	resultErr   error
	elapsed     string
	jsonView    bool
	format      string
	rows        []*object
	rowEnvelope *object
	rowsKey     string
	rowCursor   int
	rowOpen     bool
	yankSeq     string
	vp          viewport.Model
	traceVP     viewport.Model
	spin        spinner.Model
}

func (m model) dispatch(title string, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m.running = true
	m.resultTitle = title
	m.lastCmd = cmd
	m.screen = result
	return m, tea.Batch(cmd, m.spin.Tick)
}

func New(ctx context.Context, server string, client *mcpclient.Client, tools []*sdk.Tool, resources []*sdk.Resource, prompts []*sdk.Prompt, onCall CallHook) tea.Model {
	markdownStyle()
	return model{ctx: ctx, server: server, client: client, tools: tools, resources: resources, prompts: prompts, onCall: onCall, vim: config.Load().Vim, vp: viewport.New(0, 0), traceVP: viewport.New(0, 0), spin: newSpinner()}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.vp.Width = msg.Width
		m.vp.Height = msg.Height - chromeHeight
		m.traceVP.Width = msg.Width
		m.traceVP.Height = msg.Height - chromeHeight
		return m, nil
	case callResultMsg:
		m.running = false
		m.output, m.resultErr, m.elapsed = msg.output, msg.err, msg.elapsed
		m.jsonView = false
		m.format = msg.format
		m.rows, m.rowEnvelope, m.rowsKey, m.rowCursor, m.rowOpen = nil, nil, "", 0, false
		if msg.err == nil && len(msg.output) <= maxPrettyBytes {
			if v, e := decodeOrdered(msg.output); e == nil {
				m.rows, m.rowEnvelope, m.rowsKey = detectRows(v)
			}
		}
		m.screen = result
		m.vp.SetContent(m.resultBody())
		m.vp.GotoTop()
		return m, nil
	case spinner.TickMsg:
		if !m.running {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	}

	if _, ok := msg.(tea.KeyMsg); ok {
		m.yankSeq = ""
	}

	if key, ok := msg.(tea.KeyMsg); ok && m.showHelp {
		if key.String() == "ctrl+c" {
			return m, tea.Quit
		}
		m.showHelp = false
		return m, nil
	}

	if key, ok := msg.(tea.KeyMsg); ok && m.showTrace {
		switch key.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc", "q", "T":
			m.showTrace = false
			return m, nil
		}
		var cmd tea.Cmd
		m.traceVP, cmd = m.traceVP.Update(msg)
		return m, cmd
	}

	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "T" && !m.searching && m.screen != form {
		m.showTrace = true
		m.traceVP.SetContent(m.traceBody())
		m.traceVP.GotoBottom()
		return m, nil
	}

	switch m.screen {
	case form:
		return m.updateForm(msg)
	case result:
		return m.updateResult(msg)
	default:
		return m.updateBrowse(msg)
	}
}

func (m model) updateBrowse(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	if m.searching {
		return m.updateSearch(key)
	}
	last := len(m.visibleItems()) - 1
	if m.vim {
		switch key.String() {
		case "k":
			m.cursor = clamp(m.cursor-1, 0, last)
			return m, nil
		case "j":
			m.cursor = clamp(m.cursor+1, 0, last)
			return m, nil
		case "g":
			m.cursor = 0
			return m, nil
		case "G":
			m.cursor = clamp(last, 0, last)
			return m, nil
		case "L":
			m.section, m.cursor, m.query = (m.section+1)%3, 0, ""
			return m, nil
		case "H":
			m.section, m.cursor, m.query = (m.section+2)%3, 0, ""
			return m, nil
		case "l":
			return m.open()
		}
	}
	switch key.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.showHelp = true
	case "V":
		m.toggleVim()
	case "/":
		m.searching = true
	case "esc":
		m.query, m.cursor = "", 0
	case "tab", "]":
		m.section, m.cursor, m.query = (m.section+1)%3, 0, ""
	case "shift+tab", "[":
		m.section, m.cursor, m.query = (m.section+2)%3, 0, ""
	case "up":
		m.cursor = clamp(m.cursor-1, 0, last)
	case "down":
		m.cursor = clamp(m.cursor+1, 0, last)
	case "ctrl+u":
		m.cursor = clamp(m.cursor-10, 0, last)
	case "ctrl+d":
		m.cursor = clamp(m.cursor+10, 0, last)
	case "home":
		m.cursor = 0
	case "end":
		m.cursor = clamp(last, 0, last)
	case "enter", "right":
		return m.open()
	}
	return m, nil
}

func (m *model) toggleVim() {
	m.vim = !m.vim
	_ = config.Save(config.Config{Vim: m.vim})
}

func clamp(v, lo, hi int) int {
	switch {
	case hi < lo:
		return lo
	case v < lo:
		return lo
	case v > hi:
		return hi
	default:
		return v
	}
}

func (m model) updateSearch(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.searching, m.query, m.cursor = false, "", 0
	case "enter":
		m.searching = false
		return m.open()
	case "backspace":
		if m.query != "" {
			m.query, m.cursor = m.query[:len(m.query)-1], 0
		}
	case "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down":
		if m.cursor < len(m.visibleItems())-1 {
			m.cursor++
		}
	default:
		if len(key.Runes) > 0 {
			m.query, m.cursor = m.query+string(key.Runes), 0
		}
	}
	return m, nil
}

func (m model) open() (tea.Model, tea.Cmd) {
	i := m.selected()
	if i < 0 {
		return m, nil
	}
	switch m.section {
	case secTools:
		return m.openForm(m.tools[i]), textinput.Blink
	case secResources:
		m.formTool, m.formPrompt = nil, nil
		r := m.resources[i]
		return m.dispatch(r.URI, m.readResource(r.URI))
	default:
		p := m.prompts[i]
		if len(p.Arguments) > 0 {
			return m.openPromptForm(p), textinput.Blink
		}
		m.formTool, m.formPrompt = nil, nil
		return m.dispatch(p.Name, m.getPrompt(p.Name, nil))
	}
}

func (m model) visibleItems() []int {
	q := strings.ToLower(m.query)
	var idx []int
	for i := 0; i < m.count(m.section); i++ {
		if q == "" || strings.Contains(m.itemHaystack(m.section, i), q) {
			idx = append(idx, i)
		}
	}
	return idx
}

func (m model) itemHaystack(s section, i int) string {
	switch s {
	case secTools:
		return strings.ToLower(m.tools[i].Name + " " + m.tools[i].Description)
	case secResources:
		r := m.resources[i]
		return strings.ToLower(r.URI + " " + r.Name + " " + r.Description)
	default:
		p := m.prompts[i]
		return strings.ToLower(p.Name + " " + p.Description)
	}
}

func (m model) selected() int {
	vis := m.visibleItems()
	if m.cursor >= len(vis) {
		return -1
	}
	return vis[m.cursor]
}

func (m model) count(s section) int {
	switch s {
	case secTools:
		return len(m.tools)
	case secResources:
		return len(m.resources)
	default:
		return len(m.prompts)
	}
}

func (m model) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	return m.yankSeq + m.screenView()
}

func (m model) screenView() string {
	if m.showHelp {
		return m.helpView()
	}
	if m.showTrace {
		return m.viewTrace()
	}
	switch m.screen {
	case form:
		return m.viewForm()
	case result:
		return m.viewResult()
	default:
		return m.viewBrowse()
	}
}

func (m model) helpView() string {
	binds := [][2]string{
		{"j / k   ↓ / ↑", "move up and down"},
		{"g / G", "jump to top / bottom"},
		{"ctrl+d / ctrl+u", "half page down / up"},
		{"enter / l / →", "open item · expand a result row"},
		{"esc / h / ←", "go back · collapse a row"},
		{"tab / shift+tab", "next / previous section"},
		{"/", "search the current list"},
		{"r", "re-run a result"},
		{"t", "switch between the readable view and the raw text"},
		{"y", "copy the result to the clipboard"},
		{"e", "edit a call's arguments"},
		{"V", "turn vim motions on or off"},
		{"T", "show the protocol trace"},
		{"?", "toggle this help"},
		{"q", "quit"},
	}
	intro := "Arrow keys always work; vim motions are on. Press V to turn them off."
	if !m.vim {
		intro = "Arrow keys move; vim motions are off. Press V to turn them on."
	}
	var b strings.Builder
	b.WriteString(subtle.Render(intro) + "\n\n")
	for _, kb := range binds {
		b.WriteString(fg.Render(fmt.Sprintf("  %-18s", kb[0])) + subtle.Render(kb[1]) + "\n")
	}
	body := lipgloss.NewStyle().Height(m.bodyHeight()).MaxHeight(m.bodyHeight()).Padding(1, 3).Render(b.String())
	return m.layout(m.header("keys", dim.Render("help")), body, m.rule()+"\n"+dim.Render("  any key to close"))
}

func (m model) bodyHeight() int {
	if h := m.height - chromeHeight; h > 0 {
		return h
	}
	return 1
}

func (m model) layout(header, body, footer string) string {
	return header + "\n" + body + "\n" + footer
}

func (m model) viewBrowse() string {
	bh := m.bodyHeight()
	left := m.leftPane(bh)
	right := m.rightPane(bh, lipgloss.Width(left))
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	return m.layout(m.headerView(), body, m.footerView())
}

func (m model) headerView() string {
	return m.header(m.server, good.Render("connected"))
}

func (m model) header(title, right string) string {
	left := "  " + fg.Render("mctop") + "  " + subtle.Render(title)
	return m.spread(left, right+"  ") + "\n" + m.rule()
}

func (m model) spread(left, right string) string {
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m model) rule() string {
	return lipgloss.NewStyle().Foreground(colBorder).Render(strings.Repeat("─", m.width))
}

func (m model) leftWidth() int {
	w := m.width / 3
	switch {
	case w < 22:
		w = 22
	case w > 36:
		w = 36
	}
	if w > m.width-12 {
		w = m.width - 12
	}
	if w < 8 {
		w = 8
	}
	return w
}

func (m model) leftPane(height int) string {
	return lipgloss.NewStyle().
		Width(m.leftWidth()).
		Height(height).
		MaxHeight(height).
		Padding(0, 2, 0, 1).
		Border(lipgloss.NormalBorder(), false, true, false, false).
		BorderForeground(colBorder).
		Render(m.sectionList(height))
}

func (m model) sectionList(height int) string {
	reserved := 3
	if m.searching || m.query != "" {
		reserved++
	}
	itemRows := height - reserved
	if itemRows < 1 {
		itemRows = 1
	}

	var lines []string
	for s := secTools; s <= secPrompts; s++ {
		lines = append(lines, sectionHeader(s, m.count(s), s == m.section))
		if s != m.section {
			continue
		}
		if m.searching || m.query != "" {
			lines = append(lines, accent.Render("/"+m.query)+dim.Render("▏"))
		}
		lines = append(lines, m.itemRows(itemRows)...)
	}
	return strings.Join(lines, "\n")
}

func sectionHeader(s section, count int, active bool) string {
	label := fmt.Sprintf("  %s %d", s.String(), count)
	if active {
		return subtle.Render(label)
	}
	return dim.Render(label)
}

func (m model) itemRows(maxRows int) []string {
	vis := m.visibleItems()
	if len(vis) == 0 {
		if m.query != "" {
			return []string{dim.Render("  no matches")}
		}
		return []string{dim.Render("  none")}
	}
	slice, top := windowItems(vis, m.cursor, maxRows)
	labelW := m.leftWidth() - 5
	rows := make([]string, 0, len(slice))
	for off, idx := range slice {
		label := truncate(m.itemLabel(m.section, idx), labelW)
		if top+off == m.cursor {
			rows = append(rows, selRow.Width(labelW+2).Render("› "+label))
		} else {
			rows = append(rows, subtle.Render("  "+label))
		}
	}
	return rows
}

func (m model) itemLabel(s section, i int) string {
	switch s {
	case secTools:
		return m.tools[i].Name
	case secResources:
		if r := m.resources[i]; r.Name != "" {
			return r.Name
		}
		return m.resources[i].URI
	default:
		return m.prompts[i].Name
	}
}

func (m model) rightPane(height, leftWidth int) string {
	w := m.width - leftWidth - 3
	if w < 8 {
		w = 8
	}
	content := m.sectionHelp()
	if i := m.selected(); i >= 0 {
		content = m.detail(m.section, i)
	}
	return lipgloss.NewStyle().Width(w).Height(height).MaxHeight(height).Padding(1, 3).Render(content)
}

func (m model) sectionHelp() string {
	switch m.section {
	case secTools:
		return fg.Render("Tools") + "\n\n" + subtle.Render("Functions the server can run for you. This one exposes none.")
	case secResources:
		return fg.Render("Resources") + "\n\n" + subtle.Render("Readable data the server exposes (files, records, documents) that an agent can pull in as context. This server exposes none.")
	default:
		return fg.Render("Prompts") + "\n\n" + subtle.Render("Prepared prompt templates the server offers; open one to render it. This server exposes none.")
	}
}

func (m model) detail(s section, i int) string {
	switch s {
	case secTools:
		return m.toolDetail(m.tools[i])
	case secResources:
		r := m.resources[i]
		head := fg.Render(r.URI)
		if r.Name != "" {
			head = fg.Render(r.Name) + "\n" + dim.Render(r.URI)
		}
		if r.MIMEType != "" {
			head += "\n" + dim.Render(r.MIMEType)
		}
		return head + "\n\n" + subtle.Render(r.Description) + "\n\n" + accent.Render("enter to read")
	default:
		p := m.prompts[i]
		var b strings.Builder
		b.WriteString(fg.Render(p.Name) + "\n\n" + subtle.Render(p.Description))
		b.WriteString(argsDetail(promptArgs(p)))
		b.WriteString("\n\n" + accent.Render("enter to render"))
		return b.String()
	}
}

func (m model) toolDetail(t *sdk.Tool) string {
	var b strings.Builder
	b.WriteString(fg.Render(t.Name))
	if t.Description != "" {
		b.WriteString("\n\n" + subtle.Render(t.Description))
	}
	b.WriteString(argsDetail(toolArgs(t)))
	b.WriteString("\n\n" + accent.Render("enter to call"))
	return b.String()
}

func argsDetail(args []Arg) string {
	if len(args) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n" + dim.Render("arguments"))
	for _, a := range args {
		name := fg.Render(a.Name)
		if a.Required {
			name += accent.Render("*")
		}
		b.WriteString("\n\n" + name + "  " + dim.Render(a.Type))
		if a.Desc != "" {
			b.WriteString("\n" + subtle.Render(a.Desc))
		}
		if len(a.Enum) > 0 {
			b.WriteString("\n" + dim.Render("one of: ") + dim.Render(strings.Join(a.Enum, ", ")))
		}
		if a.Default != "" {
			b.WriteString("\n" + dim.Render("default: "+a.Default))
		}
	}
	return b.String()
}

func (m model) footerView() string {
	left := keyHints("enter", "open", "/", "search", "tab", "section", "T", "trace", "?", "keys")
	if m.searching {
		left = "  " + accent.Render("/"+m.query) + " " + keyHints("enter", "open", "esc", "cancel")
	}
	badge := dim.Render("vim off")
	if m.vim {
		badge = accent.Render("vim on")
	}
	right := badge
	if n := len(m.visibleItems()); n > 0 {
		right += "   " + dim.Render(fmt.Sprintf("%d/%d", m.cursor+1, n))
	}
	return m.rule() + "\n" + m.spread(left, right+"  ")
}

func keyHints(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, fg.Render(pairs[i])+" "+dim.Render(pairs[i+1]))
	}
	return "  " + strings.Join(parts, "   ")
}

func windowItems(vis []int, cursor, rows int) (slice []int, top int) {
	if rows <= 0 || len(vis) == 0 {
		return nil, 0
	}
	if len(vis) <= rows {
		return vis, 0
	}
	top = cursor - rows/2
	if top < 0 {
		top = 0
	}
	if top+rows > len(vis) {
		top = len(vis) - rows
	}
	return vis[top : top+rows], top
}

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return string(r[:w-1]) + "…"
}
