package textfmt

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"
)

func TestEscapeMakesHiddenCharactersVisible(t *testing.T) {
	for in, want := range map[string]string{
		"a\u061cb":      `a\u061cb`, // Arabic letter mark, a bidi control
		"soft\u00adhy":  `soft\u00adhy`,
		"line\u2028sep": `line\u2028sep`,
		"vs\ufe0f":      `vs\ufe0f`,
		"fill\u3164":    `fill\u3164`,
		"keep\nlines":   "keep\nlines",
	} {
		if got := Escape(in); got != want {
			t.Errorf("Escape(%q) = %q, want %q", in, got, want)
		}
	}
}

// A name is one line: EscapeLine also escapes newline and tab, so a
// name cannot fake a line of the output it sits in.
func TestEscapeLineKeepsANameOnOneLine(t *testing.T) {
	if got := EscapeLine("x\n  src/fake\t(skills)"); got != `x\n  src/fake\t(skills)` {
		t.Fatalf("EscapeLine = %q", got)
	}
}

// A CR moves the terminal cursor to column 0 even before an LF, so a
// one-line field escapes every CR; multi-line text keeps a CRLF ending.
func TestEscapeLineEscapesEveryCR(t *testing.T) {
	if got := EscapeLine("name\r\nnext"); got != `name\r\nnext` {
		t.Errorf("EscapeLine = %q", got)
	}
	if got := Escape("line\r\nnext"); got != "line\r\nnext" {
		t.Errorf("Escape = %q", got)
	}
}

// An error can take several lines, but a path that the operating system
// names in it takes one.
func TestEscapeErrorKeepsAPathOnOneLine(t *testing.T) {
	open := &fs.PathError{Op: "open", Path: "/c/a\nremoved 3 files", Err: errors.New("denied")}
	below := &fs.PathError{Op: "open", Path: "/c/a\nremoved 3 files/x\ny", Err: errors.New("denied")}
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("planner claude: %w", open), `planner claude: open /c/a\nremoved 3 files: denied`},
		{errors.Join(open, below), `open /c/a\nremoved 3 files: denied` + "\n" + `open /c/a\nremoved 3 files/x\ny: denied`},
		{&os.LinkError{Op: "rename", Old: "a\nb", New: "c\nd", Err: errors.New("denied")}, `rename a\nb c\nd: denied`},
		{errors.New("yaml: unmarshal errors:\n  line 4: \x1b[8m"), "yaml: unmarshal errors:\n  line 4: " + `\x1b[8m`},
	} {
		if got := EscapeError(c.err); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}
