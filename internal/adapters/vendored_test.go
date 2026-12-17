package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A settings: or instructions: file under upstream/, as written or
// through a symlink, would reach the runtime without dotcrate review's
// approval, so the plan refuses it before any mutation, naming the key.
// matrix: block
func TestVendoredSettingsOrInstructionsFileIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ key, rel string }{
		"settings under upstream":     {"settings", "upstream/anthropic-skills/settings.json"},
		"instructions under upstream": {"instructions", "upstream/anthropic-skills/CLAUDE.md"},
		"settings through a link":     {"settings", "linked/settings.json"},
		"instructions through a link": {"instructions", "linked/CLAUDE.md"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := fixture(t, "runtimes:\n  claude:\n    "+c.key+": "+c.rel+"\n")
			up := filepath.Join(cfg.RepoRoot, "upstream", "anthropic-skills")
			write(t, filepath.Join(up, "settings.json"), `{"model": "opus"}`)
			write(t, filepath.Join(up, "CLAUDE.md"), "# vendored\n")
			if err := os.Symlink(up, filepath.Join(cfg.RepoRoot, "linked")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			_, err := ClaudePlan(cfg, home)
			if err == nil || !strings.Contains(err.Error(), "vendored file under upstream/") || !strings.Contains(err.Error(), c.key) {
				t.Fatalf("err = %v, want the vendored %s refused", err, c.key)
			}
		})
	}
	// an own file beside upstream/ still plans
	cfg, home := fixture(t, "runtimes:\n  claude:\n    instructions: upstream-notes/CLAUDE.md\n")
	write(t, filepath.Join(cfg.RepoRoot, "upstream-notes", "CLAUDE.md"), "# mine\n")
	if _, err := ClaudePlan(cfg, home); err != nil {
		t.Fatal(err)
	}
}

// On a file system that ignores case (Windows, macOS by default),
// Upstream/ opens upstream/, so the plan refuses that spelling too.
func TestVendoredFileIsRefusedUnderAnotherCaseSpelling(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    instructions: Upstream/anthropic-skills/CLAUDE.md\n")
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "anthropic-skills", "CLAUDE.md"), "# vendored\n")
	if _, err := os.Stat(filepath.Join(cfg.RepoRoot, "Upstream", "anthropic-skills", "CLAUDE.md")); err != nil {
		t.Skip("the temp directory's file system is case-sensitive")
	}
	_, err := ClaudePlan(cfg, home)
	if err == nil || !strings.Contains(err.Error(), "vendored file under upstream/") {
		t.Fatalf("err = %v, want Upstream/ refused as upstream/", err)
	}
}

// resolveLinks follows links component by component with os.Readlink,
// the call that also reads a Windows junction, which
// filepath.EvalSymlinks does not follow. Junctions need Windows, so
// this checks it against EvalSymlinks on relative, absolute and nested
// links into a directory below upstream/.
func TestResolveLinksFollowsEveryComponent(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "upstream", "pkg", "src")
	write(t, filepath.Join(src, "CLAUDE.md"), "# vendored\n")
	links := map[string]string{
		"rel":         filepath.Join("upstream", "pkg"),
		"abs":         src,
		"nested":      "rel",
		"rel-up-down": filepath.Join("upstream", "..", "rel"),
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	for _, rel := range []string{"rel/src/CLAUDE.md", "abs/CLAUDE.md", "nested/src/CLAUDE.md", "rel-up-down/src/../src/CLAUDE.md"} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		want, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := resolveLinks(p); got != want {
			t.Errorf("resolveLinks(%s) = %s, want %s", rel, got, want)
		}
		if !vendoredFile(root, p) {
			t.Errorf("vendoredFile(%s) = false, want true", rel)
		}
	}
	// a missing tail stays as written below the resolved part, where
	// EvalSymlinks fails, so only resolveLinks finds upstream/ there
	missing := filepath.Join(root, "rel", "gone", "x")
	if got, want := resolveLinks(missing), filepath.Join(root, "upstream", "pkg", "gone", "x"); got != want {
		t.Errorf("missing tail: got %s, want %s", got, want)
	}
	if !vendoredFile(root, missing) {
		t.Error("vendoredFile(rel/gone/x) = false, want true")
	}
}
