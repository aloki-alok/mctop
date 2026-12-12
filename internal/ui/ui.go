package ui

import "os"

type Style struct{ on bool }

func For(f *os.File) Style {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return Style{}
	}
	info, err := f.Stat()
	if err != nil {
		return Style{}
	}
	return Style{on: info.Mode()&os.ModeCharDevice != 0}
}

func (s Style) wrap(code, str string) string {
	if !s.on || str == "" {
		return str
	}
	return "\x1b[" + code + "m" + str + "\x1b[0m"
}

func (s Style) Bold(str string) string   { return s.wrap("1", str) }
func (s Style) Dim(str string) string    { return s.wrap("2", str) }
func (s Style) Accent(str string) string { return s.wrap("38;5;166", str) }
func (s Style) Green(str string) string  { return s.wrap("32", str) }
func (s Style) Red(str string) string    { return s.wrap("31", str) }

const art = "" +
	"                   __            \n" +
	"   ____ ___  _____/ /_____  ____ \n" +
	"  / __ `__ \\/ ___/ __/ __ \\/ __ \\\n" +
	" / / / / / / /__/ /_/ /_/ / /_/ /\n" +
	"/_/ /_/ /_/\\___/\\__/\\____/ .___/ \n" +
	"                        /_/      "

func (s Style) Banner() string { return s.Accent(art) }
