package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// listing is Imports as stable lines, with home cut from every path.
func listing(t *testing.T, s *Session) []string {
	t.Helper()
	l, err := s.Imports(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.RecordsError != "" {
		t.Fatal(l.RecordsError)
	}
	var out []string
	add := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		for _, h := range []string{s.home + string(filepath.Separator), s.home} {
			line = strings.ReplaceAll(line, h, "")
		}
		out = append(out, strings.TrimSpace(filepath.ToSlash(line)))
	}
	for _, c := range l.Components {
		for _, p := range c.Copies {
			can := "can be imported"
			if p.Blocked != "" {
				can = "blocked"
			}
			extra := ""
			if p.State == FoundLinked {
				extra = " to " + p.Target
			}
			if p.SameAs != "" {
				extra += "; same as " + p.SameAs
			}
			if p.InTheWay {
				extra += "; in the way"
			}
			for _, d := range p.Differs {
				extra += "; " + d
			}
			if len(p.Lost) > 0 {
				extra += "; loses " + strings.Join(p.Lost, ",")
			}
			if len(p.Changed) > 0 {
				extra += "; changes " + strings.Join(p.Changed, ",")
			}
			if p.TranslateError != "" {
				extra += "; " + p.TranslateError
			}
			add("%s/%s: %s variant %d %s %s, %s%s", c.Type, c.Name, p.Runtime, p.Variant, p.State, p.Ownership, can, extra)
		}
		if c.Config != nil {
			extra := ""
			for _, d := range c.Config.Differs {
				extra += "; " + d
			}
			add("%s/%s: config %s variant %d%s", c.Type, c.Name, strings.TrimSuffix(c.Config.Origin+"/"+c.Config.Name, "/"), c.Config.Variant, extra)
		}
		if c.Npx != nil {
			add("%s/%s: npx skills from %s", c.Type, c.Name, c.Npx.From)
		}
	}
	for _, src := range l.Add {
		add("add %s %s: %s", src.URL, src.Ref, strings.Join(src.Paths, ","))
	}
	for _, h := range l.Handover {
		extra := ""
		if h.Differs {
			extra = ", save its copy first"
		}
		if h.Unselected {
			extra += ", selected for no runtime"
		}
		add("take %s out of npx skills%s", h.Name, extra)
	}
	for _, n := range l.Waits {
		add("install waits: %s: %s", n.Text, n.Command)
	}
	for _, p := range l.NpxUnread {
		add("npx skills: not read: %s", p)
	}
	if l.NpxError != "" {
		add("npx skills: %s", l.NpxError)
	}
	for _, n := range l.Notes {
		add("note %s %s: %s", n.Runtime, n.Path, n.Text)
	}
	return out
}

func sameLines(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Each case of the Dotagents migration groups and explains what stands
// there as its found: lines say, the same every time, and nothing in the
// home changes.
func TestImportScenariosAreGrouped(t *testing.T) {
	archives, err := filepath.Glob(filepath.Join("testdata", "import", "*.txtar"))
	if err != nil || len(archives) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}
	for _, a := range archives {
		name := strings.TrimSuffix(filepath.Base(a), ".txtar")
		t.Run(name, func(t *testing.T) {
			home, want := importScenario(t, name)
			s := load(t, filepath.Join(home, "config"), home)
			before := tree(t, home)
			for range 2 {
				sameLines(t, listing(t, s), want["found"])
			}
			sameTree(t, before, tree(t, home))
		})
	}
}

// sameTree fails for every path that was added, removed or changed. The
// lock files, which every command opens, are not compared.
func sameTree(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p := range before {
		if !strings.Contains(filepath.ToSlash(p), "/.dotcrate") && after[p] != before[p] {
			t.Errorf("changed %s:\n%q\n%q", p, before[p], after[p])
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok && !strings.Contains(filepath.ToSlash(p), "/.dotcrate") {
			t.Errorf("created %s", p)
		}
	}
}

// emptyConfig is a config that selects nothing, in a new home.
func emptyConfig(t *testing.T) (repo, home string) {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	home = t.TempDir()
	repo = filepath.Join(home, "config")
	write(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
	return repo, home
}

const tidy = "---\nname: tidy\ndescription: Tidy a page.\n---\n"

// Equal trees share a number wherever they stand, and a copy that
// differs only in a nested file does not, although its SKILL.md is equal.
// matrix: proceed
func TestImportsGroupByTheWholeTree(t *testing.T) {
	repo, home := emptyConfig(t)
	at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	for _, dir := range []string{".claude/skills", ".codex/skills", ".pi/agent/skills"} {
		write(t, at(dir+"/tidy/SKILL.md"), tidy)
		write(t, at(dir+"/tidy/ref/form.md"), "one\n")
	}
	write(t, at(".codex/skills/tidy/ref/form.md"), "two\n")
	write(t, at(".codex/skills/tidy/ref/more.md"), "more\n")
	write(t, at(".claude/skills/only/SKILL.md"), strings.ReplaceAll(tidy, "tidy", "only"))
	// the same name as another type is another component
	write(t, at(".claude/agents/tidy.md"), tidy+"\nTidy.\n")
	write(t, at(".claude/agents/notes.txt"), "stray\n")
	sameLines(t, listing(t, load(t, repo, home)), []string{
		"skills/only: claude variant 1 ok unmanaged, can be imported",
		"skills/tidy: claude variant 1 ok unmanaged, can be imported",
		"skills/tidy: codex variant 2 ok unmanaged, can be imported; ref/form.md differs; ref/more.md is only here",
		"skills/tidy: pi variant 1 ok unmanaged, can be imported",
		"agents/tidy: claude variant 1 ok unmanaged, can be imported",
		"note claude .claude/agents/notes.txt: no component: not a .md file",
	})
}

// A translated definition that is exactly what install writes is the same
// variant. Another one names the keys install would drop or overwrite,
// and a definition that a runtime cannot express says so.
// matrix: proceed
func TestImportsCompareTranslatedDefinitions(t *testing.T) {
	repo, home := emptyConfig(t)
	at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	def := "---\nname: checker\ndescription: Check a change.\n---\n\nCheck the change.\n"
	write(t, at(".claude/agents/checker.md"), def)
	write(t, at(".claude/agents/scoped.md"), strings.Replace(strings.ReplaceAll(def, "checker", "scoped"), "---\n\n", "tools: Bash(git *)\n---\n\n", 1))
	for runtime, p := range map[string]string{
		"codex": ".codex/agents/checker.toml", "opencode": ".config/opencode/agents/checker.md", "antigravity": ".gemini/config/agents/checker/agent.md",
	} {
		l, ok := locationOf(runtime, "agents", home)
		if !ok {
			t.Fatal(runtime)
		}
		data, err := l.Translate([]byte(def), at(p))
		if err != nil {
			t.Fatal(err)
		}
		write(t, at(p), string(data))
	}
	write(t, at(".codex/agents/alone.toml"), "name = \"alone\"\n")
	write(t, at(".codex/agents/scoped.toml"), "name = \"scoped\"\n")
	s := load(t, repo, home)
	sameLines(t, listing(t, s), []string{
		"agents/alone: codex variant 0 ok unmanaged, blocked",
		"agents/checker: antigravity variant 1 ok unmanaged, blocked",
		"agents/checker: claude variant 1 ok unmanaged, can be imported",
		"agents/checker: codex variant 1 ok unmanaged, blocked",
		"agents/checker: opencode variant 1 ok unmanaged, blocked",
		"agents/scoped: claude variant 1 ok unmanaged, can be imported",
		`agents/scoped: codex variant 0 ok unmanaged, blocked; install would refuse it: tool grant "Bash(git *)" is scoped and codex has no scoped grants; remove the scope or exclude the agent definition for codex`,
	})

	write(t, at(".codex/agents/checker.toml"), "name = \"checker\"\ndescription = \"Other.\"\nnickname_candidates = [\"Ada\"]\ndeveloper_instructions = \"\"\"\nCheck the change.\n\"\"\"\n")
	write(t, at(".config/opencode/agents/checker.md"), "---\ndescription: Check a change.\nmode: subagent\ntemperature: 0.1\n---\n\nAnother text.\n")
	got := listing(t, s)
	for _, w := range []string{
		"agents/checker: codex variant 0 ok unmanaged, blocked; loses nickname_candidates; changes description",
		"agents/checker: opencode variant 0 ok unmanaged, blocked; loses temperature; changes the text",
	} {
		if !slices.Contains(got, w) {
			t.Errorf("no line %q in\n%s", w, strings.Join(got, "\n"))
		}
	}
}

// What DotCrate placed is not offered, what it placed in part or cannot
// prove is explained, and unreadable records block everything.
func TestImportsExplainOwnership(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(home, ".claude", "skills")
	write(t, filepath.Join(skills, "alpha", "SKILL.md"), "edited\n")
	write(t, filepath.Join(skills, "beta", "mine.md"), "mine\n")
	l, err := s.Imports(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.Managed, []string{"skills/gamma", "agents/helper"}) {
		t.Errorf("managed = %v", l.Managed)
	}
	owners := map[string]string{}
	for _, c := range l.Components {
		for _, p := range c.Copies {
			if p.Runtime == "claude" {
				owners[c.Name] = p.Owner
				if p.Blocked == "" {
					t.Errorf("%s can be imported", c.Name)
				}
			}
		}
	}
	for name, text := range map[string]string{"alpha": "changed since", "beta": "some of its files"} {
		if !strings.Contains(owners[name], text) {
			t.Errorf("%s: owner %q, want %q", name, owners[name], text)
		}
	}

	write(t, filepath.Join(home, ".dotcrate", "state.json"), "{")
	if l, err = s.Imports(context.Background()); err != nil || l.RecordsError == "" {
		t.Fatalf("records error = %q, %v", l.RecordsError, err)
	}
	for _, c := range l.Components {
		for _, p := range c.Copies {
			if p.Blocked == "" {
				t.Errorf("%s can be imported without install records", p.Path)
			}
		}
	}
}

// The executable bit is not in a digest, so equal text has one number;
// the listing names the difference, against the first copy and the config.
func TestImportsNameAnExecutableBit(t *testing.T) {
	was := []InventoryFile{{Path: "SKILL.md", SHA256: "a", Mode: 0o644}, {Path: "run.sh", SHA256: "b", Mode: 0o755}}
	now := []InventoryFile{{Path: "SKILL.md", SHA256: "a", Mode: 0o744}, {Path: "run.sh", SHA256: "b", Mode: 0o644}}
	c := ImportComponent{Copies: []ImportCopy{
		{InventoryItem: InventoryItem{Digest: "d", Files: was}},
		{InventoryItem: InventoryItem{Digest: "d", Files: now}},
		{InventoryItem: InventoryItem{Digest: "d", Files: was}},
	}}
	number(&c)
	if c.Variants != 1 || c.Copies[1].Variant != 1 || len(c.Copies[0].Differs)+len(c.Copies[2].Differs) != 0 {
		t.Errorf("copies = %+v", c)
	}
	sameLines(t, c.Copies[1].Differs, []string{"SKILL.md is executable here", "run.sh is not executable here"})
}
