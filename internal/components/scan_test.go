package components

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/manifest"
)

func skillMD(name string) string {
	return "---\nname: " + name + "\ndescription: " + name + " does things\n---\n# " + name + "\n"
}

func candLines(cs []Candidate) []string {
	var out []string
	for _, c := range cs {
		line := string(c.Type) + " " + c.Name + " " + c.Path
		if c.Problem != "" {
			line += " ! " + c.Problem
		}
		out = append(out, line)
	}
	return out
}

func TestScanFindsSkillsAtAnyDepthAndAgentsInAgentsDirs(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "skills", "tdd", "SKILL.md"), skillMD("tdd"))
	write(t, filepath.Join(root, "skills", "tdd", "nested", "SKILL.md"), skillMD("inner")) // inside a skill: not separate
	write(t, filepath.Join(root, "skills", "engineering", "review", "SKILL.md"), skillMD("review"))
	write(t, filepath.Join(root, "plugins", "x", "skills", "pdf", "SKILL.md"), skillMD("pdf"))
	write(t, filepath.Join(root, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: reviews\n---\n")
	write(t, filepath.Join(root, "agents", "renamed.md"), "---\nname: other\ndescription: x\n---\n")
	write(t, filepath.Join(root, "agents", "notes.txt"), "x")
	write(t, filepath.Join(root, "agents", "bare.md"), "no frontmatter")
	write(t, filepath.Join(root, "docs", "guide.md"), "x") // not in an agents/ dir
	write(t, filepath.Join(root, ".git", "skills", "x", "SKILL.md"), skillMD("x"))
	write(t, filepath.Join(root, "README.md"), "x")
	got, err := Scan(root, "fallback")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"skill pdf plugins/x/skills/pdf",
		"skill review skills/engineering/review",
		"skill tdd skills/tdd",
		"agent definition bare agents/bare.md ! frontmatter: missing opening delimiter; dotcrate check would reject it",
		"agent definition renamed agents/renamed.md ! frontmatter name \"other\" differs from file stem \"renamed\"; it cannot be vendored",
		"agent definition reviewer agents/reviewer.md",
	}
	if g := candLines(got); !reflect.DeepEqual(g, want) {
		t.Fatalf("Scan:\n%s\nwant:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	if got[5].Description != "reviews" || !strings.Contains(got[2].Preview, "# tdd") {
		t.Fatalf("description %q, preview %q", got[5].Description, got[2].Preview)
	}
}

func TestScanTakesARepoThatIsOneSkill(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "SKILL.md"), skillMD("solo"))
	write(t, filepath.Join(root, "agents", "x.md"), "---\nname: x\n---\n") // inside the skill
	got, err := Scan(root, "solo-skill")
	if err != nil {
		t.Fatal(err)
	}
	if g := candLines(got); !reflect.DeepEqual(g, []string{"skill solo ."}) {
		t.Fatalf("Scan = %v", g)
	}
}

func TestScanDoesNotFollowSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root, outside := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "evil", "SKILL.md"), skillMD("evil"))
	write(t, filepath.Join(outside, "secret.md"), "---\nname: secret\n---\n")
	if err := os.MkdirAll(filepath.Join(root, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "evil"), filepath.Join(root, "skills", "evil")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "agents", "secret.md")); err != nil {
		t.Fatal(err)
	}
	got, err := Scan(root, "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("Scan followed a symlink: %v", candLines(got))
	}
}

func cand(t Type, name, path string) Candidate { return Candidate{Type: t, Name: name, Path: path} }

func TestContentsPutsTopLevelPicksInOneEntry(t *testing.T) {
	got, _, err := Contents("acme", "https://x/acme", "main", []Candidate{
		cand(Skill, "b", "skills/b"), cand(Skill, "a", "skills/a"), cand(Agent, "rev", "agents/rev.md"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Content{{
		Path: "acme", URL: "https://x/acme", Ref: "main",
		IncludePaths: []string{"skills/{a,b}/**", "agents/rev.md"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Contents = %+v\nwant %+v", got, want)
	}
}

func TestContentsReRootsNestedPicksPerType(t *testing.T) {
	got, _, err := Contents("acme", "u", "main", []Candidate{
		cand(Skill, "pdf", "plugins/x/skills/pdf"), cand(Agent, "rev", "agents/rev.md"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Content{
		{Path: "acme/skills", URL: "u", Ref: "main", NewRootPath: "plugins/x/skills", IncludePaths: []string{"plugins/x/skills/pdf/**"}},
		{Path: "acme/agents", URL: "u", Ref: "main", NewRootPath: "agents", IncludePaths: []string{"agents/rev.md"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Contents = %+v\nwant %+v", got, want)
	}
}

func TestContentsSplitsATypeWithSeveralParentsIntoSources(t *testing.T) {
	got, _, err := Contents("mp", "u", "main", []Candidate{
		cand(Skill, "tdd", "skills/engineering/tdd"), cand(Skill, "review", "skills/engineering/review"),
		cand(Skill, "grill", "skills/productivity/grill"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Content{
		{Path: "mp-engineering/skills", URL: "u", Ref: "main", NewRootPath: "skills/engineering", IncludePaths: []string{"skills/engineering/{review,tdd}/**"}},
		{Path: "mp-productivity/skills", URL: "u", Ref: "main", NewRootPath: "skills/productivity", IncludePaths: []string{"skills/productivity/grill/**"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Contents = %+v\nwant %+v", got, want)
	}
}

func TestContentsNamesSeveralParentsByTheirPathWithoutTheTypeDir(t *testing.T) {
	got, _, err := Contents("acme", "u", "main", []Candidate{
		cand(Skill, "a", "skills/a"), cand(Skill, "c", "plugins/x/skills/c"), cand(Agent, "rev", "agents/rev.md"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range got {
		paths = append(paths, c.Path+" <- "+c.NewRootPath)
	}
	want := []string{"acme-plugins-x/skills <- plugins/x/skills", "acme/skills <- skills", "acme/agents <- agents"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths %v, want %v", paths, want)
	}
}

func TestContentsForARepoThatIsOneSkill(t *testing.T) {
	got, _, err := Contents("solo", "u", "v1", []Candidate{cand(Skill, "solo", ".")})
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Content{{Path: "solo/skills/solo", URL: "u", Ref: "v1", ExcludePaths: []string{".git/**"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Contents = %+v\nwant %+v", got, want)
	}
}

func TestContentsRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		source string
		picks  []Candidate
	}{
		"no picks":            {"acme", nil},
		"bad source name":     {"Acme Corp", []Candidate{cand(Skill, "a", "skills/a")}},
		"glob in a name":      {"acme", []Candidate{cand(Skill, "a*", "skills/a*")}},
		"brace in a path":     {"acme", []Candidate{cand(Skill, "a", "sk{i}lls/a")}},
		"duplicate name":      {"acme", []Candidate{cand(Skill, "a", "skills/x/a"), cand(Skill, "a", "skills/y/a")}},
		"flagged candidate":   {"acme", []Candidate{{Type: Agent, Name: "r", Path: "agents/r.md", Problem: "name differs"}}},
		"backslash in a path": {"acme", []Candidate{cand(Skill, "a", `skills\a`)}},
	} {
		if _, _, err := Contents(tc.source, "u", "main", tc.picks); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSourceNameFromURL(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/mattpocock/skills":      "mattpocock-skills",
		"https://github.com/Vercel-Labs/Skills.git": "vercel-labs-skills",
		"git@github.com:acme/agent_kit.git":         "acme-agent_kit",
		"file:///tmp/x/solo":                        "x-solo",
		"file:///D:/a/_temp/ex":                     "temp-ex",
		"file:///tmp/._-x/solo_":                    "x-solo_",
		"file:///技能/库":                              "source",
		"":                                          "source",
	} {
		got := SourceName(url)
		if got != want {
			t.Errorf("SourceName(%q) = %q, want %q", url, got, want)
		}
		if !validSource.MatchString(got) {
			t.Errorf("SourceName(%q) = %q, which Contents refuses", url, got)
		}
	}
}

func TestHostsAppendsToEntriesWhoseLayoutFits(t *testing.T) {
	entries := []manifest.Source{
		{Name: "acme", ContentPath: "acme", IncludePaths: []string{"skills/a/**", "agents/rev.md"}},
		{Name: "mp-eng", ContentPath: "mp-eng/skills", NewRootPath: "skills/engineering", IncludePaths: []string{"skills/engineering/tdd/**"}},
		{Name: "all", ContentPath: "all/skills", NewRootPath: "plugins/skills"}, // takes everything: never a host
	}
	hosted, hostOf, rest, err := Hosts([]Candidate{
		cand(Skill, "b", "skills/b"), cand(Agent, "lint", "agents/lint.md"),
		cand(Skill, "review", "skills/engineering/review"),
		cand(Skill, "pdf", "plugins/skills/pdf"), cand(Skill, "x", "other/x"),
	}, entries)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"acme":          {"skills/b/**", "agents/lint.md"},
		"mp-eng/skills": {"skills/engineering/review/**"},
	}
	if !reflect.DeepEqual(hosted, want) {
		t.Fatalf("hosted %v, want %v", hosted, want)
	}
	if g := candLines(rest); !reflect.DeepEqual(g, []string{"skill pdf plugins/skills/pdf", "skill x other/x"}) {
		t.Fatalf("rest %v", g)
	}
	if hostOf["skills/engineering/review"] != "mp-eng/skills" || hostOf["agents/lint.md"] != "acme" || hostOf["other/x"] != "" {
		t.Fatalf("hostOf %v", hostOf)
	}
}

func TestContentsTakesSkillDirectoriesAtTheTop(t *testing.T) {
	got, sourceOf, err := Contents("acme", "u", "main", []Candidate{cand(Skill, "foo", "foo"), cand(Skill, "bar", "bar")})
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Content{{Path: "acme/skills", URL: "u", Ref: "main", IncludePaths: []string{"{bar,foo}/**"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Contents = %+v\nwant %+v", got, want)
	}
	if sourceOf["foo"] != "acme" {
		t.Fatalf("sourceOf %v", sourceOf)
	}
	// mixed with nested picks, the top-level group keeps the plain name
	got, sourceOf, err = Contents("acme", "u", "main", []Candidate{cand(Skill, "foo", "foo"), cand(Skill, "pdf", "plugins/skills/pdf")})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range got {
		paths = append(paths, c.Path+" <- "+c.NewRootPath+" "+strings.Join(c.IncludePaths, ","))
	}
	if !reflect.DeepEqual(paths, []string{"acme/skills <-  foo/**", "acme-plugins/skills <- plugins/skills plugins/skills/pdf/**"}) {
		t.Fatalf("paths %v", paths)
	}
	if sourceOf["plugins/skills/pdf"] != "acme-plugins" || sourceOf["foo"] != "acme" {
		t.Fatalf("sourceOf %v", sourceOf)
	}
}

func TestHostsTakesTopSkillDirsAndSkipsEntriesWithExcludes(t *testing.T) {
	entries := []manifest.Source{
		{Name: "top", ContentPath: "top/skills", IncludePaths: []string{"foo/**"}},
		{Name: "ex", ContentPath: "ex", IncludePaths: []string{"skills/a/**"}, ExcludePaths: []string{"skills/b/**"}},
	}
	hosted, _, rest, err := Hosts([]Candidate{cand(Skill, "bar", "bar"), cand(Skill, "b", "skills/b")}, entries)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(hosted, map[string][]string{"top/skills": {"bar/**"}}) || len(rest) != 1 || rest[0].Name != "b" {
		t.Fatalf("hosted %v, rest %v", hosted, candLines(rest))
	}
}

// A directory holding HOOK.md is a hook component candidate, named after
// the directory; its HOOK.md needs a description and no name. A folder
// holding SKILL.md stays a skill even when it has a HOOK.md.
func TestScanFindsHookComponents(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "hooks", "guard", "HOOK.md"), "---\ndescription: blocks rm -rf\nclaude:\n  PreToolUse: []\n---\n")
	write(t, filepath.Join(root, "hooks", "guard", "guard.sh"), "echo\n")
	write(t, filepath.Join(root, "hooks", "lib", "HOOK.md"), "---\ndescription: shared helpers\n---\n")
	write(t, filepath.Join(root, "hooks", "named", "HOOK.md"), "---\nname: named\ndescription: x\n---\n")
	write(t, filepath.Join(root, "hooks", "nodesc", "HOOK.md"), "---\nrequires: [lib]\n---\n")
	write(t, filepath.Join(root, "extra", "both", "SKILL.md"), skillMD("both"))
	write(t, filepath.Join(root, "extra", "both", "HOOK.md"), "---\ndescription: x\n---\n")
	got, err := Scan(root, "fallback")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"skill both extra/both",
		"hook guard hooks/guard",
		"hook lib hooks/lib",
		"hook named hooks/named ! HOOK.md sets name, but a hook's directory is its name; dotcrate would refuse it",
		"hook nodesc hooks/nodesc ! HOOK.md frontmatter lacks description; dotcrate check would reject it",
	}
	if g := candLines(got); !reflect.DeepEqual(g, want) {
		t.Fatalf("Scan:\n%s\nwant:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	if got[1].Description != "blocks rm -rf" || !strings.Contains(got[1].Preview, "PreToolUse") {
		t.Fatalf("guard: %+v", got[1])
	}
}

// Hook picks vendor like skills: their directories, beside other types.
func TestContentsVendorsHookDirectories(t *testing.T) {
	got, _, err := Contents("acme", "https://x/acme", "main", []Candidate{
		cand(Hook, "guard", "hooks/guard"), cand(Hook, "lib", "hooks/lib"), cand(Skill, "a", "skills/a"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Content{{
		Path: "acme", URL: "https://x/acme", Ref: "main",
		IncludePaths: []string{"skills/a/**", "hooks/{guard,lib}/**"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Contents = %+v\nwant %+v", got, want)
	}
}

// A refused pick is an error, which can take several lines; the borrowed name
// in it takes one.
func TestCheckPickKeepsANameOnOneLine(t *testing.T) {
	for _, c := range []Candidate{
		{Name: "x", Path: "skills/a\nb/x", Problem: "frontmatter: one\ntwo"},
		{Name: "a\nb", Path: "skills/a\nb"},
		{Name: "x", Path: "skills/a\nb/x"},
	} {
		if err := checkPick(c); err == nil || strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: %v", c.Path, err)
		}
	}
}
