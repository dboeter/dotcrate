package plan

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// Before a fetch of a source, the config is known without its components and
// without each name that one of them can have. What is wrong for any component
// stays, since no fetch changes that.
func TestBeforeKeepsWhatNoFetchChanges(t *testing.T) {
	repo := t.TempDir()
	for _, dir := range []string{"skills/mine", "upstream/one/skills/x", "upstream/two/skills/y"} {
		if err := os.MkdirAll(filepath.Join(repo, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	yml := `presets:
  p: [mine, x]
overrides:
  one/x: x2
  one/same: same
  one/bad: "a b"
  own/nope: other
runtimes:
  claude:
    skills: preset:p
    agents: [a]
  codex:
    skills: {all: true, exclude: [y, x2, mine]}
  opencode:
    skills: {all: true, exclude: [x2]}
  pi:
    skills: ["preset:p", y]
`
	if err := os.WriteFile(filepath.Join(repo, "install.yml"), []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{RepoRoot: repo}
	if same, err := cfg.Before(nil); err != nil || !reflect.DeepEqual(same, cfg) {
		t.Errorf("without a source: %+v, %v", same, err)
	}
	known, err := cfg.Before([]string{"one"})
	if err != nil {
		t.Fatal(err)
	}
	found, err := known.Discover()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, c := range found {
		keys = append(keys, c.Key())
	}
	if !slices.Equal(keys, []string{"own/mine", "two/y"}) {
		t.Errorf("components = %v", keys)
	}
	inst, err := known.LoadInstall()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"own/nope": "other"}; !reflect.DeepEqual(inst.Overrides, want) {
		t.Errorf("overrides = %v, want %v", inst.Overrides, want)
	}
	if want := map[string]string{"one/x": "x2", "one/same": "same", "one/bad": "a b"}; !reflect.DeepEqual(inst.Awaits, want) {
		t.Errorf("the overrides that wait = %v, want %v", inst.Awaits, want)
	}
	for name, want := range map[string]manifest.IncludeList{
		"claude":   {Names: []string{"mine"}, Preset: "p", Awaits: []string{"x"}},
		"codex":    {Awaits: []string{"y", "x2", "mine"}, AwaitsAll: true},
		"opencode": {All: true, Awaits: []string{"x2", "mine", "y"}, AwaitsAll: true},
		"pi":       {Names: []string{"preset:p", "y"}},
	} {
		if got := inst.Runtimes[name].Skills; !reflect.DeepEqual(got, want) {
			t.Errorf("skills of %s = %+v, want %+v", name, got, want)
		}
	}
	for _, c := range []struct {
		runtime, name string
		want          bool
	}{
		{"claude", "x", true}, {"claude", "mine", false}, {"claude", "z", false}, // a list of names
		{"codex", "z", true}, {"codex", "mine", false}, {"codex", "x2", false}, // all but some
		{"opencode", "z", true}, {"opencode", "mine", false}, {"opencode", "x2", false},
		{"pi", "z", false}, {"antigravity", "z", false},
	} {
		if got := inst.Runtimes[c.runtime].Skills.Awaited(c.name); got != c.want {
			t.Errorf("%s waits for the skill %s: %v", c.runtime, c.name, got)
		}
	}
	for name, want := range map[string]bool{"claude": true, "codex": true, "pi": false} {
		if got := inst.Runtimes[name].Skills.AwaitsAny(); got != want {
			t.Errorf("%s waits for a skill: %v", name, got)
		}
	}
	if got := inst.Runtimes["claude"].Agents; !reflect.DeepEqual(got, manifest.IncludeList{Awaits: []string{"a"}}) {
		t.Errorf("agents of claude = %+v", got)
	}
	if again, err := cfg.LoadInstall(); err != nil || len(again.Overrides) != 4 || len(again.Runtimes["claude"].Skills.Names) != 2 {
		t.Errorf("the config itself changed: %+v, %v", again, err)
	}
}
