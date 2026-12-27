package tui

import (
	"errors"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
)

// noRawControl fails when a row holds one of the content's escape
// sequences (ansi.Strip would hide them) or, styling stripped, an escape
// byte, CR or LF.
func noRawControl(t *testing.T, rows []string) string {
	t.Helper()
	var plain []string
	for _, r := range rows {
		for _, seq := range []string{"\x1b[8m", "\x1b[2J", "\x1b[31m"} {
			if strings.Contains(r, seq) {
				t.Fatalf("row holds the raw sequence %q: %q", seq, r)
			}
		}
		p := ansi.Strip(r)
		if strings.ContainsAny(p, "\x1b\r\n") {
			t.Fatalf("row holds a raw escape, CR or LF: %q", p)
		}
		plain = append(plain, p)
	}
	return strings.Join(plain, "\n")
}

func hostileDiff() app.DiffView {
	return app.DiffView{Old: "snap\x1b[8m", Files: []app.FileDiff{{
		Path: "evil\r\n\x1b[2J.md", Change: "changed",
		Lines: []app.DiffLine{
			{Op: '-', Text: "old \x1b[31mred", EOL: "\n", OldLine: 1},
			{Op: '+', Text: "new\rhidden \u202e bidi \xff", EOL: "\n", NewLine: 1},
		},
	}}}
}

func TestDiffLinesEscapesContent(t *testing.T) {
	d := hostileDiff()
	got := noRawControl(t, diffLines(d, "snapshot "+d.Old, "now\r"))
	for _, want := range []string{`old \x1b[31mred`, `new\rhidden \u202e bidi \xff`, `snapshot snap\x1b[8m`, `now\r`} {
		if !strings.Contains(got, want) {
			t.Errorf("diff lacks %q:\n%s", want, got)
		}
	}
	d.Files = append(d.Files, app.FileDiff{Path: "b\x1b[8m", Change: "added", Lines: []app.DiffLine{{Op: '+', Text: "x", EOL: "\n", NewLine: 1}}})
	got = noRawControl(t, diffLines(d, "a", "b"))
	if !strings.Contains(got, `evil\r\n\x1b[2J.md  changed`) || !strings.Contains(got, `b\x1b[8m  added`) {
		t.Errorf("file paths not escaped:\n%s", got)
	}
}

func TestSourcesPaneEscapesTheUpstreamDiff(t *testing.T) {
	f := newFake()
	f.upDiff = hostileDiff()
	h := drive(t, f, 140, 40)
	h.press("5", "enter")
	got := noRawControl(t, strings.Split(h.m.render(), "\n"))
	if !strings.Contains(got, `new\rhidden`) || !strings.Contains(got, `snap\x1b[8m`) {
		t.Fatalf("Sources review lacks the escaped line:\n%s", got)
	}
}

func TestDiffLinesShowsLineEndings(t *testing.T) {
	crlf := app.DiffView{Files: []app.FileDiff{{Path: "a.md", Change: "changed", Lines: []app.DiffLine{
		{Op: '-', Text: "same", EOL: "\n", OldLine: 1},
		{Op: '+', Text: "same", EOL: "\r\n", NewLine: 1},
	}}}}
	got := noRawControl(t, diffLines(crlf, "a", "b"))
	if !strings.Contains(got, "+same␍") || strings.Contains(got, "-same␍") || strings.Contains(got, `\r`) {
		t.Errorf("LF to CRLF not visible:\n%s", got)
	}
	lone := app.DiffView{Files: []app.FileDiff{{Path: "a.md", Change: "added", Lines: []app.DiffLine{
		{Op: '+', Text: "last\r", EOL: "", NewLine: 1},
	}}}}
	got = noRawControl(t, diffLines(lone, "a", "b"))
	if !strings.Contains(got, `+last\r`) || !strings.Contains(got, `\ No newline at end of file`) || strings.Contains(got, "␍") {
		t.Errorf("a lone CR at the end reads as a CRLF ending:\n%s", got)
	}
}

func TestDiffLinesShowsBinarySides(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	d := app.DiffView{Files: []app.FileDiff{
		{Path: "img.png", Change: "added", Binary: true, NewSize: 42, NewSHA256: hash},
		{Path: "was.bin", Change: "changed", OldSize: 7, OldSHA256: hash, Lines: []app.DiffLine{{Op: '+', Text: "text", EOL: "\n", NewLine: 1}}},
	}}
	got := noRawControl(t, diffLines(d, "a", "b"))
	for _, want := range []string{"binary file: (none) -> 42 bytes, sha256 " + hash, "was binary: 7 bytes, sha256 " + hash + "; now text:"} {
		if !strings.Contains(got, want) {
			t.Errorf("diff lacks %q:\n%s", want, got)
		}
	}
}

func TestRunLogHasNoRawCRFromAnError(t *testing.T) {
	m := New(newFake())
	m.report, m.repErr = &app.Report{Verb: "install", Failed: true}, errors.New("install refused: 1 not approved:\r\n  src/a\r (skills)")
	got := noRawControl(t, m.logView(100, 20))
	if !strings.Contains(got, "src/a\\r (skills)") {
		t.Fatalf("run log lacks the escaped component line:\n%s", got)
	}
}

func TestFooterErrorIsOneEscapedLine(t *testing.T) {
	m := New(newFake())
	m.fail(errors.New("bad\x1b[2Jthing\r\nmore"))
	if strings.ContainsAny(m.msg, "\x1b\r\n") || !strings.Contains(m.msg, `bad\x1b[2Jthing\r\nmore`) {
		t.Fatalf("footer message %q", m.msg)
	}
	m.fail(errors.Join(app.ErrLocked, errors.New("held by\npid 1\x1b[8m")))
	if strings.ContainsAny(m.msg, "\x1b\r\n") {
		t.Fatalf("lock message %q", m.msg)
	}
}

func TestWrapLinesKeepsEveryCellAndItsColour(t *testing.T) {
	const w = 20
	long := "+" + strings.Repeat("x", 18) + "  y" + "\tz" + strings.Repeat("界", 12)
	rows := wrapLines([]row{{text: long, st: &stOK}, {text: "+" + strings.Repeat("c", w-1), st: &stOK, cr: true}}, w)
	var lines []string // the logical lines, continuation rows joined back
	cont := 0
	for i, r := range rows {
		p := ansi.Strip(r)
		if n := ansi.StringWidth(p); n > w || strings.Contains(p, "…") {
			t.Fatalf("row %d is %d cells or cut: %q", i, n, p)
		}
		// every row of a + line carries the colour and ends it before the frame
		body := strings.TrimPrefix(r, stDim.Render("↪ "))
		if !strings.HasPrefix(body, "\x1b[") || !strings.HasSuffix(r, "m") {
			t.Errorf("row %d does not carry its colour: %q", i, r)
		}
		if rest, ok := strings.CutPrefix(p, "↪ "); ok && i > 0 {
			cont++
			lines[len(lines)-1] += rest
			continue
		}
		lines = append(lines, p)
	}
	// the tab sits at cell 22 and runs to the stop at 24
	want := []string{strings.Replace(long, "\t", "  ", 1), "+" + strings.Repeat("c", w-1) + "␍"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("wrapped text\n got %q\nwant %q", lines, want)
	}
	if cont < 3 {
		t.Errorf("%d continuation rows; want ↪ rows for both long lines", cont)
	}
}

func TestWrapLinesOnANarrowPane(t *testing.T) {
	for _, w := range []int{2, 3, 4} {
		for _, r := range wrapLines([]row{{text: "界界界ab", cr: true}}, w) {
			if n := ansi.StringWidth(ansi.Strip(r)); n > w {
				t.Fatalf("row %q is %d cells on a %d-cell pane", ansi.Strip(r), n, w)
			}
		}
	}
}

func TestGateBarShowsVetted(t *testing.T) {
	f := newFake()
	f.finds = append(f.finds, app.FindingView{Gate: "vetted", Level: "warning", Path: "/cfg/upstream/src-a/skills/gamma", Message: "src-a/gamma is not approved"})
	h := drive(t, f, 80, 30)
	h.press("4")
	h.contains("! vetted 1")
}

// A call with no cancel function (Vet) runs under the busy guard too:
// ctrl+c neither panics, nor quits, nor claims to cancel it.
func TestBusyGuardWithoutCancel(t *testing.T) {
	h := drive(t, newFake(), 100, 30)
	h.m.running, h.m.cancel = "vet", nil
	if strings.Contains(h.screen(), "ctrl+c cancel") {
		t.Fatal("the footer offers ctrl+c cancel for a call that cannot be cancelled")
	}
	_, cmd := h.m.Update(keyMsg("ctrl+c"))
	if cmd != nil || h.m.ending {
		t.Fatalf("ctrl+c on an uncancellable call: cmd %v, ending %v", cmd != nil, h.m.ending)
	}
	h.contains("Reading vendored components…", "runs to its end")
	if strings.Contains(h.screen(), "Cancelling") {
		t.Fatal("footer claims to cancel")
	}
}

// The cell space toggles is reverse video: the selected-row fill is a
// background colour, which NO_COLOR drops.
func TestMatrixCursorCellIsReverseVideo(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("2")
	if !strings.Contains(h.m.render(), "\x1b[7m") {
		t.Fatal("the focused matrix cell is not reverse video")
	}
}

// The terminal's reported background picks the palette, and cached panes
// are redrawn in it.
func TestBackgroundColourPicksThePalette(t *testing.T) {
	t.Cleanup(func() { setTheme(true) })
	h := drive(t, newFake(), 140, 40)
	h.press("3", "j")                // a verdict row: its detail pane is cached
	lightAccent := "38;2;27;108;128" // #1b6c80, the accent on a light ground
	if strings.Contains(h.m.render(), lightAccent) {
		t.Fatal("the dark default already draws the light accent")
	}
	if len(h.m.cache) == 0 {
		t.Fatal("no detail pane was cached")
	}
	h.m.Update(tea.BackgroundColorMsg{Color: color.White})
	if len(h.m.cache) != 0 {
		t.Fatal("panes cached in the dark palette survived the switch")
	}
	if !strings.Contains(h.m.render(), lightAccent) {
		t.Fatal("a light background did not switch to the light palette")
	}
}

// A list with no room still shows its cursor row: a window of zero rows
// once returned the whole list, and the box showed only the first.
func TestWindowWithoutRoomShowsTheCursor(t *testing.T) {
	if s, e := window(5, 3, 0); s > 3 || e <= 3 {
		t.Fatalf("window(5, 3, 0) = %d, %d", s, e)
	}
	f := newFake()
	f.finds = append(f.finds, app.FindingView{Gate: "static", Level: "warning", Path: "skills/beta", Message: "second finding"})
	h := drive(t, f, 60, 14)
	h.press("4", "j")
	h.contains("second finding")
}

// Help scrolls when its keys do not fit.
func TestHelpScrollsToItsLastKey(t *testing.T) {
	h := drive(t, newFake(), 80, 16)
	h.press("2", "?")
	if strings.Contains(h.screen(), "rename the component") {
		t.Fatal("help fits on 16 rows; the test needs one it does not fit")
	}
	for range 30 {
		h.press("j")
	}
	h.contains("rename the component")
	h.press("k") // scrolling back starts at once, not after the extra presses
	if h.m.scroll >= 29 {
		t.Fatalf("scroll ran past the end: %d", h.m.scroll)
	}
}

// The review's rows are drawn in the palette the terminal reports.
func TestBackgroundColourRedrawsTheReview(t *testing.T) {
	t.Cleanup(func() { setTheme(true) })
	h := driveVet(t, vetFake(shortView()), 140, 40)
	h.press("V")
	lightOK := "38;2;30;123;79" // #1e7b4f
	if strings.Contains(h.m.render(), lightOK) {
		t.Fatal("the dark default already draws the light green")
	}
	h.m.Update(tea.BackgroundColorMsg{Color: color.White})
	if !strings.Contains(lineWith(h.m.render(), "+new"), lightOK) {
		t.Fatal("the review's added line kept the dark palette")
	}
}
