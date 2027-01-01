// Package textfmt holds the few text helpers the CLI, the TUI and the
// GUI's API share, so each words counts, SHAs, and descriptions, and
// escapes text, the same way.
package textfmt

import (
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// Plural is "1 word" or "n words".
func Plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Join joins names as a sentence does, with last as the last word between
// them: "a, b and c".
func Join(names []string, last string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + last + " " + names[len(names)-1]
}

// Short is a SHA cut to 12 characters.
func Short(sha string) string { return sha[:min(len(sha), 12)] }

// FirstLine is s's first non-blank line, cut to max runes with "..."
// when max > 0.
func FirstLine(s string, max int) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); max > 3 && len(r) > max {
		s = string(r[:max-3]) + "..."
	}
	return s
}

// Escape makes every character visible that could change what a
// terminal shows: C0 and C1 controls (but newline and tab, and a carriage
// return that ends a line), DEL, invalid UTF-8, and the invisible or
// reordering characters that hidden lists. An escape, a carriage return or a bidi override in
// component content could otherwise hide a line the operator approves
// in dotcrate review, or a component name conceal the line after it.
func Escape(s string) string { return escape(s, false) }

// EscapeLine is Escape for text that must stay on one line, such as a
// component name inside a list: it escapes newline and tab too, so a
// name cannot fake a line of the output around it. It escapes every
// carriage return, also one before a newline.
func EscapeLine(s string) string { return escape(s, true) }

// EscapeError is Escape for the text of an error, which can take several
// lines. The operating system quotes a path in it as it is, so a path stays
// on one line, as EscapeLine shows it.
func EscapeError(err error) string {
	s, paths := err.Error(), errorPaths(err)
	// the longest first, since one path can start with another
	slices.SortFunc(paths, func(a, b string) int { return len(b) - len(a) })
	for _, p := range paths {
		s = strings.ReplaceAll(s, p, EscapeLine(p))
	}
	return Escape(s)
}

// errorPaths are the paths in the errors of the operating system that err
// wraps.
func errorPaths(err error) []string {
	switch e := err.(type) {
	case *fs.PathError:
		return []string{e.Path}
	case *os.LinkError:
		return []string{e.Old, e.New}
	case interface{ Unwrap() error }:
		return errorPaths(e.Unwrap())
	case interface{ Unwrap() []error }:
		var out []string
		for _, w := range e.Unwrap() {
			out = append(out, errorPaths(w)...)
		}
		return out
	}
	return nil
}

// OneLine is err with its text escaped by EscapeLine. An error can take
// several lines, but one about a borrowed file can quote a name or a text
// with a line break, and what follows it would read as output of its own.
func OneLine(err error) error { return oneLineError{err} }

type oneLineError struct{ error }

func (e oneLineError) Error() string { return EscapeLine(e.error.Error()) }
func (e oneLineError) Unwrap() error { return e.error }

func escape(s string, oneLine bool) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, "\\x%02x", s[i]) // not UTF-8
		case oneLine && r == '\n':
			b.WriteString(`\n`)
		case oneLine && r == '\t':
			b.WriteString(`\t`)
		case r == '\n' || r == '\t' || (!oneLine && r == '\r' && strings.HasPrefix(s[i+1:], "\n")):
			b.WriteRune(r)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			fmt.Fprintf(&b, "\\x%02x", r)
		case hidden(r):
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// hidden reports a character that shows nothing, or changes the order
// or the lines of what follows: bidirectional controls (Unicode's
// Bidi_Control set), zero-width and format characters, line and
// paragraph separators, fillers that render blank, variation
// selectors, the byte order mark and the tag characters.
func hidden(r rune) bool {
	switch {
	case r == 0x00ad, r == 0x034f, r == 0x061c, r == 0x115f, r == 0x1160, r == 0x17b4, r == 0x17b5,
		r == 0x180e, r == 0x3164, r == 0xfeff, r == 0xffa0:
		return true
	case r >= 0x180b && r <= 0x180f, r >= 0x200b && r <= 0x200f, r >= 0x2028 && r <= 0x202e,
		r >= 0x2060 && r <= 0x206f, r >= 0xfe00 && r <= 0xfe0f, r >= 0xfff9 && r <= 0xfffb,
		r >= 0xe0000 && r <= 0xe0fff:
		return true
	}
	return false
}
