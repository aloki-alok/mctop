package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

var (
	jNum = lipgloss.NewStyle().Foreground(lipgloss.Color("173"))
	jLit = lipgloss.NewStyle().Foreground(lipgloss.Color("103"))

	reStr = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	reLit = regexp.MustCompile(`\b(?:true|false|null)\b`)
	reNum = regexp.MustCompile(`-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?`)
)

// object is a JSON object that remembers its key order, which json.Unmarshal into
// a map would lose. Column and row order follow the original payload.
type object struct {
	keys []string
	vals map[string]any
}

func decodeOrdered(raw string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	v, err := readValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data after JSON value")
	}
	return v, nil
}

func readValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return t, nil
	}
	switch delim {
	case '{':
		o := &object{vals: map[string]any{}}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key := kt.(string)
			val, err := readValue(dec)
			if err != nil {
				return nil, err
			}
			o.keys = append(o.keys, key)
			o.vals[key] = val
		}
		_, err = dec.Token()
		return o, err
	case '[':
		var arr []any
		for dec.More() {
			val, err := readValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, val)
		}
		_, err = dec.Token()
		return arr, err
	}
	return t, nil
}

const (
	kEmpty = iota
	kStr
	kNum
	kLit
	kNested
)

type cell struct {
	text string
	kind int
}

func toCell(v any, present bool) cell {
	if !present {
		return cell{"", kEmpty}
	}
	switch x := v.(type) {
	case nil:
		return cell{"null", kLit}
	case bool:
		return cell{strconv.FormatBool(x), kLit}
	case json.Number:
		return cell{x.String(), kNum}
	case string:
		return cell{x, kStr}
	default:
		return cell{compact(v), kNested}
	}
}

func styleCell(text string, kind int) string {
	switch kind {
	case kNum:
		return jNum.Render(text)
	case kLit:
		return jLit.Render(text)
	case kStr:
		return green.Render(text)
	case kNested:
		return dim.Render(text)
	default:
		return text
	}
}

func asObjectRows(v any) []*object {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	rows := make([]*object, len(arr))
	for i, el := range arr {
		o, ok := el.(*object)
		if !ok {
			return nil
		}
		rows[i] = o
	}
	return rows
}

func detectRows(v any) (rows []*object, envelope *object, key string) {
	if r := asObjectRows(v); r != nil {
		return r, nil, ""
	}
	o, ok := v.(*object)
	if !ok {
		return nil, nil, ""
	}
	count := 0
	for _, k := range o.keys {
		if r := asObjectRows(o.vals[k]); r != nil {
			count++
			rows, key = r, k
		}
	}
	if count != 1 {
		return nil, nil, ""
	}
	return rows, o, key
}

func (o *object) without(key string) *object {
	n := &object{vals: map[string]any{}}
	for _, k := range o.keys {
		if k == key {
			continue
		}
		n.keys = append(n.keys, k)
		n.vals[k] = o.vals[k]
	}
	return n
}

func renderTable(arr []any, width, selected int) (string, bool) {
	rows := asObjectRows(arr)
	if rows == nil {
		return "", false
	}
	return renderObjectTable(rows, width, selected)
}

func renderObjectTable(rows []*object, width, selected int) (string, bool) {
	const maxTableRows = 1000
	extra := 0
	if len(rows) > maxTableRows {
		extra = len(rows) - maxTableRows
		rows = rows[:maxTableRows]
	}

	cols := orderedColumns(rows)
	if len(cols) == 0 {
		return "", false
	}
	hidden := 0
	if maxCols := clamp(width/18, 2, 8); len(cols) > maxCols {
		hidden = len(cols) - maxCols
		cols = pickColumns(cols, maxCols)
	}
	headers := append([]string{"#"}, cols...)

	grid := make([][]cell, len(rows))
	for i, o := range rows {
		line := make([]cell, len(headers))
		line[0] = cell{strconv.Itoa(i + 1), kNum}
		for j, c := range cols {
			v, present := o.vals[c]
			line[j+1] = toCell(v, present)
		}
		grid[i] = line
	}

	numeric := make([]bool, len(headers))
	colW := make([]int, len(headers))
	for j, h := range headers {
		colW[j] = cellWidth(h)
		num, hasVal := true, false
		for i := range grid {
			cl := grid[i][j]
			if cl.kind != kEmpty {
				hasVal = true
				if cl.kind != kNum {
					num = false
				}
			}
			if w := cellWidth(cl.text); w > colW[j] {
				colW[j] = w
			}
		}
		numeric[j] = num && hasVal
	}
	numeric[0] = true

	markerW := 0
	if selected >= 0 {
		markerW = 2
	}
	if !fitColumns(colW, width-markerW) {
		return "", false
	}
	gutter := strings.Repeat(" ", markerW)
	mark := func(i int) string {
		if selected < 0 {
			return ""
		}
		if i == selected {
			return barS.Render("▌") + " "
		}
		return "  "
	}

	var b strings.Builder
	b.WriteString(gutter + renderHeader(headers, colW, numeric))
	b.WriteString("\n")
	b.WriteString(gutter + dim.Render(strings.Repeat("─", rowWidth(colW))))
	b.WriteString("\n")
	for i := range rows {
		texts := make([]string, len(headers))
		kinds := make([]int, len(headers))
		for j := range headers {
			texts[j] = grid[i][j].text
			kinds[j] = grid[i][j].kind
		}
		kinds[0] = kEmpty
		b.WriteString(mark(i) + renderRowCells(texts, kinds, colW, numeric))
		if i < len(rows)-1 {
			b.WriteString("\n")
		}
	}
	if extra > 0 {
		b.WriteString("\n" + gutter + dim.Render(fmt.Sprintf("… %d more rows", extra)))
	}
	if hidden > 0 {
		unit := "fields"
		if hidden == 1 {
			unit = "field"
		}
		note := fmt.Sprintf("+ %d more %s per record", hidden, unit)
		if selected >= 0 {
			note += ", press enter to expand"
		}
		b.WriteString("\n" + gutter + dim.Render(note))
	}
	return b.String(), true
}

func pickColumns(cols []string, n int) []string {
	if len(cols) <= n {
		return cols
	}
	idx := make([]int, len(cols))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return columnRank(cols[idx[a]]) < columnRank(cols[idx[b]])
	})
	keep := idx[:n]
	sort.Ints(keep)
	out := make([]string, n)
	for i, j := range keep {
		out[i] = cols[j]
	}
	return out
}

// columnRank orders field names by how well they identify a record. Ties keep
// their declared order via the stable sort in pickColumns.
func columnRank(name string) int {
	l := strings.ToLower(name)
	switch {
	case l == "id" || l == "uuid" || strings.HasSuffix(l, "_id"):
		return 0
	case l == "name" || l == "title" || l == "label" || l == "subject":
		return 1
	case l == "status" || l == "state" || l == "type" || l == "kind":
		return 2
	case l == "date" || l == "created" || l == "updated" || l == "timestamp" ||
		strings.HasSuffix(l, "_at") || strings.HasSuffix(l, "_date") ||
		strings.HasSuffix(l, "_time") || strings.HasSuffix(l, "_on"):
		return 3
	default:
		return 4
	}
}

func orderedColumns(rows []*object) []string {
	var cols []string
	seen := map[string]bool{}
	for _, o := range rows {
		for _, k := range o.keys {
			if !seen[k] {
				seen[k] = true
				cols = append(cols, k)
			}
		}
	}
	return cols
}

func fitColumns(colW []int, width int) bool {
	const cap, min = 40, 3
	for i := range colW {
		if colW[i] > cap {
			colW[i] = cap
		}
	}
	for rowWidth(colW) > width {
		widest := -1
		for i := range colW {
			if colW[i] > min && (widest == -1 || colW[i] > colW[widest]) {
				widest = i
			}
		}
		if widest == -1 {
			return false
		}
		colW[widest]--
	}
	return true
}

func rowWidth(colW []int) int {
	total := 0
	for _, w := range colW {
		total += w
	}
	return total + 2*(len(colW)-1)
}

func renderRowCells(texts []string, kinds []int, colW []int, numeric []bool) string {
	cells := make([]string, len(texts))
	for j := range texts {
		t := ellipsize(texts[j], colW[j])
		if numeric[j] {
			t = padLeft(t, colW[j])
		} else {
			t = padRight(t, colW[j])
		}
		cells[j] = styleCell(t, kinds[j])
	}
	return strings.Join(cells, "  ")
}

func renderHeader(texts []string, colW []int, numeric []bool) string {
	cells := make([]string, len(texts))
	for j := range texts {
		t := ellipsize(texts[j], colW[j])
		if numeric[j] {
			t = padLeft(t, colW[j])
		} else {
			t = padRight(t, colW[j])
		}
		cells[j] = accent.Render(t)
	}
	return strings.Join(cells, "  ")
}

func compact(v any) string {
	switch x := v.(type) {
	case *object:
		parts := make([]string, len(x.keys))
		for i, k := range x.keys {
			parts[i] = strconv.Quote(k) + ":" + compact(x.vals[k])
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = compact(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	case string:
		return strconv.Quote(x)
	default:
		return ""
	}
}

func cellWidth(s string) int { return utf8.RuneCountInString(s) }

func padRight(s string, w int) string {
	if d := w - cellWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func padLeft(s string, w int) string {
	if d := w - cellWidth(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

func ellipsize(s string, w int) string {
	if cellWidth(s) <= w {
		return s
	}
	r := []rune(s)
	if w <= 1 {
		return string(r[:max(0, w)])
	}
	return string(r[:w-1]) + "…"
}

func indentJSON(raw string) (string, bool) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(raw), "", "  "); err != nil {
		return "", false
	}
	lines := strings.Split(buf.String(), "\n")
	for i, line := range lines {
		lines[i] = colorJSONLine(line)
	}
	return strings.Join(lines, "\n"), true
}

func colorJSONLine(line string) string {
	indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
	rest := line[len(indent):]
	if loc := reStr.FindStringIndex(rest); loc != nil && loc[0] == 0 {
		if after := strings.TrimLeft(rest[loc[1]:], " "); strings.HasPrefix(after, ":") {
			key := rest[:loc[1]]
			tail := rest[loc[1]:]
			colon := strings.IndexByte(tail, ':')
			return indent + accent.Render(key) + dim.Render(tail[:colon+1]) + colorJSONValue(tail[colon+1:])
		}
	}
	return indent + colorJSONValue(rest)
}

func colorJSONValue(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '"' {
			if loc := reStr.FindStringIndex(s[i:]); loc != nil && loc[0] == 0 {
				b.WriteString(green.Render(s[i : i+loc[1]]))
				i += loc[1]
				continue
			}
		}
		next := strings.IndexByte(s[i:], '"')
		if next < 0 {
			b.WriteString(colorJSONScalars(s[i:]))
			break
		}
		b.WriteString(colorJSONScalars(s[i : i+next]))
		i += next
	}
	return b.String()
}

// colorJSONScalars colors numbers and literals in a chunk that contains no
// strings. Numbers run first because literals carry no digits, so coloring them
// afterward cannot corrupt the escape codes the numbers introduced.
func colorJSONScalars(s string) string {
	s = reNum.ReplaceAllStringFunc(s, func(m string) string { return jNum.Render(m) })
	s = reLit.ReplaceAllStringFunc(s, func(m string) string { return jLit.Render(m) })
	return s
}
