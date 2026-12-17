package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
)

// setupHome is a home with the user's own setup in every runtime, a
// config that selects skills for four of them, and files that no import
// or install may touch.
func setupHome(t *testing.T) (repo, home string) {
	t.Helper()
	repo, home = emptyConfig(t)
	at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	write(t, filepath.Join(repo, "install.yml"), `runtimes:
  antigravity:
    skills: [tidy]
  claude:
    skills: all
    agents: all
  codex:
    skills: all
  opencode:
    skills: all
`)
	write(t, filepath.Join(repo, "notes.txt"), "a file of the user in the config\n")
	for _, dir := range []string{".claude/skills", ".codex/skills", ".pi/agent/skills"} {
		write(t, at(dir+"/tidy/SKILL.md"), tidy)
		write(t, at(dir+"/tidy/ref/form.md"), "one\n")
		write(t, at(dir+"/other/SKILL.md"), strings.ReplaceAll(tidy, "tidy", "other"))
	}
	write(t, at(".codex/skills/tidy/ref/form.md"), "two\n")
	write(t, at(".codex/skills/tidy/local.md"), "mine\n")
	write(t, at(".claude/agents/planner.md"), "---\nname: planner\ndescription: Plan.\n---\n\nPlan.\n")
	write(t, at(".claude/CLAUDE.md"), "Be brief.\n")
	write(t, at(".claude/settings.json"), "{\"model\": \"example\", \"env\": {\"TOKEN\": \"SECRET-VALUE\"}}\n")
	write(t, at(".claude/.credentials.json"), "SECRET-VALUE\n")
	write(t, at(".codex/config.toml"), "model = \"example\"\n")
	write(t, at("documents/letter.txt"), "unrelated\n")
	return repo, home
}

// changes lists, relative to home, what differs between two trees: "+"
// for a new path, "-" for one that is gone, "~" for one whose type, mode,
// time or content changed. DotCrate's own directory is left out, and so
// are directories, whose time changes with their entries.
func changes(t *testing.T, home string, before, after map[string]string) []string {
	t.Helper()
	var out []string
	note := func(mark, p, entry string) {
		rel, err := filepath.Rel(home, p)
		if err != nil {
			t.Fatal(err)
		}
		if rel = filepath.ToSlash(rel); !strings.HasPrefix(rel, ".dotcrate/") && !strings.HasPrefix(entry, "d") {
			out = append(out, mark+" "+rel)
		}
	}
	for p := range before {
		if now, ok := after[p]; !ok {
			note("-", p, before[p])
		} else if now != before[p] {
			note("~", p, now)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			note("+", p, after[p])
		}
	}
	slices.Sort(out)
	return out
}

// The whole way: preview, import, install, uninstall. Each step changes
// exactly the files it named, and every other file in the home stays the
// same byte for byte, with its mode and time.
func TestImportThenInstallThenUninstall(t *testing.T) {
	repo, home := setupHome(t)
	s := load(t, repo, home)
	start := tree(t, home)

	p := mustPreview(t, s, Skills, "tidy", "claude")
	rep, err := s.Import(context.Background(), Skills, "tidy", "claude", p.ID)
	if err != nil || rep.Already || len(rep.Findings) != 0 {
		t.Fatalf("import = %+v, %v", rep, err)
	}
	imported := tree(t, home)
	sameLines(t, changes(t, home, start, imported), []string{
		"+ config/skills/tidy/SKILL.md", "+ config/skills/tidy/ref/form.md",
	})
	if c := component(t, s, Skills, "tidy"); c.Origin != "own" || c.Approval != ApprovalOwn {
		t.Errorf("the session shows %+v", c)
	}
	if _, err := os.Stat(filepath.Join(home, ".dotcrate", "state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an import made install records: %v", err)
	}

	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	installed := tree(t, home)
	sameLines(t, changes(t, home, imported, installed), []string{
		"+ .config/opencode/skills/tidy/SKILL.md", "+ .config/opencode/skills/tidy/ref/form.md",
		"+ .gemini/config/skills/tidy/SKILL.md", "+ .gemini/config/skills/tidy/ref/form.md",
		"~ .codex/skills/tidy/ref/form.md",
	})
	// the preview said so
	for runtime, w := range map[string]ImportEffect{"antigravity": EffectCreate, "claude": EffectTakeOver, "codex": EffectReplace, "opencode": EffectCreate, "pi": EffectNone} {
		if x := targetOf(t, p, runtime); x.Effect != w {
			t.Errorf("the preview said %s for %s", x.Effect, runtime)
		}
	}
	gens, err := s.Backups(filepath.Join(home, ".codex", "skills", "tidy", "ref", "form.md"))
	if err != nil || len(gens) != 1 {
		t.Errorf("backups of the replaced file = %v, %v", gens, err)
	}
	for _, v := range s.Status() {
		if v.Code != "OK" {
			t.Errorf("status after install: %v", v)
		}
	}

	if _, err := s.Run("uninstall"); err != nil {
		t.Fatal(err)
	}
	// what install took over is DotCrate's, so uninstall removes it; the
	// config keeps the component, and every file of the user stays
	sameLines(t, changes(t, home, start, tree(t, home)), []string{
		"+ config/skills/tidy/SKILL.md", "+ config/skills/tidy/ref/form.md",
		"- .claude/skills/tidy/SKILL.md", "- .claude/skills/tidy/ref/form.md",
		"- .codex/skills/tidy/SKILL.md", "- .codex/skills/tidy/ref/form.md",
	})
}

// An import undone before an install, as the preview says, leaves no
// trace outside DotCrate's own directory.
func TestImportUndoneBeforeAnInstall(t *testing.T) {
	repo, home := setupHome(t)
	s := load(t, repo, home)
	start := tree(t, home)
	p := mustPreview(t, s, Agents, "planner", "")
	if _, err := s.Import(context.Background(), Agents, "planner", "", p.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(p.ConfigDir, filepath.FromSlash(p.Dest))); err != nil {
		t.Fatal(err)
	}
	sameLines(t, changes(t, home, start, tree(t, home)), nil)
}

// The way back after an install, as the guide describes it: keep a copy,
// take the component out of the config, install, put the copy back.
func TestImportUndoneAfterAnInstall(t *testing.T) {
	repo, home := setupHome(t)
	s := load(t, repo, home)
	start := scenarioTree(t, home)
	yml := read(t, filepath.Join(repo, "install.yml"))
	p := mustPreview(t, s, Skills, "tidy", "claude")
	if _, err := s.Import(context.Background(), Skills, "tidy", "claude", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	replaced := filepath.Join(home, ".codex", "skills", "tidy", "ref", "form.md")
	gens, err := core.Backups(home, replaced)
	if err != nil || len(gens) != 1 {
		t.Fatalf("backups = %v, %v", gens, err)
	}

	kept := t.TempDir()
	component := filepath.Join(repo, "skills", "tidy")
	if err := os.CopyFS(kept, os.DirFS(component)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(component); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), strings.Replace(yml, "[tidy]", "[]", 1))
	if _, err := load(t, repo, home).Run("install"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".claude", ".codex"} {
		to := filepath.Join(home, dir, "skills", "tidy")
		for _, f := range []string{"SKILL.md", "ref/form.md"} {
			write(t, filepath.Join(to, filepath.FromSlash(f)), read(t, filepath.Join(kept, filepath.FromSlash(f))))
		}
	}
	write(t, replaced, read(t, gens[0]))
	write(t, filepath.Join(repo, "install.yml"), yml)
	after := scenarioTree(t, home)
	for p := range start {
		if after[p] != start[p] {
			t.Errorf("%s is not as it was", p)
		}
	}
	for p := range after {
		if _, ok := start[p]; !ok {
			t.Errorf("%s was left", p)
		}
	}
}

// Anything the preview showed that is different by the time of the import
// stops it, and the import itself changes nothing.
// matrix: block
func TestImportRefusesAStalePreview(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, repo, home string){
		"the same size with other bytes": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".claude", "skills", "tidy", "ref", "form.md"), "0ne\n")
		},
		"a new file in the component": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".claude", "skills", "tidy", "new.md"), "new\n")
		},
		"a secret in the component": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".claude", "skills", "tidy", ".env"), "SECRET-VALUE\n")
		},
		"the component is gone": func(t *testing.T, _, home string) {
			if err := os.RemoveAll(filepath.Join(home, ".claude", "skills", "tidy")); err != nil {
				t.Fatal(err)
			}
		},
		"DotCrate placed it meanwhile": func(t *testing.T, _, home string) {
			other := filepath.Join(home, "other-config")
			write(t, filepath.Join(other, "install.yml"), "runtimes:\n  claude:\n    skills: [tidy]\n")
			write(t, filepath.Join(other, "skills", "tidy", "SKILL.md"), tidy)
			write(t, filepath.Join(other, "skills", "tidy", "ref", "form.md"), "one\n")
			if _, err := load(t, other, home).Run("install"); err != nil {
				t.Fatal(err)
			}
		},
		"another runtime's copy changed": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".codex", "skills", "tidy", "SKILL.md"), tidy+"more\n")
		},
		"install.yml selects it elsewhere": func(t *testing.T, repo, _ string) {
			write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  pi:\n    skills: all\n")
		},
		"the config has another version now": func(t *testing.T, repo, _ string) {
			write(t, filepath.Join(repo, "skills", "tidy", "SKILL.md"), tidy+"more\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, home := setupHome(t)
			s := load(t, repo, home)
			p := mustPreview(t, s, Skills, "tidy", "claude")
			change(t, repo, home)
			before := tree(t, home)
			_, err := s.Import(context.Background(), Skills, "tidy", "claude", p.ID)
			if !errors.Is(err, ErrStaleImport) && !errors.Is(err, ErrNotImportable) {
				t.Errorf("err = %v", err)
			}
			sameLines(t, changes(t, home, before, tree(t, home)), nil)
		})
	}
	repo, home := setupHome(t)
	s := load(t, repo, home)
	for _, id := range []string{"", "0123456789abcdef"} {
		if _, err := s.Import(context.Background(), Skills, "tidy", "claude", id); !errors.Is(err, ErrStaleImport) {
			t.Errorf("ID %q: %v", id, err)
		}
	}
}

// duringCopy is a context that calls do once, as soon as the copy into
// the config has begun.
type duringCopy struct {
	context.Context
	begun string // exists while files are copied
	do    func()
}

func (c *duringCopy) Err() error {
	if _, err := os.Lstat(c.begun); err == nil && c.do != nil {
		do := c.do
		c.do = nil
		do()
	}
	return c.Context.Err()
}

func copying(ctx context.Context, repo string, do func()) context.Context {
	return &duringCopy{Context: ctx, begun: filepath.Join(repo, ".dotcrate-import", "new"), do: do}
}

// A change while the files are copied is found before the component
// appears in the config, also in a file that was copied before it.
// matrix: block
func TestImportRefusesAChangeDuringTheCopy(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, repo, home string){
		"install.yml": func(t *testing.T, repo, _ string) {
			write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  pi:\n    skills: all\n")
		},
		"a file that is copied": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".claude", "skills", "tidy", "ref", "form.md"), "0ne\n")
		},
		"a file that was not there": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".claude", "skills", "tidy", "new.md"), "new\n")
		},
		"the owner": func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".dotcrate", "state.json"), "{")
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, home := setupHome(t)
			s := load(t, repo, home)
			p := mustPreview(t, s, Skills, "tidy", "claude")
			ran := false
			var config map[string]string
			ctx := copying(context.Background(), repo, func() {
				ran = true
				change(t, repo, home)
				config = tree(t, repo)
			})
			if _, err := s.Import(ctx, Skills, "tidy", "claude", p.ID); err == nil || !ran {
				t.Fatalf("err = %v, changed %v", err, ran)
			}
			// only the half-made copy, which was there at that moment, is gone
			for _, c := range changes(t, home, config, tree(t, repo)) {
				if !strings.HasPrefix(c, "- config/.dotcrate-import/") {
					t.Error(c)
				}
			}
		})
	}
}

// An import that is stopped in the middle leaves nothing, the same
// command finishes it, and repeating it once more copies nothing.
// matrix: proceed
func TestImportRetriesAfterAnInterruption(t *testing.T) {
	repo, home := setupHome(t)
	s := load(t, repo, home)
	p := mustPreview(t, s, Skills, "tidy", "claude")
	start := tree(t, home)

	ctx, cancel := context.WithCancel(context.Background())
	if _, err := s.Import(copying(ctx, repo, cancel), Skills, "tidy", "claude", p.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	sameLines(t, changes(t, home, start, tree(t, home)), nil)

	// what a killed process leaves (core's TestApplyImportAfterAKilledOne)
	write(t, filepath.Join(repo, ".dotcrate-import", "new", "SKILL.md"), "half")
	if again := mustPreview(t, load(t, repo, home), Skills, "tidy", "claude"); again.ID != p.ID {
		t.Error("the leftovers change the preview")
	}
	if _, err := s.Import(context.Background(), Skills, "tidy", "claude", p.ID); err != nil {
		t.Fatal(err)
	}
	done := tree(t, home)
	sameLines(t, changes(t, home, start, done), []string{"+ config/skills/tidy/SKILL.md", "+ config/skills/tidy/ref/form.md"})

	rep, err := s.Import(context.Background(), Skills, "tidy", "claude", p.ID)
	if err != nil || !rep.Already {
		t.Errorf("a repeated import = %+v, %v", rep, err)
	}
	sameLines(t, changes(t, home, done, tree(t, home)), nil)

	// leftovers also go when the component is in the config already
	write(t, filepath.Join(repo, ".dotcrate-import", "new", "SKILL.md"), "half")
	if rep, err = s.Import(context.Background(), Skills, "tidy", "claude", p.ID); err != nil || !rep.Already {
		t.Errorf("a repeated import = %+v, %v", rep, err)
	}
	if _, err := os.Lstat(filepath.Join(repo, ".dotcrate-import")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the leftovers stay: %v", err)
	}
}

// lastErr is a context that calls do at the n-th look at it.
type lastErr struct {
	context.Context
	n, seen int
	do      func()
}

func (c *lastErr) Err() error {
	if c.seen++; c.seen == c.n {
		c.do()
	}
	return c.Context.Err()
}

// When the config cannot be read after the component landed, the error
// names the way back.
func TestImportSaysHowToUndoWhenTheConfigCannotBeRead(t *testing.T) {
	run := func(n int) (seen int, repo string, err error) {
		repo, home := setupHome(t)
		s := load(t, repo, home)
		p := mustPreview(t, s, Skills, "tidy", "claude")
		// the last look comes after the last check, just before the move
		ctx := &lastErr{Context: context.Background(), n: n, do: func() { write(t, filepath.Join(home, ".dotcrate", "state.json"), "{") }}
		_, err = s.Import(ctx, Skills, "tidy", "claude", p.ID)
		return ctx.seen, repo, err
	}
	looks, _, err := run(-1)
	if err != nil {
		t.Fatal(err)
	}
	_, repo, err := run(looks)
	dest := filepath.Join(repo, "skills", "tidy")
	if _, serr := os.Stat(dest); serr != nil {
		t.Fatalf("the component did not land: %v, %v", serr, err)
	}
	if err == nil || !strings.Contains(err.Error(), "could not be read again") || !strings.Contains(err.Error(), "to undo the import, delete "+dest) {
		t.Errorf("err = %v", err)
	}
}

// Staged edits would be lost by the import's fresh read, so they stop it.
func TestImportRefusesUnsavedEdits(t *testing.T) {
	repo, home := setupHome(t)
	s := load(t, repo, home)
	p := mustPreview(t, s, Skills, "tidy", "claude")
	if _, err := s.SetList("pi", Skills, []string{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(context.Background(), Skills, "tidy", "claude", p.ID); !errors.Is(err, ErrUnsaved) {
		t.Errorf("import: %v", err)
	}
	if _, err := s.PreviewImport(context.Background(), Skills, "tidy", "claude"); !errors.Is(err, ErrUnsaved) {
		t.Errorf("preview: %v", err)
	}
}

// The gates that the component fails are reported with the import.
func TestImportReportsNewFindings(t *testing.T) {
	repo, home := setupHome(t)
	write(t, filepath.Join(home, ".claude", "skills", "rough", "SKILL.md"), "no frontmatter\n")
	write(t, filepath.Join(repo, "skills", "older", "SKILL.md"), "no frontmatter either\n")
	s := load(t, repo, home)
	p := mustPreview(t, s, Skills, "rough", "")
	rep, err := s.Import(context.Background(), Skills, "rough", "", p.ID)
	if err != nil || len(rep.Findings) == 0 {
		t.Fatalf("import = %+v, %v", rep, err)
	}
	for _, f := range rep.Findings {
		if !strings.Contains(f.Path, "rough") || f.Level != "error" {
			t.Errorf("finding %+v", f)
		}
	}
}

// The link a migration case has in the way is named by the preview,
// refused by install, and gone after the handover the case describes.
func TestImportScenarioThroughTheHandover(t *testing.T) {
	home, want := importScenario(t, "linked-skill")
	repo := filepath.Join(home, "config")
	if err := os.RemoveAll(filepath.Join(repo, "skills")); err != nil { // not in the config yet
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	if _, err := preview(t, load(t, repo, home), Skills, "tidy-notes", ""); !errors.Is(err, ErrNotImportable) || !strings.Contains(err.Error(), "it is a link") {
		t.Fatalf("the link: %v", err)
	}
	for _, p := range want["handover"] {
		replaceLink(t, filepath.Join(home, filepath.FromSlash(p)))
	}
	before := scenarioTree(t, home)
	s := load(t, repo, home)
	p := mustPreview(t, s, Skills, "tidy-notes", "")
	if x := targetOf(t, p, "claude"); x.Effect != EffectTakeOver {
		t.Errorf("claude = %+v", x)
	}
	if _, err := s.Import(context.Background(), Skills, "tidy-notes", "", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	after := scenarioTree(t, home)
	for p := range before {
		if after[p] != before[p] {
			t.Errorf("changed %s", p)
		}
	}
	if len(after) != len(before)+2 { // the two files in the config
		t.Errorf("%d paths, want %d", len(after), len(before)+2)
	}
}
