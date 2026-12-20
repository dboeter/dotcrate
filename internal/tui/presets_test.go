package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
)

// presetHome is a config whose preset serves claude and codex, installed.
func presetHome(t *testing.T) (repo, home string, h *harness) {
	t.Helper()
	home = t.TempDir()
	repo = filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	for _, name := range []string{"alpha", "beta", "gamma"} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+name+" for tests\n---\n")
	}
	writeFile(t, filepath.Join(repo, "install.yml"),
		"presets:\n  shared: [alpha, beta] # both terminals\nruntimes:\n  claude:\n    skills: preset:shared\n  codex:\n    skills: preset:shared\n  pi:\n    skills: all\n")
	s, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h = drive(t, s, 170, 45)
	h.press("i")
	h.contains("Installed: all")
	h.press("esc", "2")
	return repo, home, h
}

func installYML(t *testing.T, repo string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "install.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The matrix and the detail say where a selection comes from; space on a
// preset's cell asks first, and changing the preset shows the removal on
// both runtimes before anything is saved.
func TestChangingAPresetNamesAndRemovesOnEveryRuntime(t *testing.T) {
	repo, home, h := presetHome(t)
	h.contains("preset", "claude: preset shared (shared with codex)", "pi: all skills")
	h.press("l", "space") // alpha on claude
	h.contains("claude takes its skills from preset shared", "Deselects alpha on claude, codex.", "Deselects alpha on claude only.")
	if got := installYML(t, repo); !strings.Contains(got, "[alpha, beta]") {
		t.Fatalf("asking changed install.yml:\n%s", got)
	}
	h.press("p")
	h.contains("Preset changed for 2 runtimes (staged). See 3 Status.")
	stale := map[string]bool{}
	for _, v := range h.m.verdicts {
		if v.Code == "STALE" {
			rel, _ := filepath.Rel(home, v.Destination)
			stale[filepath.ToSlash(rel)] = true
		}
	}
	if len(stale) != 2 || !stale[".claude/skills/alpha/SKILL.md"] || !stale[".codex/skills/alpha/SKILL.md"] {
		t.Fatalf("staged removals = %v, want alpha on claude and codex", stale)
	}
	h.press("3")
	h.contains("STALE")
	h.press("w", "enter")
	if got := installYML(t, repo); !strings.Contains(got, "shared: [beta] # both terminals") || strings.Count(got, "preset:shared") != 2 {
		t.Fatalf("install.yml:\n%s", got)
	}
}

// The detail of a deselected file says what install does with it: it
// removes the unedited one and leaves the edited one.
func TestStaleDetailSaysWhetherTheFileStays(t *testing.T) {
	_, home, h := presetHome(t)
	edited := filepath.Join(home, ".codex", "skills", "alpha", "SKILL.md")
	if err := os.WriteFile(edited, []byte("my edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.press("l", "space", "p") // alpha leaves the preset that claude and codex share
	seen := 0
	for _, v := range h.m.verdicts {
		if v.Code != "STALE" {
			continue
		}
		seen++
		want := "Install removes the file."
		if v.Destination == edited {
			want = "Install leaves the edited file in place and stops managing it."
		}
		if got := strings.Join(h.m.verdictDetail(v), "\n"); !strings.Contains(got, want) {
			t.Errorf("%s: detail %q, want %q", v.Destination, got, want)
		}
	}
	if seen != 2 {
		t.Errorf("%d STALE files, want 2", seen)
	}
}

// Two keys of one settings file can have different fates, so the detail of
// one must not stand in for the other.
func TestStaleDetailIsPerKey(t *testing.T) {
	_, home, h := presetHome(t)
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md") // any managed file will do
	h.m.verdicts = []app.VerdictView{
		{Code: "STALE", Destination: dest, Key: "/edited", Action: "release"},
		{Code: "STALE", Destination: dest, Key: "/unedited", Action: "delete"},
	}
	h.m.tab = tabStatus
	want := map[string]string{"/edited": "leaves the key in place", "/unedited": "removes the key"}
	seen := 0
	for i, r := range h.m.statusRows() {
		if r.kind != rowVerdict {
			continue
		}
		seen++
		h.m.stCur = i
		if got := strings.Join(h.m.statusDetail(120, 30), "\n"); !strings.Contains(got, want[r.v.Key]) {
			t.Errorf("%s: detail %q, want %q", r.v.Key, got, want[r.v.Key])
		}
	}
	if seen != 2 {
		t.Errorf("%d rows, want 2", seen)
	}
}

// Its own list leaves the other runtime and the preset alone, and p
// takes the runtime back.
func TestGivingARuntimeItsOwnListAndBack(t *testing.T) {
	repo, _, h := presetHome(t)
	h.press("l", "space", "o")
	h.contains("claude has its own list now (staged). See 3 Status.")
	h.press("w", "enter")
	got := installYML(t, repo)
	if !strings.Contains(got, "claude:\n    skills: [beta]") || !strings.Contains(got, "shared: [alpha, beta] # both terminals") || strings.Count(got, "preset:shared") != 1 {
		t.Fatalf("install.yml:\n%s", got)
	}
	h.press("p")
	h.type_("shared")
	h.press("enter")
	h.contains("claude uses preset shared: 1 added, 0 removed (staged).")
	h.press("w", "enter")
	if got := installYML(t, repo); strings.Count(got, "preset:shared") != 2 {
		t.Fatalf("install.yml:\n%s", got)
	}
}

// Nothing but an answer touches the preset: esc stages nothing, and m
// refuses rather than replace the reference.
func TestPresetQuestionsChangeNothingUntilAnswered(t *testing.T) {
	repo, _, h := presetHome(t)
	h.press("l", "space", "esc")
	h.press("m")
	h.contains("claude uses preset shared: press p for its own list first.")
	h.press("space", "enter", "esc")
	if len(h.m.dirty) != 0 {
		t.Fatalf("staged %v", h.m.dirty)
	}
	// an edit of another runtime keeps the references
	h.press("l", "l", "l", "l") // antigravity, claude, codex, freehand, opencode, pi
	h.press("space")
	h.contains("Deselected alpha on pi (staged).")
	h.press("w")
	h.contains("exclude: [alpha]")
	h.press("enter")
	if got := installYML(t, repo); strings.Count(got, "preset:shared") != 2 || !strings.Contains(got, "shared: [alpha, beta] # both terminals") {
		t.Fatalf("an unrelated edit changed the presets:\n%s", got)
	}
}

// TestPresetQuestionNamesEveryRuntimeAtEveryWidth: the operator agrees to
// what the question names, so nothing in it, in the result or in the
// detail pane may be cut.
func TestPresetQuestionNamesEveryRuntimeAtEveryWidth(t *testing.T) {
	const skill = "verification-before-completion"
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"alpha", skill} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: for tests\n---\n")
	}
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
	s, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	yml := "presets:\n  everyday-terminal-work: [alpha, " + skill + "]\nruntimes:\n"
	var names []string
	for _, rt := range s.Runtimes() {
		names = append(names, rt.Name)
		yml += "  " + rt.Name + ":\n    skills: preset:everyday-terminal-work\n"
	}
	if len(names) < 5 {
		t.Fatalf("only %v registered", names)
	}
	writeFile(t, filepath.Join(repo, "install.yml"), yml)
	for _, w := range []int{80, 100, 120} {
		if err := s.Discard(); err != nil {
			t.Fatal(err)
		}
		h := drive(t, s, w, 24)
		h.press("2", "j")
		for range names[1:] {
			h.press("l")
		}
		last := names[len(names)-1]
		h.press("space")
		// the box's text as one line: what it holds, however it wraps
		var box []string
		for _, l := range h.m.presetOverlay(overlayWidth(w)) {
			l = strings.TrimSpace(strings.Trim(ansi.Strip(l), "│"))
			if strings.Contains(l, "…") {
				t.Errorf("width %d cuts %q", w, l)
			}
			box = append(box, l)
			h.contains(l)
		}
		text := strings.Join(box, " ")
		for _, want := range []string{
			"Deselects " + skill + " on " + strings.Join(names, ", ") + ".",
			"Deselects " + skill + " on " + last + " only. Later changes of the preset no longer reach " + last + ".",
			last + " takes its skills from preset everyday-terminal-work.",
			"p Preset", "o Own list", "esc Cancel",
		} {
			if !strings.Contains(strings.Join(strings.Fields(text), " "), want) {
				t.Errorf("width %d lacks %q:\n%s", w, want, strings.Join(box, "\n"))
			}
		}
		h.press("p")
		h.contains(fmt.Sprintf("Preset changed for %d runtimes (staged). See 3 Status.", len(names)))
		if err := s.Discard(); err != nil {
			t.Fatal(err)
		}
		h.m.reload()
		h.press("space", "o")
		h.contains(last + " has its own list now (staged). See 3 Status.")
	}
}

// A question that does not fit cannot be answered, only cancelled.
func TestPresetQuestionThatDoesNotFitTakesNoAnswer(t *testing.T) {
	_, _, h := presetHome(t)
	h.press("l", "space")
	h.m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	h.contains("Make the terminal larger")
	h.press("p", "o")
	if len(h.m.dirty) != 0 || h.m.overlay != ovPreset {
		t.Fatalf("answered unseen: dirty %v", h.m.dirty)
	}
	h.press("esc")
	if h.m.overlay != ovNone {
		t.Fatal("esc does not close it")
	}
}
