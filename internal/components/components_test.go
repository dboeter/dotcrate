package components

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/manifest"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverBothTypes(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "skills", "tdd", "SKILL.md"), "x")
	write(t, filepath.Join(repo, "skills", ".gitkeep"), "")
	write(t, filepath.Join(repo, "agents", "tdd.md"), "x")
	write(t, filepath.Join(repo, "agents", ".gitkeep"), "")
	write(t, filepath.Join(repo, "agents", "notes.txt"), "x")
	write(t, filepath.Join(repo, "agents", "nested", "x.md"), "x")
	write(t, filepath.Join(repo, "upstream", "src", "agents", "reviewer.md"), "x")
	write(t, filepath.Join(repo, "upstream", "src", "skills", "pdf", "SKILL.md"), "x")
	got, err := Discover(repo)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, c := range got {
		rel, _ := filepath.Rel(repo, c.Path)
		lines = append(lines, string(c.Type)+" "+c.Key()+" "+filepath.ToSlash(rel))
	}
	want := []string{
		"skill own/tdd skills/tdd",
		"skill src/pdf upstream/src/skills/pdf",
		"agent definition own/tdd agents/tdd.md",
		"agent definition src/reviewer upstream/src/agents/reviewer.md",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("discovered:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestOverrideRenamesEveryTypeSharingTheKey(t *testing.T) {
	list := []Component{{Type: Skill, Name: "tdd", Origin: "own"}, {Type: Agent, Name: "tdd", Origin: "own"}}
	got, err := Resolve(list, map[string]string{"own/tdd": "my-tdd"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got {
		if c.Installed != "my-tdd" {
			t.Fatalf("%s own/tdd installed as %q", c.Type, c.Installed)
		}
	}
}

// matrix: block
func TestOverrideToUnsafeNameIsRefused(t *testing.T) {
	list := []Component{{Type: Skill, Name: "tdd", Origin: "own"}}
	for _, name := range []string{
		"", "../agents/evil", "a/b", `a\b`, "a: b", " x", "x y", ".hidden", "-flag",
		"true", "True", "NO", "yes", "on", "Off", "null", "123", "1.5", "1e3", "0x1f", "2001-01-01",
	} {
		_, err := Resolve(list, map[string]string{"own/tdd": name})
		if err == nil {
			t.Errorf("override to %q was accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), "own/tdd") {
			t.Errorf("override to %q: error does not name the key: %v", name, err)
		}
	}
	for _, name := range []string{"pstack-tdd", "my.skill", "a_b", "2fa-helper", "on-call", "no-op", "null-check", "true-north", "1.2.3"} {
		got, err := Resolve(list, map[string]string{"own/tdd": name})
		if err != nil {
			t.Errorf("override to %q refused: %v", name, err)
			continue
		}
		if got[0].Installed != name {
			t.Errorf("override to %q installed as %q", name, got[0].Installed)
		}
	}
}

// The key holds a component name, which can hold a line break.
func TestAnOverrideOfNothingIsRefused(t *testing.T) {
	list := []Component{{Type: Skill, Name: "tdd", Origin: "own"}}
	for _, name := range []string{"other", "nope", "a b"} { // whatever it says
		if _, err := Resolve(list, map[string]string{"own/nope": name}); err == nil || err.Error() != `override key "own/nope" matches no discovered component (want origin/name)` {
			t.Errorf("own/nope: %q: %v", name, err)
		}
	}
}

func TestARefusedOverrideStaysOnOneLine(t *testing.T) {
	_, err := Resolve([]Component{{Type: Skill, Name: "a\nb", Origin: "own"}}, map[string]string{"own/a\nb": "x y"})
	if err == nil || !strings.HasPrefix(err.Error(), `override own/a\nb: `) {
		t.Errorf("Resolve: %v", err)
	}
}

// resolved: two skills (b shipped twice by two origins) and one agent
// definition that shares the name a.
func resolved() []Component {
	return []Component{
		{Type: Skill, Name: "a", Origin: "own", Installed: "a"},
		{Type: Skill, Name: "b", Origin: "own", Installed: "b"},
		{Type: Skill, Name: "b", Origin: "src", Installed: "b"},
		{Type: Agent, Name: "a", Origin: "own", Installed: "a"},
	}
}

func keys(list []Component) string {
	var out []string
	for _, c := range list {
		out = append(out, c.Key())
	}
	return strings.Join(out, ",")
}

func TestSelect(t *testing.T) {
	for _, tc := range []struct {
		name string
		t    Type
		l    manifest.IncludeList
		want string
	}{
		{"absent", Skill, manifest.IncludeList{}, ""},
		{"all keeps resolved order and type", Skill, manifest.IncludeList{All: true}, "own/a,own/b,src/b"},
		{"all minus exclude", Skill, manifest.IncludeList{All: true, Exclude: []string{"b"}}, "own/a"},
		{"literal list order", Skill, manifest.IncludeList{Names: []string{"b", "a"}}, "own/b,src/b,own/a"},
		{"agent definitions", Agent, manifest.IncludeList{All: true}, "own/a"},
	} {
		got, err := Select(resolved(), tc.t, tc.l)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if keys(got) != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, keys(got), tc.want)
		}
	}
	if got, err := Select(resolved()[:3], Agent, manifest.IncludeList{All: true}); err != nil || len(got) != 0 {
		t.Errorf("all over zero agent definitions: got %v, %v; want nothing, no error", got, err)
	}
}

func TestSelectRejects(t *testing.T) {
	for _, tc := range []struct {
		name    string
		t       Type
		l       manifest.IncludeList
		wantErr string
	}{
		{"unknown include name", Skill, manifest.IncludeList{Names: []string{"ghost"}}, `unknown skill "ghost"`},
		{"unknown exclude name", Skill, manifest.IncludeList{All: true, Exclude: []string{"ghost"}}, `exclude names unknown skill "ghost"`},
		{"exclude of another type's name", Agent, manifest.IncludeList{All: true, Exclude: []string{"b"}}, `unknown agent definition "b"`},
		{"duplicate exclude", Skill, manifest.IncludeList{All: true, Exclude: []string{"a", "a"}}, `exclude repeats "a"`},
		{"duplicate exclude of what is still to come", Skill, manifest.IncludeList{All: true, Awaits: []string{"c", "c"}, AwaitsAll: true}, `exclude repeats "c"`},
		{"duplicate name of what is still to come", Skill, manifest.IncludeList{Names: []string{"a"}, Awaits: []string{"c", "c"}}, `include list names skill "c" twice`},
		{"exclude with literal list", Skill, manifest.IncludeList{Names: []string{"a"}, Exclude: []string{"b"}}, "literal list"},
		{"everything excluded", Skill, manifest.IncludeList{All: true, Exclude: []string{"a", "b"}}, "zero components"},
	} {
		_, err := Select(resolved(), tc.t, tc.l)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: want error containing %q, got %v", tc.name, tc.wantErr, err)
		}
	}
}
