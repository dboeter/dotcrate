package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// text is a piece of output that is safe to print. A constant can be one;
// every other string goes through plain or a color, which escape it, so a
// borrowed name cannot change what the terminal shows around it.
type text string

func plain(s string) text  { return text(textfmt.EscapeLine(s)) }
func bold(s string) text   { return colored("1", s) }
func dim(s string) text    { return colored("2", s) }
func red(s string) text    { return colored("31", s) }
func green(s string) text  { return colored("32", s) }
func yellow(s string) text { return colored("33", s) }
func accent(s string) text { return colored("36", s) }

func colored(code, s string) text {
	if s == "" {
		return ""
	}
	return "\x1b[" + text(code) + "m" + plain(s) + "\x1b[0m"
}

// content is a line of a file, which keeps its tabs.
func content(code, s string) text {
	t := text(textfmt.Escape(s))
	if code == "" || t == "" {
		return t
	}
	return "\x1b[" + text(code) + "m" + t + "\x1b[0m"
}

// The marks say the same as the colors, for a pipe and for who sees none.
const (
	fine      = "✓"
	attention = "!"
	stopped   = "✗"
	added     = "+"
	changed   = "~"
	gone      = "-"
	same      = "="
	unknown   = "?"
	unmarked  = " " // keeps the column of the marks
)

func mark(m string) text {
	switch m {
	case fine, added:
		return green(m)
	case attention, changed:
		return yellow(m)
	case stopped, gone:
		return red(m)
	}
	return dim(m)
}

// screen is what a command says: the answer in one line, then what it is
// about, then what to type next. Every command answers in this form.
type screen struct {
	plan   []text // the lines a script reads (ADR 0024), before all else
	head   text
	blocks [][]text // each with an empty line before it
	next   []hint   // nil: what the config needs now (nextAfter)
	// otherwise is what to type when next is nil and the config needs nothing.
	otherwise []hint
}

// answer is a first line: the mark and the words, or the words alone.
func answer(m, words string) text {
	if m == "" {
		return bold(words)
	}
	return mark(m) + " " + bold(words)
}

func (s *screen) add(block ...text) {
	if len(block) > 0 {
		s.blocks = append(s.blocks, block)
	}
}

// hint is a command to type next, and why when nothing above says so.
type hint struct{ command, why string }

// row is one line of a list: what it is about, where that is, and why it is
// listed. more is what -v adds below it.
type row struct {
	mark             string // empty in a list without marks
	what, where, why text
	more             []text
}

func width(t text) int { return ansi.StringWidth(string(t)) }

func pad(t text, w int) text {
	return t + text(strings.Repeat(" ", max(w-width(t), 0)))
}

// table lines up the columns of rows.
func table(rows []row, verbose bool) []text {
	const gap = 3
	marks, what, where := false, 0, 0
	for _, r := range rows {
		marks = marks || r.mark != ""
		what, where = max(what, width(r.what)), max(where, width(r.where))
	}
	if where > 0 {
		where += gap
	}
	var out []text
	for _, r := range rows {
		line := text("  ")
		if marks {
			line += pad(mark(r.mark), 1) + " "
		}
		line += pad(r.what, what+gap) + pad(r.where, where) + r.why
		out = append(out, text(strings.TrimRight(string(line), " ")))
		if verbose {
			for _, m := range r.more {
				out = append(out, "      "+m)
			}
		}
	}
	return out
}

func (s screen) lines() []text {
	out := slices.Clone(s.plan)
	if len(out) > 0 && s.head != "" {
		out = append(out, "")
	}
	if s.head != "" {
		out = append(out, s.head)
	}
	for _, b := range s.blocks {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, b...)
	}
	if len(s.next) > 1 || len(s.next) == 1 && len(s.blocks) > 0 {
		out = append(out, "")
	}
	const longest = 40 // a longer command keeps its reason next to it
	w := 0
	for _, h := range s.next {
		if c := ansi.StringWidth(h.command); h.why != "" && c <= longest {
			w = max(w, c)
		}
	}
	for _, h := range s.next {
		line := accent("→ " + h.command)
		if h.why != "" {
			line = pad(line, w+len("  ")) + "   " + dim(h.why)
		}
		out = append(out, line)
	}
	return out
}

// show prints s on f, in color when f is a terminal that takes it.
func show(f *os.File, s screen) error {
	var b strings.Builder
	for _, l := range s.lines() {
		b.WriteString(string(l) + "\n")
	}
	out := b.String()
	if !takesColor(f) {
		out = ansi.Strip(out)
	} else {
		lipgloss.EnableLegacyWindowsANSI(f)
	}
	_, err := fmt.Fprint(f, out)
	return err
}

// takesColor goes by the terminal and by NO_COLOR (no-color.org). lipgloss
// can decide it too, but starts tmux to do so.
func takesColor(f *os.File) bool {
	return isTerminal(f) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

// component is how every command writes a component's name.
func component(typ, name string) text { return dim(typ+"/") + plain(name) }

// tilde is path as people write it, with ~ for home.
func tilde(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home); ok && home != "" && (rest == "" || os.IsPathSeparator(rest[0])) {
		return "~" + rest
	}
	return path
}

// shortened is a sentence with ~ for home in its paths.
func shortened(home, s string) string {
	if home == "" {
		return s
	}
	sep := string(filepath.Separator)
	return strings.ReplaceAll(s, home+sep, "~"+sep)
}

// inside is path from dir, or as tilde shows it when it is elsewhere.
func inside(dir, home, path string) string {
	if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) && rel != "." {
		return rel
	}
	return tilde(home, path)
}

// sentence is s with the first letter that a sentence has. A file keeps its name.
func sentence(s string) string {
	if first, _, _ := strings.Cut(s, " "); strings.ContainsAny(first, "./") {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// list joins names as a sentence does: "a, b and c".
func list(names []string) string { return textfmt.Join(names, "and") }

// some names what a sentence is about, or counts it when that is long.
func some(names []string, word string) string {
	if len(names) > 3 {
		return plural(len(names), word)
	}
	return list(names)
}

// short is a commit as people read it. -v shows the whole one.
func short(sha string) string { return sha[:min(len(sha), 7)] }

// cut shortens s to w columns.
func cut(s string, w int) string { return ansi.Truncate(s, w, "…") }
