package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestDiffLines(t *testing.T) {
	for _, tc := range []struct {
		name, old, cur, want string
	}{
		{"equal", "a\nb\n", "a\nb\n", ""},
		{"change in middle", "a\nb\nc\n", "a\nx\nc\n", "--- f\n+++ f\n@@ -1,3 +1,3 @@\n a\n-b\n+x\n c\n"},
		{"added", "", "a\n", "--- f\n+++ f\n@@ -0,0 +1,1 @@\n+a\n"},
		{"crlf lines are marked", "a\r\nb\r\n", "a\r\nc\r\n", "--- f\n+++ f\n@@ -1,2 +1,2 @@\n a␍\n-b␍\n+c␍\n"},
		{"insert keeps alignment", "a\nc\n", "a\nb\nc\n", "--- f\n+++ f\n@@ -1,2 +1,3 @@\n a\n+b\n c\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := diffFile("f", []byte(tc.old), []byte(tc.cur), tc.old != "", true)
			got := ""
			if f.Change != "" {
				got = f.Unified(1)
			}
			if got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestDiffHunksSplitBeyondContext(t *testing.T) {
	old := strings.Repeat("same\n", 3) + "a\n" + strings.Repeat("same\n", 6) + "b\n"
	cur := strings.Repeat("same\n", 3) + "A\n" + strings.Repeat("same\n", 6) + "B\n"
	if got := strings.Count(diffFile("f", []byte(old), []byte(cur), true, true).Unified(1), "@@ -"); got != 2 {
		t.Fatalf("%d hunks, want 2", got)
	}
}

func TestBinaryFilesGetNoLines(t *testing.T) {
	f := diffFile("f", []byte("a\x00"), []byte("b\x00"), true, true)
	if !f.Binary || len(f.Lines) != 0 || f.Change != "changed" {
		t.Fatalf("%+v", f)
	}
}

// A change only in line endings or the final newline still shows a
// changed line rather than a "changed" file with no hunk.
const noNewline = "\\ No newline at end of file\n"

func TestLineEndingOnlyChangeShowsLines(t *testing.T) {
	for _, tc := range [][2]string{{"a\n", "a\r\n"}, {"a\n", "a"}} {
		got := diffFile("f", []byte(tc[0]), []byte(tc[1]), true, true).Unified(1)
		if !strings.Contains(got, "@@ ") {
			t.Fatalf("%q -> %q: no hunk in\n%s", tc[0], tc[1], got)
		}
		if got == strings.ReplaceAll(strings.ReplaceAll(got, "␍", ""), noNewline, "") {
			t.Fatalf("%q -> %q: the two sides render identically:\n%q", tc[0], tc[1], got)
		}
	}
}

// A hunk with no lines on one side starts after the line it follows,
// as in diff -U0.
func TestEmptySideHunkStart(t *testing.T) {
	got := diffFile("f", []byte("a\nb\nc\n"), []byte("a\nb\nx\nc\n"), true, true).Unified(0)
	if want := "@@ -2,0 +3,1 @@\n+x\n"; !strings.Contains(got, want) {
		t.Fatalf("got:\n%s\nwant it to contain:\n%s", got, want)
	}
	got = diffFile("f", []byte("a\nb\nx\nc\n"), []byte("a\nb\nc\n"), true, true).Unified(0)
	if want := "@@ -3,1 +2,0 @@\n-x\n"; !strings.Contains(got, want) {
		t.Fatalf("got:\n%s\nwant it to contain:\n%s", got, want)
	}
}

// A change of line ending alone must be visible: CRLF lines end in ␍
// and no raw carriage return is written.
func TestUnifiedMarksCRLF(t *testing.T) {
	got := diffFile("f", []byte("a\nb\n"), []byte("a\r\nb\r\n"), true, true).Unified(1)
	if !strings.Contains(got, "+a␍\n+b␍\n") || !strings.Contains(got, "-a\n-b\n") {
		t.Fatalf("CRLF not marked:\n%q", got)
	}
	if strings.Contains(got, "\r") {
		t.Fatalf("raw CR in output:\n%q", got)
	}
}

// A last line whose text ends in a lone CR shows that CR as text, not as
// a CRLF ending.
func TestUnifiedLoneCRLastLine(t *testing.T) {
	got := diffFile("f", []byte("a\n"), []byte("a\r"), true, true).Unified(1)
	if !strings.Contains(got, "+a\\r\n"+noNewline) {
		t.Fatalf("lone CR not shown:\n%q", got)
	}
	if strings.Contains(got, "␍") || strings.Contains(got, "\r") {
		t.Fatalf("lone CR shown as an ending or raw:\n%q", got)
	}
}

func TestUnifiedEscapesText(t *testing.T) {
	got := diffFile("f", []byte("a\n"), []byte("x\x1b[2Ky\n"), true, true).Unified(1)
	if strings.Contains(got, "\x1b") || !strings.Contains(got, `+x\x1b[2Ky`+"\n") {
		t.Fatalf("text not escaped:\n%q", got)
	}
}

// Hunks gives the same blocks as the @@ headers Unified writes.
func TestHunksMatchHeaders(t *testing.T) {
	old := strings.Repeat("same\n", 3) + "a\n" + strings.Repeat("same\n", 6) + "b\n"
	cur := strings.Repeat("same\n", 3) + "A\nX\n" + strings.Repeat("same\n", 6)
	for _, ctx := range []int{0, 1, 3} {
		f := diffFile("f", []byte(old), []byte(cur), true, true)
		var want []string
		for _, l := range strings.Split(f.Unified(ctx), "\n") {
			if strings.HasPrefix(l, "@@ ") {
				want = append(want, l)
			}
		}
		var got []string
		for _, h := range f.Hunks(ctx) {
			got = append(got, fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldN, h.NewStart, h.NewN))
		}
		if strings.Join(got, "|") != strings.Join(want, "|") || len(got) == 0 {
			t.Fatalf("context %d: Hunks %v, headers %v", ctx, got, want)
		}
	}
	if h := diffFile("f", []byte("a\x00"), []byte("b\x00"), true, true).Hunks(3); h != nil {
		t.Fatalf("binary file got hunks: %v", h)
	}
}
