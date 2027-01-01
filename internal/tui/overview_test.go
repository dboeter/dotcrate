package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
)

// The TUI opens on the Overview, which answers two questions: is the
// config installed everywhere, and what next.
func TestOverviewIsTheLandingTabAndAnswersFirst(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	if h.m.tab != tabOverview {
		t.Fatalf("landing tab %d", h.m.tab)
	}
	h.contains("2 of 3 installed files differ from the plan.")
}

func TestOverviewRoutesEachRuntime(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.contains("What goes where", "Runtime", "Skills", "Agent definitions", "Files")
	rows := map[string][]string{
		"claude": {"3 of 3", "1 of 1", "2 differ"},
		"codex":  {"1 of 3", "In sync"},
	}
	for rt, want := range rows {
		line := lineWith(h.screen(), "  "+rt+" ")
		for _, w := range want {
			if !strings.Contains(line, w) {
				t.Errorf("%s row lacks %q: %q", rt, w, line)
			}
		}
	}
	// codex does not take agent definitions: a dash, not a zero
	if line := lineWith(h.screen(), "  codex "); strings.Contains(line, "0 of 1") || !strings.Contains(line, "–") {
		t.Errorf("codex agents cell: %q", line)
	}
}

func TestOverviewListsSourcesChecksAndLastRun(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.contains("Sources", "src-a", "v1", "aaaaaaa", "Checks", "static", "No verb has run in this session.")
	h.press("i") // no staged edits: install runs straight away
	h.press("esc", "1")
	h.contains("Last run", "install  ✓ done")
}

func TestOverviewEnterOpensWhereTheWorkIsDone(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.contains("Needs you", "2 installed files differ from the", "drifted.") // wrapped in the side pane
	h.press("enter")
	if h.m.tab != tabStatus {
		t.Fatalf("enter on the drift item opened tab %d", h.m.tab)
	}
}

func TestOverviewPutsStagedEditsFirstAndEnterAsksToSave(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "space", "1")
	h.contains("Staged edits in install.yml are not saved.")
	h.press("enter")
	if h.m.overlay != ovSave {
		t.Fatalf("enter on the staged-edits item opened overlay %d", h.m.overlay)
	}
}

func TestOverviewSendsUnapprovedComponentsToTheReview(t *testing.T) {
	f := vetFake(shortView())
	f.finds = f.finds[1:] // only the vetted warning
	h := driveVet(t, f, 140, 40)
	h.contains("1 vendored component waits for approval: install refuses it.")
	h.press("enter")
	if h.m.overlay != ovVet {
		t.Fatalf("enter on the approval item opened overlay %d", h.m.overlay)
	}
}

func TestOverviewWithNothingToDoSaysSo(t *testing.T) {
	f := newFake()
	f.finds = nil
	for i := range f.verdicts {
		f.verdicts[i].Code = "OK"
	}
	h := drive(t, f, 140, 40)
	h.contains("All 3 installed files match the plan.", "Nothing needs you.")
	h.press("enter") // nothing to open
	if h.m.tab != tabOverview {
		t.Fatalf("enter with nothing to do moved to tab %d", h.m.tab)
	}
}

func TestOverviewEscapesNamesFromTheConfig(t *testing.T) {
	f := newFake()
	f.sources = append(f.sources, app.SourceView{Name: "evil\x1b[31m", Ref: "main", Unpinned: true})
	h := drive(t, f, 140, 40)
	if strings.Contains(h.m.render(), "evil\x1b[31m") {
		t.Fatal("a source name reached the screen unescaped")
	}
}

// lineWith is the first screen line holding s.
func lineWith(screen, s string) string {
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// With What goes where shorter than Needs you and Last run, the panes
// beside it keep their column.
func TestOverviewPanesKeepTheirColumns(t *testing.T) {
	h := drive(t, newFake(), 150, 40)
	col := -1
	for _, l := range strings.Split(h.screen(), "\n") {
		if i := strings.Index(l, "No verb has run in this session."); i >= 0 {
			col = i
		}
	}
	needs := strings.Index(lineWith(h.screen(), "Needs you"), "Needs you")
	if col < 0 || col != needs {
		t.Fatalf("Last run's text at column %d, Needs you at %d:\n%s", col, needs, h.screen())
	}
}

// On a short terminal the stacked Overview drops its bars first, then
// scrolls: no pane is out of reach.
func TestOverviewScrollsOnAShortTerminal(t *testing.T) {
	f := newFake()
	for i := range f.rts { // an absent runtime keeps a row; these take none
		f.rts[i].Installed = true
	}
	h := drive(t, f, 80, 20)
	h.contains("pgdn/pgup more")
	if strings.Contains(h.screen(), "Checks") {
		t.Fatal("Checks fits on 20 rows; the test needs a screen it does not fit")
	}
	h.press("pgdown")
	h.contains("Checks", "static")
}

func TestOverviewLastRunSaysHowTheRunEnded(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, "install  ✓ done"},
		{errors.New("boom"), "install  ✗ failed"},
		{context.Canceled, "install  − cancelled"},
	} {
		h := drive(t, newFake(), 150, 40)
		h.m.running = "install"
		h.m.Update(runDone{rep: app.Report{Verb: "install"}, err: c.err})
		h.press("esc", "1")
		h.contains("Last run", c.want)
	}
}

// A lock pin is config data too: it reaches no screen raw.
func TestSourcePinsAreEscaped(t *testing.T) {
	f := newFake()
	f.sources = append(f.sources, app.SourceView{Name: "src-b", Ref: "main", Pin: "\nFAKE\x1b[8mX"})
	h := drive(t, f, 140, 40)
	for _, tab := range []string{"1", "5"} {
		h.press(tab)
		if s := h.m.render(); strings.Contains(s, "\x1b[8m") || strings.Contains(s, "\nFAKE") {
			t.Fatalf("tab %s draws a pin unescaped", tab)
		}
	}
}

// Moving through Needs you on a short terminal scrolls the highlighted
// item into view: enter never opens an item the screen does not show.
func TestOverviewCursorStaysOnScreen(t *testing.T) {
	for _, w := range []int{60, 40} { // at 40 the lede wraps onto two rows
		overviewCursorStaysOnScreen(t, w)
	}
}

func overviewCursorStaysOnScreen(t *testing.T, w int) {
	f := newFake()
	f.finds = append(f.finds, app.FindingView{Gate: "static", Level: "error", Path: "skills/x", Message: "bad"})
	f.sources = append(f.sources, app.SourceView{Name: "src-b", Ref: "main", Unpinned: true})
	h := drive(t, f, w, 13)
	h.press("2", "space", "1")
	n := len(h.m.needs())
	if n < 4 {
		t.Fatalf("the test needs at least 4 items, has %d", n)
	}
	for i := 0; i < n; i++ {
		if !strings.Contains(h.screen(), "›") {
			t.Fatalf("item %d of %d is highlighted off screen:\n%s", i, n, h.screen())
		}
		h.press("j")
	}
	for i := 0; i < n; i++ {
		h.press("k")
		if !strings.Contains(h.screen(), "›") {
			t.Fatalf("moving up, item %d is highlighted off screen:\n%s", n-2-i, h.screen())
		}
	}
}

// Dropping the bars on a short terminal keeps the mark of a runtime that
// is not on this machine.
func TestCompactOverviewKeepsAbsentRuntimes(t *testing.T) {
	f := newFake()
	f.rts[1].Installed = false
	f.rts[0].Installed = true
	h := drive(t, f, 80, 20)
	if !strings.Contains(h.screen(), "pgdn/pgup more") {
		t.Fatal("the test needs the compact layout")
	}
	h.contains("not installed")
}

// The Sources tab's other panes escape config and upstream text too: the
// review title, the overrides and the change list.
func TestSourcesTabEscapesEveryPane(t *testing.T) {
	f := newFake()
	f.sources = []app.SourceView{{Name: "evil\x1b[8mX", Ref: "main", Pin: "aaaaaaa"}}
	f.overrides = []app.OverrideView{{Key: "k\x1b[8mX", Installed: "i\x1b[8mX"}}
	h := drive(t, f, 140, 40)
	h.press("5")
	if strings.Contains(h.m.render(), "\x1b[8m") {
		t.Fatal("an override reached the screen unescaped")
	}
	h.press("enter")
	if strings.Contains(h.m.render(), "\x1b[8m") {
		t.Fatal("the review title reached the screen unescaped")
	}
	for _, c := range []app.ChangeView{
		{Kind: "added", Path: "p\x1b[8mX"},
		{Kind: "pin", Path: "src", Old: "o\x1b[8mX", New: "n\x1b[8mX"},
	} {
		if strings.Contains(changeLine(c), "\x1b") {
			t.Fatalf("changeLine(%+v) holds a raw escape", c)
		}
	}
}

// The lede wraps on a narrow terminal instead of running off the screen.
func TestOverviewLedeWraps(t *testing.T) {
	f := newFake()
	f.verdicts, f.finds = nil, nil
	h := drive(t, f, 60, 30)
	h.contains("2 Components.")
	h.m.planErr = "boom"
	h.contains("until it does.")
	if l := lineWith(h.m.render(), "until it does."); !strings.Contains(l, "\x1b[38;2;") {
		t.Fatalf("the lede's second row lost its colour: %q", l)
	}
	for _, l := range strings.Split(h.screen(), "\n") {
		if ansi.StringWidth(l) > 60 {
			t.Fatalf("a row is wider than the terminal: %q", l)
		}
	}
}
