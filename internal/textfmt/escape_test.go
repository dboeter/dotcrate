package textfmt

import "testing"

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
