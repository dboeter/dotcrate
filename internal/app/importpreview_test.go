package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// preview runs PreviewImport and fails the test when anything in home
// changed, the lock files apart.
func preview(t *testing.T, s *Session, typ ComponentType, name, from string) (ImportPreview, error) {
	t.Helper()
	before := tree(t, s.home)
	p, err := s.PreviewImport(context.Background(), typ, name, from)
	sameTree(t, before, tree(t, s.home))
	return p, err
}

func mustPreview(t *testing.T, s *Session, typ ComponentType, name, from string) ImportPreview {
	t.Helper()
	p, err := preview(t, s, typ, name, from)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func targetOf(t *testing.T, p ImportPreview, runtime string) ImportTarget {
	t.Helper()
	i := slices.IndexFunc(p.Targets, func(x ImportTarget) bool { return x.Runtime == runtime })
	if i < 0 {
		t.Fatalf("the preview has no target %s", runtime)
	}
	return p.Targets[i]
}

// One preview names every file that is copied, and what the next install
// does at each runtime: create, take over, change, wait for a handover,
// or nothing. It changes nothing itself.
func TestImportPreviewNamesEveryPath(t *testing.T) {
	repo, home := emptyConfig(t)
	at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	write(t, filepath.Join(repo, "install.yml"), `runtimes:
  antigravity:
    skills: [tidy]
  claude:
    skills: all
  codex:
    skills: all
  opencode:
    skills: []
`)
	for _, dir := range []string{".claude/skills", ".codex/skills", ".pi/agent/skills"} {
		write(t, at(dir+"/tidy/SKILL.md"), tidy)
		write(t, at(dir+"/tidy/ref/form.md"), "one\n")
	}
	write(t, at(".codex/skills/tidy/ref/form.md"), "two\n")
	write(t, at(".codex/skills/tidy/local.md"), "mine\n")
	s := load(t, repo, home)
	p := mustPreview(t, s, Skills, "tidy", "claude")

	var files []string
	for _, f := range p.Files {
		rel, _ := filepath.Rel(home, f.From)
		files = append(files, filepath.ToSlash(rel)+" -> "+f.To)
	}
	sameLines(t, files, []string{
		".claude/skills/tidy/SKILL.md -> skills/tidy/SKILL.md",
		".claude/skills/tidy/ref/form.md -> skills/tidy/ref/form.md",
	})
	for runtime, w := range map[string]ImportEffect{
		"antigravity": EffectCreate, "claude": EffectTakeOver, "codex": EffectReplace, "opencode": EffectNone, "pi": EffectNone,
	} {
		if x := targetOf(t, p, runtime); x.Effect != w || x.Reason == "" {
			t.Errorf("%s: %s (%s), want %s", runtime, x.Effect, x.Reason, w)
		}
	}
	codex := targetOf(t, p, "codex")
	if !slices.Equal(codex.Replaced, []string{"ref/form.md"}) || !slices.Equal(codex.Kept, []string{"local.md"}) {
		t.Errorf("codex = %+v", codex)
	}
	if !targetOf(t, p, "pi").Present || targetOf(t, p, "opencode").Present {
		t.Error("Present does not say what stands there")
	}

	if again := mustPreview(t, s, Skills, "tidy", "claude"); again.ID != p.ID {
		t.Errorf("the same preview has the IDs %s and %s", p.ID, again.ID)
	}
	write(t, at(".claude/skills/tidy/ref/form.md"), "0ne\n") // same size
	if changed := mustPreview(t, s, Skills, "tidy", "claude"); changed.ID == p.ID {
		t.Error("another content has the same ID")
	}
}

// A choice, a form that cannot be taken, a link, unclear ownership and an
// occupied name each stop the import with a reason, and nothing changes.
// matrix: block
func TestImportRefusals(t *testing.T) {
	const helper = "---\nname: helper\ndescription: d\n---\n\nHelp.\n"
	for _, c := range []struct {
		name, want string
		typ        ComponentType
		comp, from string
		setup      func(t *testing.T, repo string, at func(string) string)
	}{
		{"two contents", "choose one with --from claude or --from codex", Skills, "tidy", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			write(t, at(".codex/skills/tidy/SKILL.md"), tidy+"more\n")
		}},
		{"a copy that cannot be read in full", "codex (1 of its entries could not be taken in", Skills, "tidy", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			write(t, at(".codex/skills/tidy/SKILL.md"), tidy)
			write(t, at(".codex/skills/tidy/.env"), "SECRET-VALUE\n")
		}},
		{"a secret-shaped file", ".env", Skills, "tidy", "claude", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			write(t, at(".claude/skills/tidy/.env"), "SECRET-VALUE\n")
		}},
		{"a translated form", "codex keeps agents in its own form", Agents, "helper", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".codex/agents/helper.toml"), "name = \"helper\"\n")
		}},
		{"a translated form that says something else", "choose one with --from claude", Agents, "helper", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/agents/helper.md"), helper)
			write(t, at(".codex/agents/helper.toml"), "name = \"helper\"\n")
		}},
		{"no SKILL.md", "holds no SKILL.md", Skills, "tidy", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/skills/tidy/README.md"), tidy)
		}},
		{"nothing there", "no runtime has such a component", Skills, "tidy", "", func(*testing.T, string, func(string) string) {}},
		{"not in that runtime", "codex has no such component", Skills, "tidy", "codex", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
		}},
		{"a name that leaves the directory", "no runtime has such a component", Skills, "../tidy", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/tidy/SKILL.md"), tidy)
		}},
		{"a name YAML reads as a boolean", "reads as a YAML boolean", Skills, "yes", "", func(t *testing.T, _ string, at func(string) string) {
			write(t, at(".claude/skills/yes/SKILL.md"), tidy)
		}},
		{"another version in the config", "already has another version", Skills, "tidy", "", func(t *testing.T, repo string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			write(t, filepath.Join(repo, "skills", "tidy", "SKILL.md"), tidy+"more\n")
		}},
		{"a vendored component of that name", "already has src/tidy", Skills, "tidy", "", func(t *testing.T, repo string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			write(t, filepath.Join(repo, "upstream", "src", "skills", "tidy", "SKILL.md"), tidy)
		}},
		{"a file in its place", "exists already and cannot be compared", Skills, "tidy", "", func(t *testing.T, repo string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			write(t, filepath.Join(repo, "skills", "tidy"), "a file\n")
		}},
		{"an override that waits for it", "remove that override first", Skills, "tidy", "", func(t *testing.T, repo string, at func(string) string) {
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
			// one key renames every type: the agent definition it was meant for, and the import
			write(t, filepath.Join(repo, "agents", "tidy.md"), tidy)
			write(t, filepath.Join(repo, "install.yml"), "overrides:\n  own/tidy: neat\nruntimes: {}\n")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, home := emptyConfig(t)
			c.setup(t, repo, func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) })
			_, err := preview(t, load(t, repo, home), c.typ, c.comp, c.from)
			if !errors.Is(err, ErrNotImportable) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want a refusal with %q", err, c.want)
			}
			if err != nil && strings.Contains(err.Error(), "SECRET-VALUE") {
				t.Errorf("the refusal quotes a file: %v", err)
			}
		})
	}
}

// Install records that break after the config was loaded stop the import.
func TestImportNeedsReadableInstallRecords(t *testing.T) {
	repo, home := emptyConfig(t)
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), tidy)
	s := load(t, repo, home)
	write(t, filepath.Join(home, ".dotcrate", "state.json"), "{")
	if _, err := preview(t, s, Skills, "tidy", ""); !errors.Is(err, ErrNotImportable) || !strings.Contains(err.Error(), "no ownership is known") {
		t.Errorf("err = %v", err)
	}
}

// What DotCrate placed is never offered again: not whole, not with files
// of the user beside it, not after an edit.
func TestImportRefusesWhatDotCratePlaced(t *testing.T) {
	repo, home := fixture(t)
	if _, err := load(t, repo, home).Run("install"); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(home, ".codex", "skills")
	write(t, filepath.Join(skills, "beta", "mine.md"), "mine\n")
	write(t, filepath.Join(skills, "gamma", "SKILL.md"), "edited\n")
	for _, name := range []string{"alpha", "beta"} { // another config that has neither
		if err := os.RemoveAll(filepath.Join(repo, "skills", name)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
	s := load(t, repo, home)
	for name, want := range map[string]string{"alpha": "placed it already", "beta": "some of its files", "gamma": "already has src-a/gamma"} {
		if _, err := preview(t, s, Skills, name, "codex"); !errors.Is(err, ErrNotImportable) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}

// An import whose result install could not place says so before anything
// is copied, since one refused component stops every install.
func TestImportPreviewPredictsARefusedInstall(t *testing.T) {
	repo, home := emptyConfig(t)
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    agents: all\n  codex:\n    agents: all\n  opencode:\n    agents: all\n")
	write(t, filepath.Join(home, ".claude", "agents", "helper.md"), "---\nname: helper\ndescription: d\neffort: max\n---\n\nHelp.\n")
	p := mustPreview(t, load(t, repo, home), Agents, "helper", "")
	if x := targetOf(t, p, "codex"); x.Effect != EffectFails || !strings.Contains(x.Reason, "effort") {
		t.Errorf("codex = %+v", x)
	}
	if x := targetOf(t, p, "opencode"); x.Effect != EffectCreate {
		t.Errorf("opencode = %+v", x)
	}
	if len(p.Files) != 1 || p.Files[0].To != "agents/helper.md" {
		t.Errorf("files = %+v", p.Files)
	}
}

// Each migration case either previews what its install directives later
// do, or refuses the link in the way. Component, runtime and outcome are
// written out here; the files are the scenario's.
func TestImportScenariosPreview(t *testing.T) {
	for _, c := range []struct {
		scenario   string
		typ        ComponentType
		comp, from string
		refusal    string // empty when the config already has it
	}{
		{"linked-skill", Skills, "tidy-notes", "claude", "cannot be compared with it"},
		{"shared-skills-directory", Skills, "draw-charts", "", "it is a link"},
		{"shared-skills-directory", Skills, "gone", "", "it is a link"},
		{"linked-agents-directory", Agents, "planner", "", "agents was not read, it is a link and was not followed"},
		{"same-name-other-content", Skills, "tidy-notes", "", "already has another version"},
		{"translated-definition", Agents, "checker", "", "choose one with --from claude"},
		{"translated-definition", Agents, "checker", "claude", ""},
		{"hooks-from-several-tools", Hooks, "session-tool", "", "holds no HOOK.md"},
	} {
		t.Run(c.scenario+" "+c.comp, func(t *testing.T) {
			home, _ := importScenario(t, c.scenario)
			p, err := preview(t, load(t, filepath.Join(home, "config"), home), c.typ, c.comp, c.from)
			if c.refusal == "" {
				if err != nil || !p.InConfig || len(p.Files) != 0 {
					t.Fatalf("preview = %+v, %v", p, err)
				}
				if x := targetOf(t, p, "codex"); x.Effect != EffectReplace || !strings.Contains(x.Reason, "loses nickname_candidates") {
					t.Errorf("codex = %+v", x)
				}
				return
			}
			if !errors.Is(err, ErrNotImportable) || !strings.Contains(err.Error(), c.refusal) {
				t.Errorf("err = %v, want a refusal with %q", err, c.refusal)
			}
		})
	}
	// the one skill of a case that only the runtime has
	home, _ := importScenario(t, "same-name-other-content")
	if p := mustPreview(t, load(t, filepath.Join(home, "config"), home), Skills, "private", ""); p.InConfig || len(p.Files) != 1 {
		t.Errorf("private = %+v", p)
	}
}

// A link where install would write is named as a handover when install
// refuses it, and as a change when install replaces it.
func TestImportPreviewNamesTheHandover(t *testing.T) {
	repo, home := emptyConfig(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "tidy", "SKILL.md"), "OUTSIDE\n")
	write(t, filepath.Join(outside, "helper.md"), "OUTSIDE\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude: {skills: all, agents: all}\n  codex: {skills: all}\n  pi: {skills: all}\n  opencode: {skills: all, agents: all}\n")
	at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
	write(t, at(".claude/skills/tidy/ref/form.md"), "one\n")
	link(t, filepath.Join(outside, "tidy"), at(".codex/skills/tidy"))
	link(t, outside, at(".pi/agent/skills"))
	write(t, at(".config/opencode/skills/tidy/SKILL.md"), tidy)
	link(t, outside, at(".config/opencode/skills/tidy/ref"))
	p := mustPreview(t, load(t, repo, home), Skills, "tidy", "claude")
	for runtime, l := range map[string]string{"codex": ".codex/skills/tidy", "pi": ".pi/agent/skills", "opencode": ".config/opencode/skills/tidy/ref"} {
		if x := targetOf(t, p, runtime); x.Effect != EffectHandover || !strings.Contains(x.Reason, at(l)+" is a link to "+outside) {
			t.Errorf("%s = %+v", runtime, x)
		}
	}

	write(t, at(".claude/agents/helper.md"), "---\nname: helper\ndescription: d\n---\n\nHelp.\n")
	link(t, filepath.Join(outside, "helper.md"), at(".config/opencode/agents/helper.md"))
	p = mustPreview(t, load(t, repo, home), Agents, "helper", "claude")
	if x := targetOf(t, p, "opencode"); x.Effect != EffectReplace || x.Reason != "a link to "+filepath.Join(outside, "helper.md")+", which stays as it is" {
		t.Errorf("opencode = %+v", x)
	}
}
