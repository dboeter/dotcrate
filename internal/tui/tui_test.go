package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/flock"
)

func TestShellShowsCountsTabsAndUnsavedBadge(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	// a tab carries a count when something in it needs doing
	h.contains("DotCrate", "/cfg", "repo lock: free", "Status 2", "Plan & check 1")
	if strings.Contains(h.screen(), "unsaved") {
		t.Fatal("clean session shows the unsaved badge")
	}
	h.press("2", "space") // exclude alpha on claude
	h.contains("● unsaved: install.yml")
	if h.m.tab != tabComponents {
		t.Fatalf("tab %d after 2", h.m.tab)
	}
}

func TestStatusGroupsAttentionFirstAndFoldsOK(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("3") // Status
	// the group row names the directory its rows share, once
	h.contains("Needs attention: 2 of 3", "▾ claude", filepath.FromSlash("~/.claude/skills/"), "~ DRIFTED  "+filepath.FromSlash("alpha/SKILL.md"), "▸ codex")
	if strings.Contains(h.screen(), "✓ OK") {
		t.Fatal("an all-OK group starts expanded")
	}
	h.press("j", "j", "j", "enter") // codex group
	h.contains("▸ 1 OK")
	h.press("j", "enter")
	h.contains("✓ OK       SKILL.md")
}

func TestAdoptOnlyForDriftedOwnFiles(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("3")           // Status
	h.press("j", "j", "a") // the vendored gamma row
	h.contains("Adopt unavailable", "machine-managed")
	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "Adopt") }) {
		t.Fatal("adopt reached the facade for a vendored file")
	}
	h.press("k", "a") // own alpha
	f.called(t, "Adopt /h/.claude/skills/alpha/SKILL.md")
	h.contains("Adopted skills/x/SKILL.md.")
}

func TestRestoreNeedsAPickedBackup(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("3") // Status
	h.press("j", "b")
	h.contains("pick a backup with [ or ] first")
	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "Restore") }) {
		t.Fatal("restore reached the facade with no backup picked")
	}
}

func TestRestoreWritesThePickedGeneration(t *testing.T) {
	f := newFake()
	dest := "/h/.claude/skills/alpha/SKILL.md"
	f.backups = map[string][]string{dest: {"20261101T000000.000000000", "20261102T000000.000000000"}}
	h := drive(t, f, 140, 40)
	h.press("3")      // Status
	h.press("j", "]") // backup 1 of 2: the newest
	h.contains("backup 1 of 2, 20261102T000000.000000000", "b  Restore: write this backup")
	h.press("b")
	f.called(t, "Restore "+dest+" 20261102T000000.000000000")
	h.contains("Restored 20261102T000000.000000000", "installed vs plan")
	h.press("]", "]", "b") // backup 2 of 2: the oldest
	f.called(t, "Restore "+dest+" 20261101T000000.000000000")
}

// A backup taken elsewhere after the pick shifts every number; b still
// restores the generation that was shown, never its new neighbour.
func TestRestoreWritesTheShownGenerationAfterBackupsShift(t *testing.T) {
	f := newFake()
	dest := "/h/.claude/skills/alpha/SKILL.md"
	f.backups = map[string][]string{dest: {"20261101T000000.000000000", "20261102T000000.000000000"}}
	h := drive(t, f, 140, 40)
	h.press("3") // Status
	h.press("j", "]")
	h.contains("backup 1 of 2, 20261102T000000.000000000")
	f.backups[dest] = append(f.backups[dest], "20261103T000000.000000000") // another dotcrate install
	h.press("b")
	f.called(t, "Restore "+dest+" 20261102T000000.000000000")
}

// A refresh after another install took a backup keeps showing, and
// restoring, the generation that was picked.
func TestRestoreShowsThePickedGenerationAfterRefresh(t *testing.T) {
	f := newFake()
	dest := "/h/.claude/skills/alpha/SKILL.md"
	f.backups = map[string][]string{dest: {"20261101T000000.000000000", "20261102T000000.000000000"}}
	h := drive(t, f, 140, 40)
	h.press("3") // Status
	h.press("j", "]")
	f.backups[dest] = append(f.backups[dest], "20261103T000000.000000000")
	h.press("c")
	h.contains("backup 2 of 3, 20261102T000000.000000000")
	h.press("b")
	f.called(t, "Restore "+dest+" 20261102T000000.000000000")
}

func TestMatrixToggleAndSelectAll(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2")
	h.contains("Skills: 3", "beta2 *", "selected")
	if line := lineWith(h.screen(), "selected"); !strings.Contains(line, "3/3") || !strings.Contains(line, "1/3") {
		t.Errorf("selected row lacks the counts 3/3 and 1/3: %q", line)
	}
	h.press("space")
	f.called(t, "Toggle claude skills alpha false")
	h.press("j", "l", "space") // beta2 on codex: excluded from the literal list
	f.called(t, "Toggle codex skills beta2 true")
	h.press("m") // codex: select the whole column
	f.called(t, "SetExclude codex skills []")
	h.contains("Every one of the skills is selected on codex")
}

func TestMatrixDeselectLastUnderAllClearsList(t *testing.T) {
	f := newFake()
	// Leave only alpha included on claude (which uses mode "all").
	for i := range f.comps {
		if f.comps[i].Type == app.Skills && f.comps[i].Name != "alpha" {
			f.comps[i].Runtimes["claude"] = app.Excluded
		}
	}
	h := drive(t, f, 140, 40)
	h.press("2", "space")
	f.called(t, "SetList claude skills []")
	h.contains("Deselected alpha on claude")
}

func TestMatrixTypeSwitchAndFilter(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("2", "t")
	h.contains("Agent definitions: 1", "helper", "n/a")
	h.press("t")
	h.contains("Hooks: ")
	h.press("t", "/")
	h.type_("gam")
	h.contains("Skills: 1", "filter: gam")
	h.press("esc")
	h.contains("Skills: 3")
}

func TestPreviewReadsThroughFacade(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("2")
	h.contains("# Alpha body")
}

func TestRenameStagesOverride(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "r")
	for range "alpha" {
		h.press("backspace")
	}
	h.type_("alpha-x")
	h.press("enter")
	f.called(t, "SetOverride own/alpha=alpha-x")
}

func TestInstallWithUnsavedEditsSavesFirst(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "space", "i")
	h.contains("Save and install?", "Save install.yml and install")
	if slices.Contains(f.calls, "Save") {
		t.Fatal("saved before confirmation")
	}
	h.press("enter")
	f.called(t, "Save", "Run install")
	if i, j := slices.Index(f.calls, "Save"), slices.Index(f.calls, "Run install"); i > j {
		t.Fatalf("ran before saving: %q", f.calls)
	}
	h.contains("Installed: 1 of 3 destinations match the plan.")
}

func TestSaveOverlayCancelWritesNothing(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "space", "w")
	h.contains("Save?", "install.yml  +1 −0")
	h.press("esc")
	if slices.Contains(f.calls, "Save") {
		t.Fatal("esc saved")
	}
	h.press("w", "enter")
	f.called(t, "Save")
	h.contains("Saved install.yml.")
}

func TestSaveRefusedWhenChangedOnDisk(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "space", "w")
	f.errNext = fmt.Errorf("install.yml: %w", app.ErrChangedOnDisk)
	h.press("enter")
	h.contains("Nothing was written", "Press D to discard")
	h.press("D", "y")
	f.called(t, "Discard")
}

func TestQuitPromptsWhenDirty(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("q")
	if !h.quit {
		t.Fatal("clean session did not quit")
	}
	h = drive(t, newFake(), 140, 40)
	h.press("2", "space", "q")
	if h.quit {
		t.Fatal("quit without asking")
	}
	h.contains("Quit with unsaved changes?", "s  Save and quit")
	h.press("esc", "q", "d")
	if !h.quit {
		t.Fatal("discard and quit did not quit")
	}
}

func TestQuitSaveSavesThenQuits(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "space", "q", "s", "enter")
	f.called(t, "Save")
	if !h.quit {
		t.Fatal("save and quit did not quit")
	}
}

func TestUninstallOnlyOnY(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("X")
	h.contains("Uninstall everything dotcrate installed?", "Removes 3 files from claude, codex.")
	h.press("enter")
	if slices.Contains(f.calls, "Run uninstall") {
		t.Fatal("enter confirmed uninstall")
	}
	h.press("y")
	f.called(t, "Run uninstall")
}

func TestLockConflictNamesHolderAndChangesNothing(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	f.errNext = fmt.Errorf("%w: pid 4821", flock.ErrHeld)
	h.press("c")
	h.contains("pid 4821", "Nothing changed. Press the key again to retry.", "repo lock: held by another dotcrate")
	h.press("c")
	h.contains("repo lock: free", "Rechecked")
}

func TestKeysIgnoredWhileRunning(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	_, cmd := h.m.Update(keyMsg("i")) // start, but do not finish, the run
	if cmd == nil || h.m.running != "install" {
		t.Fatal("install did not start")
	}
	h.contains("Installing…")
	h.press("2", "q")
	if h.m.tab != tabOverview || h.quit {
		t.Fatal("a key acted while the session was busy")
	}
	h.exec(cmd)
	if h.m.running != "" {
		t.Fatal("run did not finish")
	}
}

func TestPlanFiltersAndFindingDetail(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("4")
	h.contains("! static 1", "✓ structural", "Plan: 3 records   owner: all")
	h.press("tab", "o")
	h.contains("Plan: 2 records   owner: claude")
	h.press("o")
	h.contains("Plan: 1 records   owner: codex")
	h.press("o", "o", "/")
	h.type_("gamma")
	h.contains("Plan: 1 records")
	h.press("enter", "enter") // the first closes the filter
	h.contains("Record   render|claude|g|", "From     src-a/gamma")
	h.press("esc", "tab", "enter")
	h.contains("Code file: review before install", "no file to show")
}

func TestSourcesEditRefAndOverrides(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5")
	h.contains("src-a", "aaaaaaaaaaaa", "own/beta")
	h.press("e", "backspace", "backspace")
	h.type_("v2")
	h.press("enter")
	f.called(t, "SetRef src-a=v2")
	h.press("tab", "d")
	f.called(t, "SetOverride own/beta=")
	h.press("a")
	h.type_("src-a/gamma: g2")
	h.press("enter")
	f.called(t, "SetOverride src-a/gamma=g2")
	h.press("a")
	h.type_("nonsense")
	h.press("enter")
	h.contains("Write the override as origin/name: installed-name")
}

func TestLockReportListsChangesForReview(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("U")
	f.called(t, "Run update")
	h.contains("Updated: 1 change.")
	h.press("esc", "5")
	h.contains("Review: last dotcrate update", "changed  upstream/src-a/skills/gamma/SKILL.md")
	h.press("tab", "tab", "enter")
	h.contains("Review: upstream/src-a/skills/gamma/SKILL.md")
}

// u on a source moves only that source's pin; U moves every pin.
func TestUpdateOneSourceFromSources(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "u")
	f.called(t, "UpdateSource src-a")
	if slices.Contains(f.calls, "Run update") {
		t.Fatalf("u moved every pin: %q", f.calls)
	}
	h.contains("Updated: 1 change.")
}

// A staged ref is saved first; the run after the save still moves only
// that source's pin, not every pin.
func TestUpdateOneSourceSavesAStagedRefFirst(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "e")
	h.type_("2")
	h.press("enter")
	h.contains("Press u to save it and move this source's pin.")
	h.press("u")
	h.contains("Save and update src-a?", "Save sources.yml and update src-a")
	h.press("enter")
	f.called(t, "SetRef src-a=v12", "Save", "UpdateSource src-a")
	if slices.Contains(f.calls, "Run update") {
		t.Fatalf("the update after the save moved every pin: %q", f.calls)
	}
	// U afterwards is the bare update again
	h.press("esc", "U")
	f.called(t, "Run update")
}

func TestNarrowTerminalOpensDetailFullWidth(t *testing.T) {
	h := drive(t, newFake(), 80, 30)
	h.press("2")
	if strings.Contains(h.screen(), "# Alpha body") {
		t.Fatal("narrow terminal shows the detail beside the list")
	}
	h.press("enter")
	h.contains("# Alpha body")
	h.press("esc")
	h.contains("Skills: 3")
	for _, l := range strings.Split(h.screen(), "\n") {
		if n := len([]rune(l)); n > 80 {
			t.Fatalf("line wider than the terminal (%d): %q", n, l)
		}
	}
}

func TestHelpListsKeysForTab(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("2", "?")
	h.contains("Keys: Components", "space    select or deselect")
	h.press("esc")
	h.contains("Skills: 3")
}

func TestFocusedDetailPaneScrollsInsteadOfList(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("3") // Status
	h.press("j", "tab", "j")
	if h.m.stCur != 1 || h.m.scroll != 1 {
		t.Fatalf("status: cursor %d, scroll %d; want 1, 1", h.m.stCur, h.m.scroll)
	}
	h.press("2", "tab", "j")
	if h.m.cCur != 0 || h.m.scroll != 1 {
		t.Fatalf("components: cursor %d, scroll %d; want 0, 1", h.m.cCur, h.m.scroll)
	}
}

func TestModeSwitchFromNoListSelectsAll(t *testing.T) {
	f := newFake()
	f.rts[0].Lists[app.Agents] = app.ListView{Mode: "none"}
	f.comps[3].Runtimes["claude"] = app.NotSelected
	h := drive(t, f, 140, 40)
	h.press("2", "t", "m")
	f.called(t, "SetExclude claude agents []")
}

// An empty list selects nothing like no list does, so it also switches
// to plain "all": "all" minus everything would fail the plan.
func TestModeSwitchFromEmptyListSelectsAll(t *testing.T) {
	f := newFake()
	f.rts[0].Lists[app.Agents] = app.ListView{Mode: "list"}
	f.comps[3].Runtimes["claude"] = app.NotSelected
	h := drive(t, f, 140, 40)
	h.press("2", "t", "m")
	f.called(t, "SetExclude claude agents []")
}

func TestShortPathsUnderConfigAndHome(t *testing.T) {
	m := New(newFake())
	for in, want := range map[string]string{
		"/cfg/skills/a/SKILL.md": "skills/a/SKILL.md",
		"/h/.claude/x":           "~/.claude/x",
		"/hx/y":                  "/hx/y",
		"/elsewhere":             "/elsewhere",
	} {
		in, want := filepath.FromSlash(in), filepath.FromSlash(want)
		if got := m.short(in); got != want {
			t.Errorf("short(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnterFocusesDetailOnWideTerminal(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("3") // Status
	h.press("j", "enter", "j")
	if h.m.detail || h.m.focus[tabStatus] != 1 || h.m.stCur != 1 || h.m.scroll != 1 {
		t.Fatalf("detail %v, focus %d, cursor %d, scroll %d", h.m.detail, h.m.focus[tabStatus], h.m.stCur, h.m.scroll)
	}
	h.press("tab", "j")
	if h.m.stCur != 2 {
		t.Fatalf("tab back to the list: cursor %d", h.m.stCur)
	}
}

func TestCtrlCCancelsRunningVerb(t *testing.T) {
	f := newFake()
	f.blockRun = true
	h := drive(t, f, 140, 40)
	_, cmd := h.m.Update(keyMsg("U"))
	if cmd == nil || h.m.running != "update" {
		t.Fatal("update did not start")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	h.press("q")
	_, quit := h.m.Update(keyMsg("ctrl+c"))
	if quit != nil {
		t.Fatal("ctrl+c during a run must cancel it, not quit")
	}
	h.contains("Cancelling update")
	select {
	case msg := <-done:
		h.m.Update(msg)
	case <-time.After(5 * time.Second):
		t.Fatal("ctrl+c did not cancel the run")
	}
	if h.m.running != "" || h.quit {
		t.Fatalf("after cancel: running %q, quit %v", h.m.running, h.quit)
	}
	h.contains("Cancelled update")
	if strings.Contains(h.screen(), "fetch failed") {
		t.Fatal("the run log calls a cancel a failure")
	}
}

func TestCursorStaysOnARowWhenRowsShrink(t *testing.T) {
	f := newFake()
	h := drive(t, f, 80, 30)
	h.press("j", "j", "j") // the codex group, last row
	f.verdicts = f.verdicts[:1]
	h.press("c")
	if n := len(h.m.statusRows()); h.m.stCur >= n {
		t.Fatalf("cursor %d past %d rows", h.m.stCur, n)
	}
	h.contains("› ")
}

func TestEnterOnEmptyFindingsOpensNoRecord(t *testing.T) {
	f := newFake()
	f.finds = nil
	h := drive(t, f, 140, 40)
	h.press("4", "enter")
	if h.m.detail {
		t.Fatal("enter on the empty findings pane opened a record")
	}
}

func TestTinyTerminalDoesNotPanic(t *testing.T) {
	for w := 0; w <= 8; w++ {
		for _, tb := range []string{"1", "2", "3", "4", "5"} {
			h := drive(t, newFake(), w, w)
			h.press(tb, "enter", "tab", "enter")
			_ = h.screen()
		}
	}
}

func TestResizeRedrawsCachedDetail(t *testing.T) {
	h := drive(t, newFake(), 100, 40)
	h.press("4", "tab", "enter")
	_ = h.screen()
	if len(h.m.cache) == 0 {
		t.Fatal("the open detail was not cached")
	}
	h.m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	if len(h.m.cache) != 0 {
		t.Fatal("a cached pane outlived the width it was drawn for")
	}
}

func TestRefEditClearsHeldLock(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	f.errNext = fmt.Errorf("%w: pid 4821", flock.ErrHeld)
	h.press("c")
	h.contains("repo lock: held by another dotcrate")
	h.press("5", "e")
	h.type_("2")
	h.press("enter")
	f.called(t, "SetRef src-a=v12")
	h.contains("repo lock: free")
}

func TestSaveOverlayDiffsOnce(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("2", "space", "w")
	_ = h.screen()
	h.press("j", "j", "k")
	_ = h.screen()
	if f.pending != 1 {
		t.Fatalf("Pending called %d times while the save overlay was open", f.pending)
	}
}

func TestEscReturnsFocusToTheList(t *testing.T) {
	h := drive(t, newFake(), 140, 40)
	h.press("3") // Status
	h.press("j", "enter", "esc", "j")
	if h.m.focus[tabStatus] != 0 || h.m.stCur != 2 {
		t.Fatalf("status after esc: focus %d, cursor %d", h.m.focus[tabStatus], h.m.stCur)
	}
	h.press("2", "enter", "esc", "j")
	if h.m.focus[tabComponents] != 0 || h.m.cCur != 1 {
		t.Fatalf("components after esc: focus %d, cursor %d", h.m.focus[tabComponents], h.m.cCur)
	}
}

// A long config path (a Windows temp dir) shrinks; the unsaved badge
// stays readable.
func TestTopBarShortensConfigPathBeforeBadge(t *testing.T) {
	f := newFake()
	f.cfgDir = "/" + strings.Repeat("very-long-directory/", 8) + "repo"
	h := drive(t, f, 140, 40)
	h.press("2", "space")
	h.contains("● unsaved: install.yml", "repo")
}

func TestAddBrowsesPicksAndAdds(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "A")
	h.type_("https://x/acme v2")
	h.press("enter")
	f.called(t, "Browse https://x/acme v2")
	h.contains("Add from https://x/acme", "source acme", "skills/pdf", "reads PDFs", "# PDF body", "frontmatter name differs")
	h.press("y")
	h.contains("Pick at least one component")
	h.press("j", "j", "space") // the flagged agent definition
	h.contains("cannot be picked")
	h.press("k", "k", "space", "n")
	h.press("backspace", "backspace", "backspace", "backspace")
	h.type_("tools")
	h.press("enter")
	h.contains("source tools", "[x] skills skills/pdf")
	h.press("y")
	f.called(t, "Add https://x/acme tools [skills/pdf]")
	h.contains("Added 1 component", "upstream/tools/skills/pdf/SKILL.md")
}

func TestAddRefusesWithStagedEdits(t *testing.T) {
	f := newFake()
	f.dirty = []string{"install.yml"}
	h := drive(t, f, 140, 40)
	h.press("5", "A")
	h.contains("Save or discard staged edits first")
	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "Browse") }) {
		t.Fatal("browse ran with staged edits")
	}
}

func TestAddShowsABrowseFailure(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "A")
	h.type_("https://x/missing")
	f.errNext = fmt.Errorf("git fetch: repository not found")
	h.press("enter")
	h.contains("repository not found")
	if h.m.overlay != ovNone {
		t.Fatal("the add overlay stayed open after a failed browse")
	}
}

func TestRunAddOpensBrowsing(t *testing.T) {
	f := newFake()
	m := newAdd(f, "https://x/acme", "", "")
	h := &harness{t: t, m: m}
	h.m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	h.exec(m.Init())
	f.called(t, "Browse https://x/acme ")
	h.contains("Add from https://x/acme")
}

// dotcrate add <url> --name N (or <source> --name N) on a terminal: the
// overlay starts with N, not the suggested name.
func TestRunAddKeepsTheRequestedName(t *testing.T) {
	for _, m := range []*Model{newAdd(newFake(), "https://x/acme", "", "custom"), newAddSource(newFake(), "src-a", "custom")} {
		f := m.f.(*fake)
		h := &harness{t: t, m: m}
		h.m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
		h.exec(m.Init())
		h.press("j", "space", "y") // skills/tdd: new for both
		if !slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "Add ") && strings.Contains(c, " custom [") }) {
			t.Errorf("add did not use the requested name: %v", f.calls)
		}
	}
}

func TestAddShowsCheckErrors(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "A")
	h.type_("https://x/acme")
	h.press("enter", "space", "n")
	for range "acme" {
		h.press("backspace")
	}
	h.type_("clash")
	h.press("enter", "y")
	h.contains("check reports 1 error", "skill pdf installed twice")
}

func TestVendorMoreFromASource(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "v")
	f.called(t, "BrowseSource src-a")
	h.contains("Vendor more from src-a at its pin aaaaaaaaaaaa", "vendored in src-a")
	h.press("space") // skills/pdf, already vendored
	h.contains("already vendored in src-a")
	h.press("j", "space")
	h.contains("skills/tdd", "extends src-a")
	h.press("y")
	f.called(t, "Add https://x/src-a src-a-2 [skills/tdd]")
}

func TestAddFailureKeepsTheBrowse(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "A")
	h.type_("https://x/acme")
	h.press("enter", "space")
	f.errNext = fmt.Errorf("upstream/acme already exists; pick another name")
	h.press("y")
	h.contains("already exists", "[x] skills skills/pdf")
	if h.m.overlay != ovAdd {
		t.Fatal("a failed add closed the add overlay")
	}
}

func TestSettingsFileShowsOwnedPathsAndItsWorstVerdict(t *testing.T) {
	f := newFake()
	dest := "/h/.claude/settings.json"
	f.recs = append(f.recs, app.RecordView{Line: "merge|claude|s|" + dest + "|json", Kind: "merge", Owner: "claude", Destination: dest})
	f.verdicts = append(f.verdicts,
		app.VerdictView{Code: "OK", Owner: "claude", Destination: dest, Key: "/a"},
		app.VerdictView{Code: "DRIFTED", Owner: "claude", Destination: dest, Key: "/outputStyle"},
	)
	h := drive(t, f, 140, 40)
	h.press("3") // Status
	h.contains(filepath.FromSlash("~/.claude/"), "settings.json#/outputStyle")
	h.press("4", "tab", "t", "t", "t") // kind filter: merge
	h.contains("Plan: 1 records   owner: all   kind: merge")
	h.contains("~ DRIFTED merge")
}

// Two merge records share the settings file (the settings fragment and
// the hook registration); each row names its own source, and the detail
// opens the record the cursor is on.
func TestPlanTellsApartTwoMergeRecordsOfOneFile(t *testing.T) {
	f := newFake()
	dest := "/h/.claude/settings.json"
	f.recs = []app.RecordView{
		{Line: "merge|claude|/cfg/settings/claude.json|" + dest + "|json", Kind: "merge", Owner: "claude", Source: "/cfg/settings/claude.json", Destination: dest},
		{Line: "merge|claude|/cfg|" + dest + "|json", Kind: "merge", Owner: "claude", Source: "/cfg", Destination: dest, Renderer: "claude-hooks"},
	}
	h := drive(t, f, 140, 40)
	h.press("4")
	h.contains("claude.json", "claude-hooks renderer")
	h.press("tab", "j", "enter") // the second record: the hook registration
	h.contains("Record   merge|claude|/cfg|", "Renderer claude-hooks")
	h.press("esc", "k", "enter") // the first: the settings fragment
	h.contains("From     claude.json")
}

// An install refusal lists one component per line; each becomes its own
// run-log line, so the box keeps its frame.
func TestRunLogSplitsAMultiLineError(t *testing.T) {
	m := New(newFake())
	m.report, m.repErr = &app.Report{Verb: "install", Failed: true}, errors.New("install refused: 2 not approved:\n  src/a (skills)\n  src/b\x1b[8m (skills)")
	lines := m.logView(100, 20)
	for _, l := range lines {
		if strings.Contains(l, "\n") || strings.Contains(l, "\x1b[8m") {
			t.Fatalf("a run-log line holds a newline or a raw escape from the error: %q", l)
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "src/a (skills)") || !strings.Contains(joined, `src/b\x1b[8m (skills)`) {
		t.Fatalf("components missing from the run log:\n%s", joined)
	}
}

// The run log shows each phase as the facade reports it, with a marker
// on the one that runs now; a line of an earlier run is dropped.
func TestRunLogShowsTheProgressLines(t *testing.T) {
	f := newFake()
	h := drive(t, f, 120, 30)
	h.press("i")
	if len(h.frames) != 3 {
		t.Fatalf("%d frames, want one per phase of install", len(h.frames))
	}
	for i, want := range [][]string{{"▸ fetch"}, {"  fetch", "▸ check"}, {"  fetch", "  check", "▸ install"}} {
		for _, w := range want {
			if !strings.Contains(h.frames[i], w) {
				t.Errorf("frame %d does not show %q:\n%s", i, w, h.frames[i])
			}
		}
	}
	// at the end the report replaces the phases
	if strings.Contains(h.screen(), "▸ install") {
		t.Errorf("the finished run still shows its phases:\n%s", h.screen())
	}

	h.m.running = "install"
	h.m.Update(progressMsg{run: h.m.runs - 1, line: "stale"})
	if slices.Contains(h.m.phases, "stale") {
		t.Error("a progress line of an earlier run was kept")
	}
}

// The lines of an install name files that a borrowed component chose, so
// the run log escapes them like every other name.
func TestRunLogEscapesTheInstallLines(t *testing.T) {
	f := newFake()
	f.lines = []string{"OVERWROTE /h/.claude/skills/pdf/a\x1b[8mb.md (backed up)"}
	h := drive(t, f, 120, 30)
	h.press("i")
	h.contains(`OVERWROTE /h/.claude/skills/pdf/a\x1b[8mb.md (backed up)`)
}

// An add reports no phases, so it shows none of an earlier run, and a
// finished run keeps no phases for the next one.
func TestRunLogShowsNoPhasesOfAnEarlierRun(t *testing.T) {
	h := drive(t, newFake(), 120, 30)
	h.press("i")
	if len(h.m.phases) != 0 {
		t.Errorf("phases %q kept after the run finished", h.m.phases)
	}
	h.m.phases = []string{"fetch", "install"} // as if a finish had not cleared them
	_ = h.m.startAdd(app.BrowseView{}, "acme", []string{"skills/x"})
	if s := h.screen(); strings.Contains(s, "▸ install") || strings.Contains(s, "  fetch") {
		t.Errorf("the add's run log shows phases of an earlier run:\n%s", s)
	}
}

// The progress hand-off never blocks the facade, which holds the repo
// lock, also while the program takes no message; and it keeps order.
func TestProgressHandOffDoesNotBlock(t *testing.T) {
	held := make(chan struct{})
	send, stop := queued(func(tea.Msg) { <-held })
	done := make(chan struct{})
	go func() {
		for i := range 200 {
			send(progressMsg{line: fmt.Sprint(i)})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("send blocked while the program took no message")
	}
	close(held)
	stop()

	got := make(chan string, 8)
	send, stop = queued(func(m tea.Msg) { got <- m.(progressMsg).line })
	defer stop()
	for _, l := range []string{"fetch", "check", "install"} {
		send(progressMsg{line: l})
	}
	for _, want := range []string{"fetch", "check", "install"} {
		if l := <-got; l != want {
			t.Fatalf("forwarded %q, want %q", l, want)
		}
	}
}

// Esc after reviewing a source returns the cursor to the source list,
// in both layouts; focus left on an empty Review pane shows no cursor
// and ignores j, k and enter.
func TestEscFromSourceReviewReturnsToSourceList(t *testing.T) {
	for _, w := range []int{140, 100} {
		f := newFake()
		f.upDiff = app.DiffView{Files: []app.FileDiff{{Path: "a.md", Change: "added", Lines: []app.DiffLine{{Op: '+', Text: "x", EOL: "\n", NewLine: 1}}}}}
		h := drive(t, f, w, 40)
		h.press("5", "enter")
		h.contains("Review: upstream/src-a")
		h.press("esc")
		h.contains("› src-a")
		if h.m.focus[tabSources] != 0 {
			t.Fatalf("width %d: esc left focus on pane %d", w, h.m.focus[tabSources])
		}
	}
}

// j past the end of a review does not bank scroll that k must undo
// before the view moves again.
func TestSourceReviewScrollStopsAtTheEnd(t *testing.T) {
	f := newFake()
	var lines []app.DiffLine
	for i := range 60 {
		lines = append(lines, app.DiffLine{Op: '+', Text: fmt.Sprintf("line%02d", i), EOL: "\n", NewLine: i + 1})
	}
	f.upDiff = app.DiffView{Files: []app.FileDiff{{Path: "a.md", Change: "added", Lines: lines}}}
	h := drive(t, f, 140, 40)
	h.press("5", "enter")
	for range 100 {
		h.press("j")
		h.screen()
	}
	h.contains("line59")
	for range 30 {
		h.press("k")
	}
	if strings.Contains(h.screen(), "line59") {
		t.Fatalf("30 k presses after overscrolling did not move the view (scroll %d)", h.m.scroll)
	}
}

// Esc from a change-list review stays on the change list, even when the
// reported path names a whole source ("upstream/<name>", as a change
// with no snapshot does).
func TestEscFromChangeReviewStaysOnChangeList(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("U", "esc", "5")
	h.m.report.Changes = []app.ChangeView{{Kind: "no-snapshot", Path: "upstream/src-a"}}
	h.press("tab", "tab", "enter")
	h.contains("Review: upstream/src-a")
	h.press("esc")
	if h.m.focus[tabSources] != 2 {
		t.Fatalf("esc moved focus to pane %d", h.m.focus[tabSources])
	}
}

// Esc with a source review showing but focus moved to Overrides leaves
// focus where the user put it.
func TestEscKeepsFocusLeftOnOverrides(t *testing.T) {
	f := newFake()
	h := drive(t, f, 140, 40)
	h.press("5", "enter", "tab", "tab", "esc")
	if h.m.focus[tabSources] != 1 {
		t.Fatalf("esc moved focus to pane %d", h.m.focus[tabSources])
	}
}
