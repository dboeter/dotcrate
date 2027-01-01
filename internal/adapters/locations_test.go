package adapters

import (
	"path/filepath"
	"testing"

	"github.com/dboeter/dotcrate/internal/components"
)

// Every destination of every runtime leads back to that runtime, and a
// component's file to the name it was installed under.
func TestPlaceOfFindsEveryDestination(t *testing.T) {
	home := t.TempDir()
	hooks := map[string]string{"antigravity": ".gemini/config/hooks.json", "claude": ".claude/settings.json", "codex": ".codex/hooks.json", "freehand": ".freehand/config.json"}
	for _, rt := range Runtimes() {
		for _, l := range rt.Locations(home) {
			if l.Unsupported != "" {
				if p, ok := PlaceOf(home, l.Path); ok {
					t.Errorf("%s: %s is not managed, got %+v", rt.Name, l.Path, p)
				}
				continue
			}
			want, path := Place{Runtime: rt.Name, Hooks: l.Path == filepath.Join(home, filepath.FromSlash(hooks[rt.Name]))}, l.Path
			if l.Directory() {
				base := l.EntryBase("some-name")
				_, file, _ := l.EntryName(base)
				path = filepath.Join(l.Path, base, filepath.FromSlash(file))
				want.Name = "some-name"
				for _, typ := range components.Types {
					if locationKinds[typ] == l.Kind {
						want.Type = typ
					}
				}
			}
			if got, ok := PlaceOf(home, path); !ok || got != want {
				t.Errorf("PlaceOf(%s) = %+v, %v, want %+v", path, got, ok, want)
			}
		}
	}
	for _, path := range []string{
		filepath.Join(home, "notes.md"), filepath.Join(home, ".claude"), home,
		// in a directory a runtime reads, but not as one of its components
		filepath.Join(home, ".codex", "agents", "foo.md"),
		filepath.Join(home, ".claude", "agents", "sub", "foo.md"),
		filepath.Join(home, ".claude", "skills", "notes.md"),
	} {
		if p, ok := PlaceOf(home, path); ok {
			t.Errorf("PlaceOf(%s) = %+v, want none", path, p)
		}
	}
}
