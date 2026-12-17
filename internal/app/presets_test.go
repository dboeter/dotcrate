package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/core"
)

const presetYML = `# header
presets:
  shared:
    all: true
    exclude:
      - beta # not ready
runtimes:
  claude:
    skills: preset:shared # everyday
    agents: all
  codex:
    skills: preset:shared
  pi:
    skills: [alpha, beta]
`

func presetFixture(t *testing.T) (repo, home string, s *Session) {
	t.Helper()
	repo, home = fixture(t)
	write(t, filepath.Join(repo, "install.yml"), presetYML)
	return repo, home, load(t, repo, home)
}

func pendingText(t *testing.T, s *Session) string {
	t.Helper()
	files, err := s.Pending()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, f := range files {
		for _, l := range f.Lines {
			if l.Op != ' ' {
				b.WriteString(string(l.Op) + l.Text + "\n")
			}
		}
	}
	return b.String()
}

func TestPresetsSayWhoUsesThemAndWhatTheySelect(t *testing.T) {
	repo, home, s := presetFixture(t)
	got := s.Presets()
	want := []PresetView{{
		Name: "shared", List: ListView{Mode: "all", Exclude: []string{"beta"}},
		Runtimes: []string{"claude", "codex"}, Selects: []string{"alpha", "gamma"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("presets = %+v, want %+v", got, want)
	}
	for _, rt := range s.Runtimes() {
		want := ""
		if rt.Name == "claude" || rt.Name == "codex" {
			want = "shared"
		}
		if got := rt.Lists[Skills].Preset; got != want {
			t.Errorf("%s's skills come from preset %q, want %q", rt.Name, got, want)
		}
	}
	// a preset no runtime uses blocks nothing, and says what is wrong
	write(t, filepath.Join(repo, "install.yml"), "presets: {old: [ghost]}\nruntimes: {claude: {skills: all}}\n")
	s = load(t, repo, home)
	if p := s.Presets()[0]; !strings.Contains(p.Problem, `unknown skill "ghost"`) || len(p.Runtimes) != 0 || s.PlanError() != "" {
		t.Fatalf("preset = %+v, plan error %q", p, s.PlanError())
	}
}

// removals are the destinations the staged plan would remove.
func removals(s *Session) []string {
	var out []string
	for _, v := range s.Status() {
		if v.Code == "STALE" {
			// <home>/.<runtime>/skills/<name>/SKILL.md; a STALE verdict has no owner
			skill := filepath.Dir(v.Destination)
			root := filepath.Base(filepath.Dir(filepath.Dir(skill)))
			out = append(out, strings.TrimPrefix(root, ".")+" "+filepath.Base(skill))
		}
	}
	slices.Sort(out)
	return out
}

// A preset shared by two runtimes changes in both, a runtime given its
// own list changes alone, and the staged status lists every removal
// before anything is saved.
func TestChangeASharedPresetThenGiveOneRuntimeItsOwnList(t *testing.T) {
	repo, home, s := presetFixture(t)
	if rep, err := s.Run("install"); err != nil {
		t.Fatalf("%v: %+v", err, rep)
	}

	if _, err := s.TogglePreset("shared", "gamma", false); err != nil {
		t.Fatal(err)
	}
	if got, want := removals(s), []string{"claude gamma", "codex gamma"}; !slices.Equal(got, want) {
		t.Fatalf("removals = %v, want %v", got, want)
	}
	if got, want := pendingText(t, s), "+      - gamma\n"; got != want {
		t.Fatalf("pending:\n%s\nwant:\n%s", got, want)
	}

	// its own list starts as a copy: the plan stays as it was
	before, digest := s.Records(), s.PlanDigest()
	if _, err := s.UsePreset("codex", ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Records(), before) || s.PlanDigest() != digest {
		t.Fatal("giving codex its own list changed the plan")
	}
	if _, err := s.Toggle("codex", Skills, "beta", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Toggle("codex", Skills, "alpha", false); err != nil {
		t.Fatal(err)
	}
	if got, want := removals(s), []string{"claude gamma", "codex alpha", "codex gamma"}; !slices.Equal(got, want) {
		t.Fatalf("removals = %v, want %v", got, want)
	}
	if got := component(t, s, Skills, "alpha").Runtimes["claude"]; got != Included {
		t.Fatalf("alpha on claude = %s: codex's own list reached claude", got)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	text := read(t, filepath.Join(repo, "install.yml"))
	for _, want := range []string{"skills: preset:shared # everyday", "- beta # not ready", "exclude: [alpha, gamma]"} {
		if !strings.Contains(text, want) {
			t.Errorf("install.yml lacks %q:\n%s", want, text)
		}
	}
	if rep, err := s.Run("install"); err != nil {
		t.Fatalf("%v: %+v", err, rep)
	}
	for rel, want := range map[string]bool{".claude/skills/alpha": true, ".claude/skills/gamma": false, ".codex/skills/alpha": false} {
		if _, err := os.Stat(filepath.Join(home, rel)); (err == nil) != want {
			t.Errorf("%s installed = %v, want %v", rel, err == nil, want)
		}
	}

	// and back: the reference returns, with what it selects
	if _, err := s.UsePreset("codex", "shared"); err != nil {
		t.Fatal(err)
	}
	if got := component(t, s, Skills, "alpha").Runtimes["codex"]; got != Included {
		t.Fatalf("alpha on codex = %s after it took the preset again", got)
	}
}

// No edit of one runtime's list expands its preset: each is refused and
// stages nothing.
func TestEditsOfARuntimeThatUsesAPresetAreRefused(t *testing.T) {
	_, _, s := presetFixture(t)
	for name, edit := range map[string]func() (Outcome, error){
		"toggle on":     func() (Outcome, error) { return s.Toggle("claude", Skills, "beta", true) },
		"toggle off":    func() (Outcome, error) { return s.Toggle("claude", Skills, "alpha", false) },
		"literal list":  func() (Outcome, error) { return s.SetList("claude", Skills, []string{"alpha"}) },
		"empty list":    func() (Outcome, error) { return s.SetList("claude", Skills, nil) },
		"exclude":       func() (Outcome, error) { return s.SetExclude("claude", Skills, nil) },
		"own list":      func() (Outcome, error) { return s.UsePreset("pi", "") },
		"ghost preset":  func() (Outcome, error) { return s.UsePreset("pi", "ghost") },
		"ghost toggle":  func() (Outcome, error) { return s.TogglePreset("ghost", "alpha", true) },
		"unknown skill": func() (Outcome, error) { return s.TogglePreset("shared", "ghost", true) },
	} {
		if _, err := edit(); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if d := s.Dirty(); len(d) != 0 {
			t.Fatalf("%s staged %v:\n%s", name, d, pendingText(t, s))
		}
	}
	_, err := s.Toggle("claude", Skills, "alpha", false)
	if err == nil || !strings.Contains(err.Error(), "preset shared (used by claude, codex)") {
		t.Fatalf("err = %v, want the preset and every runtime that uses it", err)
	}
}

// Edits of something else keep every reference and the presets block.
func TestUnrelatedEditsKeepPresetReferences(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Session) (Outcome, error)
		want string // the whole pending diff
	}{
		{"another runtime", func(s *Session) (Outcome, error) { return s.Toggle("pi", Skills, "beta", false) },
			"-    skills: [alpha, beta]\n+    skills: [alpha]\n"},
		{"another type of the same runtime", func(s *Session) (Outcome, error) { return s.SetList("claude", Agents, nil) },
			"-    agents: all\n"},
		{"a runtime that had nothing", func(s *Session) (Outcome, error) { return s.Toggle("opencode", Skills, "alpha", true) },
			"+  opencode:\n+    skills: [alpha]\n"},
		{"a rename of a skill no preset names", func(s *Session) (Outcome, error) { return s.SetOverride("src-a/gamma", "gamma-a") },
			"+overrides:\n+  src-a/gamma: gamma-a\n"},
		{"a rename of a skill the preset names", func(s *Session) (Outcome, error) { return s.SetOverride("own/beta", "beta-b") },
			"-      - beta # not ready\n+      - beta-b # not ready\n-    skills: [alpha, beta]\n+    skills: [alpha, beta-b]\n+overrides:\n+  own/beta: beta-b\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, s := presetFixture(t)
			out, err := tc.edit(s)
			if err != nil || out.PlanErr != "" {
				t.Fatalf("%v %s", err, out.PlanErr)
			}
			if got := pendingText(t, s); got != tc.want {
				t.Fatalf("pending:\n%s\nwant:\n%s", got, tc.want)
			}
			if err := s.Save(); err != nil {
				t.Fatal(err)
			}
			if got := s.Presets()[0].Runtimes; !slices.Equal(got, []string{"claude", "codex"}) {
				t.Fatalf("the preset is used by %v after the save", got)
			}
		})
	}
}

func TestAPresetOfAllCannotExcludeEverySkill(t *testing.T) {
	_, _, s := presetFixture(t)
	for _, name := range []string{"gamma", "alpha"} {
		_, err := s.TogglePreset("shared", name, false)
		if refused := err != nil; refused != (name == "alpha") {
			t.Fatalf("excluding %s: err = %v", name, err)
		}
	}
}

// Revert and Discard bring back the preset and its users.
func TestRevertRestoresAPreset(t *testing.T) {
	_, _, s := presetFixture(t)
	want := s.Presets()
	for name, undo := range map[string]func() error{"revert": func() error { s.Revert(); return nil }, "discard": s.Discard} {
		if _, err := s.TogglePreset("shared", "gamma", false); err != nil {
			t.Fatal(err)
		}
		if err := undo(); err != nil {
			t.Fatal(err)
		}
		if got := s.Presets(); !reflect.DeepEqual(got, want) || len(s.Dirty()) != 0 {
			t.Fatalf("after %s: %+v, dirty %v", name, got, s.Dirty())
		}
	}
}

// ToggleOwn is one edit: the runtime's own list with the change, or
// nothing at all.
func TestToggleOwnStagesTheCopyAndTheChangeTogether(t *testing.T) {
	_, _, s := presetFixture(t)
	if _, err := s.ToggleOwn("codex", "gamma", false); err != nil {
		t.Fatal(err)
	}
	if got, want := pendingText(t, s), "-    skills: preset:shared\n+    skills:\n+      all: true\n+      exclude: [beta, gamma]\n"; got != want {
		t.Fatalf("pending:\n%s\nwant:\n%s", got, want)
	}
	s.Revert()
	for name, edit := range map[string]func() (Outcome, error){
		"unknown skill": func() (Outcome, error) { return s.ToggleOwn("codex", "ghost", true) },
		"own list":      func() (Outcome, error) { return s.ToggleOwn("pi", "alpha", false) },
	} {
		if _, err := edit(); err == nil || len(s.Dirty()) != 0 {
			t.Errorf("%s: err %v, dirty %v", name, err, s.Dirty())
		}
	}
}

// The last skill of an "all" preset can leave one runtime: it gets [].
func TestToggleOwnOfTheLastSkillSelectsNone(t *testing.T) {
	repo, home, _ := presetFixture(t)
	write(t, filepath.Join(repo, "install.yml"), "presets: {one: {all: true, exclude: [beta, gamma]}}\nruntimes: {claude: {skills: preset:one}}\n")
	s := load(t, repo, home)
	if _, err := s.ToggleOwn("claude", "alpha", false); err != nil {
		t.Fatal(err)
	}
	if l := s.Runtimes()[1].Lists[Skills]; l.Mode != "list" || len(l.Names) != 0 || l.Preset != "" {
		t.Fatalf("claude's list = %+v", l)
	}
}

// An edit Save could not write is refused before it is staged.
func TestEditThatCannotBeWrittenIsNotStaged(t *testing.T) {
	repo, home, _ := presetFixture(t)
	write(t, filepath.Join(repo, "settings/claude.json"), "{\"theme\": \"dark\"}\n")
	write(t, filepath.Join(repo, "install.yml"), "common: &c\n  claude: {skills: all, settings: settings/claude.json}\nruntimes:\n  <<: *c\n")
	s := load(t, repo, home)
	if _, err := s.Toggle("claude", Skills, "alpha", false); err == nil || !strings.Contains(err.Error(), "merge key") {
		t.Fatalf("err = %v", err)
	}
	if len(s.Dirty()) != 0 {
		t.Fatalf("staged %v", s.Dirty())
	}
}

// Install reads the selection before it fetches, and a fetch that is
// cancelled after that still ends its record and removes vendir's clone.
func TestCancelledInstallWithAPresetRecordsTheFetchAndLeavesNoClone(t *testing.T) {
	repo, home, _ := presetFixture(t)
	noopVendir(t, repo) // skips on Windows, where the fake is a shell script
	script := "#!/bin/sh\n/bin/mkdir -p .vendir-tmp-2/incoming/git\n: >.vendir-tmp-2/started\nexec /bin/sleep 30\n"
	bin := filepath.SplitList(os.Getenv("PATH"))[0]
	write(t, filepath.Join(bin, "vendir"), script)
	if err := os.RemoveAll(filepath.Join(repo, "upstream", "src-a")); err != nil {
		t.Fatal(err)
	}
	// without the source gamma is gone; the preset still resolves
	s := load(t, repo, home)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(repo, ".vendir-tmp-2", "started")); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if _, err := s.RunContext(ctx, "install"); !errors.Is(err, context.Canceled) {
		t.Fatalf("install = %v, want it cancelled", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".vendir-tmp-2")); err == nil {
		t.Error("vendir's clone stays")
	}
	log, err := os.ReadFile(core.HistoryPath(home, repo))
	if err != nil || !strings.Contains(string(log), "fetch") {
		t.Errorf("the fetch is not in the history: %v %s", err, log)
	}

	// with a bad reference on disk, the same install starts no fetch
	if err := os.Remove(core.HistoryPath(home, repo)); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes: {claude: {skills: preset:typo}}\n")
	var phases []string
	if _, err := s.RunProgress(context.Background(), "install", func(l string) { phases = append(phases, l) }); err == nil || !strings.Contains(err.Error(), "typo") {
		t.Fatalf("install = %v, want the bad reference", err)
	}
	if _, err := os.Stat(core.HistoryPath(home, repo)); err == nil || len(phases) != 0 {
		t.Errorf("fetched or recorded first: phases %v", phases)
	}
}
