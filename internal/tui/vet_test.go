package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// longView has more rows than any test screen shows; shortView fits.
func longView() app.VetView {
	var lines []app.DiffLine
	for i := 1; i <= 80; i++ {
		lines = append(lines, app.DiffLine{Op: '+', Text: fmt.Sprintf("line %d", i), EOL: "\n", NewLine: i})
	}
	return app.VetView{
		ID: "id-gamma", Key: "src-a/gamma", Type: app.Skills, Source: "src-a", Digest: "sha256-v1:" + strings.Repeat("a", 64),
		Files:    []app.FileDiff{{Path: "SKILL.md", Change: "added", Lines: lines}},
		Findings: []app.FindingView{{Gate: "static", Level: "warning", Path: "/cfg/upstream/src-a/skills/gamma/run.sh", Message: "Code file: review before install"}},
	}
}

func shortView() app.VetView {
	return app.VetView{
		ID: "id-delta", Key: "src-a/delta", Type: app.Skills, Source: "src-a", Digest: "sha256-v1:" + strings.Repeat("d", 64),
		Base:  "20261101T000000.000000000_aaaa",
		Files: []app.FileDiff{{Path: "SKILL.md", Change: "changed", Lines: []app.DiffLine{{Op: '-', Text: "old", EOL: "\n", OldLine: 1}, {Op: '+', Text: "new", EOL: "\n", NewLine: 1}}}},
	}
}

func vetFake(views ...app.VetView) *fake {
	f := newFake()
	f.vetViews = views
	for _, v := range views {
		f.finds = append(f.finds, app.FindingView{Gate: "vetted", Level: "warning", Path: "/cfg/upstream/" + v.Key, Message: v.Key + " is not approved"})
	}
	return f
}

// driveVet opens the TUI with approval on, as dotcrate on a terminal does.
func driveVet(t *testing.T, f *fake, w, h int) *harness {
	hr := drive(t, f, w, h)
	hr.m.approval = true
	return hr
}

func count(calls []string, want string) int {
	n := 0
	for _, c := range calls {
		if c == want {
			n++
		}
	}
	return n
}

func TestVetWithNothingPendingOpensNoOverlay(t *testing.T) {
	h := driveVet(t, vetFake(), 100, 30)
	h.press("V")
	if h.m.overlay != ovNone {
		t.Fatalf("overlay %d opened", h.m.overlay)
	}
	h.contains("Nothing to review: every selected vendored component is approved")
}

func TestVetShowsThePartsInOrder(t *testing.T) {
	v := shortView()
	v.Findings = []app.FindingView{{Gate: "static", Level: "warning", Path: "/cfg/upstream/src-a/skills/delta/run.sh", Message: "Code file"}}
	h := driveVet(t, vetFake(v), 120, 40)
	h.m.dirty = []string{"install.yml"}
	h.press("2", "V")
	s := h.screen()
	order := []string{"Review 1 of 1: src-a/delta (skills)", "staged edits are not included", "from upstream/src-a",
		"Changes since snapshot 20261101T000000.000000000_aaaa, the newest this ledger approves",
		"! static /cfg/upstream/src-a/skills/delta/run.sh  Code file", // the whole path, as dotcrate review prints it
		"SKILL.md  changed", "-old", "+new", "digest sha256-v1:" + strings.Repeat("d", 64)}
	at := -1
	for _, w := range order {
		i := strings.Index(s, w)
		if i < at {
			t.Fatalf("%q out of order or missing:\n%s", w, s)
		}
		at = i
	}
	refused := app.VetView{Key: "src-a/bad", Type: app.Skills, Source: "src-a", Refused: "a symlink escapes the component", Digest: "x"}
	h = driveVet(t, vetFake(refused), 120, 40)
	h.press("V")
	h.contains("from upstream/src-a", "Cannot be approved: a symlink escapes the component")
	for _, absent := range []string{"digest", "snapshot", "No file changed"} {
		if strings.Contains(h.screen(), absent) {
			t.Fatalf("refused view shows %q:\n%s", absent, h.screen())
		}
	}
}

func TestVetApprovesOnlyAfterTheEndWasOnScreen(t *testing.T) {
	f := vetFake(longView(), shortView())
	h := driveVet(t, f, 100, 30)
	h.press("V", "y")
	if count(f.calls, "Approve id-gamma") != 0 {
		t.Fatal("y approved before the end was on screen")
	}
	h.contains("scroll to the end to approve")
	h.press("G", "y", "y", "y")
	if n := count(f.calls, "Approve id-gamma"); n != 1 {
		t.Fatalf("Approve called %d times; want 1", n)
	}
	h.contains("Review 1 of 2", "Approved; n for the next component")
	h.press("n", "y") // the short view fits: y works at once
	if count(f.calls, "Approve id-delta") != 1 {
		t.Fatalf("y on a view that fits did not approve: %q", f.calls)
	}
	h.contains("every component this review listed is approved")
}

func TestVetChangingTheViewStartsItAtTheTop(t *testing.T) {
	a, b := longView(), longView()
	b.ID, b.Key = "id-b", "src-a/beta"
	f := vetFake(a, b)
	h := driveVet(t, f, 100, 30)
	h.press("V", "G", "n")
	if h.m.scroll != 0 {
		t.Fatalf("n left scroll at %d", h.m.scroll)
	}
	h.press("p", "y") // back to a view whose end was seen
	if count(f.calls, "Approve id-gamma") != 0 {
		t.Fatal("p kept the end as seen")
	}
	h.contains("scroll to the end to approve")
}

func TestVetEnterDoesNotApprove(t *testing.T) {
	f := vetFake(shortView())
	h := driveVet(t, f, 100, 30)
	h.press("V", "enter")
	if count(f.calls, "Approve id-delta") != 0 {
		t.Fatal("enter approved")
	}
}

func TestVetRefusedApprovedAndApprovalOffHaveNoY(t *testing.T) {
	refused := app.VetView{Key: "src-a/bad", Type: app.Skills, Refused: "cannot"}
	approved := shortView()
	approved.Approved = true
	f := vetFake(refused)
	f.vetViews = append(f.vetViews, approved)
	h := driveVet(t, f, 100, 30)
	h.m.openVet(f.vetViews)
	h.press("y", "n", "y")
	if count(f.calls, "Approve id-delta") != 0 || len(slices.DeleteFunc(slices.Clone(f.calls), func(c string) bool { return !strings.HasPrefix(c, "Approve") })) != 0 {
		t.Fatalf("a refused or approved view approved: %q", f.calls)
	}
	h.contains("Already approved")

	f = vetFake(shortView())
	h = drive(t, f, 100, 30) // approval off
	h.press("V", "y")
	if count(f.calls, "Approve id-delta") != 0 {
		t.Fatal("approved with approval off")
	}
	h.contains("Approval is off: dotcrate was not started on a terminal")
}

func TestVetDigestChangedReadsTheComponentAgain(t *testing.T) {
	f := vetFake(longView(), shortView())
	h := driveVet(t, f, 100, 30)
	h.press("V", "G")
	f.approveErr = fmt.Errorf("src-a/gamma: %w", app.ErrDigestChanged)
	f.vetViews[0].ID, f.vetViews[0].Digest = "id-gamma-2", "sha256-v1:"+strings.Repeat("b", 64)
	h.press("y")
	f.called(t, "Vet src-a/gamma")
	if h.m.scroll != 0 {
		t.Fatalf("the new view starts at %d, not its top", h.m.scroll)
	}
	h.contains("changed since it was shown", "scroll to the end to approve")
	h.press("y")
	if count(f.calls, "Approve id-gamma-2") != 0 {
		t.Fatal("y approved the new view before its end was on screen")
	}
	h.press("G")
	h.contains(strings.Repeat("b", 20)) // the re-read view replaced the old one
	h.press("y")
	f.called(t, "Approve id-gamma-2")

	// a failing Vet(key) leaves the old view with no y
	f = vetFake(shortView())
	h = driveVet(t, f, 100, 30)
	h.press("V")
	f.approveErr = fmt.Errorf("src-a/delta: %w", app.ErrDigestChanged)
	f.vetErr = errors.New("ledger does not parse")
	h.press("y")
	h.contains("ledger does not parse", "V starts a fresh review")
	h.press("y")
	if count(f.calls, "Approve id-delta") != 1 {
		t.Fatalf("the old view kept its y: %q", f.calls)
	}
}

func TestVetOtherApproveErrorShowsOneEscapedLine(t *testing.T) {
	f := vetFake(shortView())
	h := driveVet(t, f, 100, 30)
	h.press("V")
	f.approveErr = errors.New("write failed\r\n\x1b[2Jhere")
	h.press("y")
	got := noRawControl(t, strings.Split(h.m.render(), "\n"))
	if !strings.Contains(got, `write failed\r\n\x1b[2Jhere`) || !strings.Contains(got, "y approve") {
		t.Fatalf("footer:\n%s", got)
	}
	if h.m.vet.views[0].Approved {
		t.Fatal("a failed approval marked the view approved")
	}
}

func TestVetCtrlCWhileReading(t *testing.T) {
	for _, installFirst := range []bool{false, true} {
		f := vetFake(shortView())
		h := driveVet(t, f, 100, 30)
		if installFirst {
			f.errNext = fmt.Errorf("%w: 1 selected vendored component(s) not approved", vet.ErrUnapproved)
			h.press("i") // leaves a spent cancel function behind
		}
		f.vetBlock = make(chan struct{})
		_, cmd := h.m.Update(keyMsg("V"))
		if cmd == nil || h.m.running != "vet" {
			t.Fatal("Vet did not start")
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		_, quit := h.m.Update(keyMsg("ctrl+c"))
		if quit != nil {
			t.Fatal("ctrl+c while Vet runs quit")
		}
		if strings.Contains(h.screen(), "Cancelling") {
			t.Fatalf("installFirst=%v: footer claims to cancel:\n%s", installFirst, h.screen())
		}
		close(f.vetBlock)
		select {
		case msg := <-done:
			h.m.Update(msg)
		case <-time.After(5 * time.Second):
			t.Fatal("Vet did not return")
		}
		if h.m.overlay != ovVet || h.quit {
			t.Fatalf("after Vet: overlay %d, quit %v", h.m.overlay, h.quit)
		}
	}
}

func TestVetResizeCanBringTheEndIntoView(t *testing.T) {
	f := vetFake(longView())
	h := driveVet(t, f, 100, 30)
	h.press("V", "y")
	h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 200})
	h.press("y")
	if count(f.calls, "Approve id-gamma") != 1 {
		t.Fatalf("y after a resize that shows the end: %q", f.calls)
	}

	h = driveVet(t, vetFake(longView()), 100, 30)
	h.press("V", "G")
	atEnd := h.screen()
	h.press("k")
	if h.screen() == atEnd {
		t.Fatal("k after G did not move the view up at once")
	}
}

func TestRunLogOffersTheReviewAfterARefusal(t *testing.T) {
	repo := t.TempDir()
	for p, c := range map[string]string{
		"upstream/src/skills/theirs/SKILL.md": "---\nname: theirs\ndescription: d\n---\n",
		"install.yml":                         "runtimes:\n  claude:\n    skills: [theirs]\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gateErr := vet.Gate(plan.Config{RepoRoot: repo})
	if !app.IsUnapproved(gateErr) {
		t.Fatalf("gate error %v", gateErr)
	}
	for _, verb := range []string{"i"} {
		f := vetFake(shortView())
		f.errNext = gateErr
		h := driveVet(t, f, 80, 30)
		h.press(verb)
		h.contains("Install refused: vendored components not approved", "V review")
		h.press("V")
		if h.m.overlay != ovVet {
			t.Fatalf("%s: V from the run log did not open the review", verb)
		}
	}
}

func TestVetEscapesEveryField(t *testing.T) {
	v := app.VetView{
		ID: "id", Key: "src-a/k\x1b[8m\r\n", Type: app.Skills, Source: "src\r-a", Base: "snap\x1b[2J",
		Digest:   "sha256-v1:x",
		Findings: []app.FindingView{{Gate: "static", Level: "warning", Path: "/cfg/p\x1b[31m", Message: "msg\r\nnext \u202e\xff"}},
		Files:    []app.FileDiff{{Path: "f\x1b[8m", Change: "added", Lines: []app.DiffLine{{Op: '+', Text: "x\x1b[31m\ry", EOL: "\n", NewLine: 1}}}},
	}
	h := driveVet(t, vetFake(v), 140, 40)
	h.press("V")
	got := noRawControl(t, strings.Split(h.m.render(), "\n"))
	for _, want := range []string{`k\x1b[8m\r\n`, `src\r-a`, `snap\x1b[2J`, `p\x1b[31m`, `msg`, `next \u202e\xff`, `f\x1b[8m`, `x\x1b[31m\ry`} {
		if !strings.Contains(got, want) {
			t.Errorf("review lacks %q:\n%s", want, got)
		}
	}
	refused := app.VetView{Key: "src-a/r", Type: app.Skills, Refused: "bad\r\nline \x1b[8m"}
	h = driveVet(t, vetFake(refused), 140, 40)
	h.press("V")
	got = noRawControl(t, strings.Split(h.m.render(), "\n"))
	if !strings.Contains(got, `line \x1b[8m`) {
		t.Errorf("refusal not escaped:\n%s", got)
	}
}

func TestVetMessageKeepsTheHint(t *testing.T) {
	h := driveVet(t, vetFake(longView()), 100, 30)
	h.press("V")
	h.m.say("some message")
	h.contains("some message", "scroll to the end to approve")
}

func TestVetGateBarDropsVettedAfterApproval(t *testing.T) {
	f := vetFake(shortView())
	h := driveVet(t, f, 140, 40)
	h.press("4")
	h.contains("! vetted 1")
	h.press("V", "y", "esc")
	h.contains("Approved 1; every component this review listed is approved")
	if strings.Contains(h.screen(), "vetted 1") {
		t.Fatalf("gate bar still counts vetted:\n%s", h.screen())
	}
}

func TestVetEscSaysWhatIsLeft(t *testing.T) {
	h := driveVet(t, vetFake(shortView(), longView()), 140, 40)
	h.press("V", "y", "esc")
	h.contains("Approved 1; 1 not approved, install refuses them until they are")
}

// While Vet runs in its goroutine the screen must not call the facade: a
// session is not safe for concurrent use. After a refused install the
// pane cache is empty, so the tabs would read on the next frame.
func TestVetReadingDrawsNoFacadeCall(t *testing.T) {
	for _, tab := range []string{"1", "2", "3", "4", "5"} {
		f := vetFake(shortView())
		f.errNext = fmt.Errorf("%w: 1 selected vendored component(s) not approved", vet.ErrUnapproved)
		h := driveVet(t, f, 140, 40)
		h.press(tab, "enter", "i")
		_, cmd := h.m.Update(keyMsg("V")) // Vet starts; its command is not run
		if cmd == nil || h.m.running != "vet" {
			t.Fatal("Vet did not start")
		}
		before := f.reads
		h.contains("Reading vendored components…")
		if f.reads != before {
			t.Fatalf("tab %s: drawing the screen while Vet runs called the facade %d times", tab, f.reads-before)
		}
		h.exec(cmd)
		if h.m.overlay != ovVet {
			t.Fatalf("tab %s: the review did not open", tab)
		}
	}
}

// Vet(key) returns every type that shares the key: only the view of the
// approved type is replaced; with no match it is dropped.
func TestVetDigestChangedReplacesOnlyTheMatchingType(t *testing.T) {
	skill, hook := shortView(), shortView()
	hook.ID, hook.Type, hook.Digest = "id-hook", app.Hooks, "sha256-v1:hook"
	f := vetFake(skill, hook)
	h := driveVet(t, f, 100, 30)
	h.press("V", "n") // the hook view
	f.approveErr = fmt.Errorf("x: %w", app.ErrDigestChanged)
	f.vetViews[1].Digest = "sha256-v1:hook2"
	h.press("y")
	if h.m.vet.views[1].Digest != "sha256-v1:hook2" || h.m.vet.views[0].Digest != skill.Digest || h.m.vet.cur != 1 {
		t.Fatalf("views after re-read: %+v", h.m.vet.views)
	}

	// no view of that type comes back: it is dropped, the rest stays
	f = vetFake(skill, hook)
	h = driveVet(t, f, 100, 30)
	h.press("V", "n")
	f.approveErr = fmt.Errorf("x: %w", app.ErrDigestChanged)
	f.vetViews = f.vetViews[:1]
	h.press("y")
	if len(h.m.vet.views) != 1 || h.m.vet.views[0].Type != app.Skills || h.m.overlay != ovVet {
		t.Fatalf("after the hook view was dropped: %+v, overlay %d", h.m.vet.views, h.m.overlay)
	}
	h.press("y")
	f.called(t, "Approve id-delta")
}

func TestVetUnknownReviewStartsOver(t *testing.T) {
	f := vetFake(shortView())
	h := driveVet(t, f, 100, 30)
	h.press("V")
	f.approveErr = app.ErrUnknownReview
	h.press("y")
	if count(f.calls, "Vet ") != 2 || h.m.overlay != ovVet || h.m.vet.views[0].Approved {
		t.Fatalf("after ErrUnknownReview: calls %q, overlay %d", f.calls, h.m.overlay)
	}
}

// On a terminal smaller than the smallest screen dotcrate draws, the last row
// can be cut off by the terminal itself, so y waits for a bigger window.
func TestVetNeverSeesTheEndOnATooSmallTerminal(t *testing.T) {
	for _, size := range [][2]int{{100, 8}, {5, 30}} {
		f := vetFake(shortView())
		h := driveVet(t, f, size[0], size[1])
		h.press("V", "G", "y")
		if count(f.calls, "Approve id-delta") != 0 {
			t.Fatalf("%dx%d: y approved on a terminal too small to show the whole screen", size[0], size[1])
		}
		h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
		h.press("y")
		if count(f.calls, "Approve id-delta") != 1 {
			t.Fatalf("%dx%d: y did not work after the window grew", size[0], size[1])
		}
	}
}
