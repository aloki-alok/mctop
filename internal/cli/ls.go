package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/aloki-alok/mctop/internal/ui"
)

func LS(args []string) int {
	opts, rest, err := extractConn(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, lsUsage)
		return 2
	}
	target := strings.Join(rest, " ")

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()

	client, err := dial(ctx, target, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop:", err)
		hintLogin(target, err)
		return 1
	}
	defer client.Close()

	s := ui.For(os.Stdout)
	if name, version := client.Server(); name != "" {
		fmt.Printf("%s %s\n", s.Bold(name), s.Dim(version))
	}

	tools, err := client.Tools(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mctop: list tools:", err)
		return 1
	}
	rows := make([][2]string, len(tools))
	for i, t := range tools {
		rows[i] = [2]string{t.Name, firstLine(t.Description)}
	}
	printSection(s, "tools", rows)

	if client.HasResources() {
		if resources, err := client.Resources(ctx); err == nil && len(resources) > 0 {
			rows := make([][2]string, len(resources))
			for i, r := range resources {
				rows[i] = [2]string{r.URI, firstLine(r.Description)}
			}
			printSection(s, "resources", rows)
		}
	}

	if client.HasPrompts() {
		if prompts, err := client.Prompts(ctx); err == nil && len(prompts) > 0 {
			rows := make([][2]string, len(prompts))
			for i, p := range prompts {
				rows[i] = [2]string{p.Name, firstLine(p.Description)}
			}
			printSection(s, "prompts", rows)
		}
	}

	return 0
}

func printSection(s ui.Style, label string, rows [][2]string) {
	fmt.Printf("\n%s\n", s.Accent(fmt.Sprintf("%s (%d)", label, len(rows))))
	for _, ln := range listRows(s, rows, termWidth()) {
		fmt.Println(ln)
	}
}

const maxNameColumn = 40

func listRows(s ui.Style, rows [][2]string, width int) []string {
	col := 0
	for _, r := range rows {
		if n := utf8.RuneCountInString(r[0]); n <= maxNameColumn {
			col = max(col, n)
		}
	}
	col += 2
	var lines []string
	for _, r := range rows {
		name := utf8.RuneCountInString(r[0])
		if name > maxNameColumn {
			lines = append(lines, "  "+s.Bold(r[0]))
			lines = append(lines, "  "+strings.Repeat(" ", col)+s.Dim(fit(r[1], width-2-col)))
			continue
		}
		lines = append(lines, "  "+s.Bold(r[0])+strings.Repeat(" ", col-name)+s.Dim(fit(r[1], width-2-col)))
	}
	return lines
}

func fit(text string, room int) string {
	if room <= 1 || utf8.RuneCountInString(text) <= room {
		return text
	}
	return string([]rune(text)[:room-1]) + "…"
}

func termWidth() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
		return w
	}
	return 0
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
