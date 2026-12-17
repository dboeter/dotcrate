package app

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// A junction needs no privilege to create, and Go does not report it as
// a symlink. The inventory stops at one all the same.
func TestInventoryStopsAtAJunction(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "skills", "theirs", "SKILL.md"), "OUTSIDE\n")
	write(t, filepath.Join(home, ".codex", "skills", "own", "SKILL.md"), "own\n")
	for at, target := range map[string]string{
		filepath.Join(home, ".claude"):                   outside,
		filepath.Join(home, ".codex", "skills", "there"): filepath.Join(outside, "skills", "theirs"),
	} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v: %s", err, out)
		}
	}
	v := inventory(t, home, outside)
	l := locationAt(t, runtimeOf(t, v, "claude"), filepath.Join(home, ".claude", "skills"))
	if l.State != FoundLinked || l.Link != filepath.Join(home, ".claude") || len(l.Items) != 0 {
		t.Errorf("location = %+v", l)
	}
	it := itemNamed(t, locationAt(t, runtimeOf(t, v, "codex"), filepath.Join(home, ".codex", "skills")), "there")
	want(t, it, FoundLinked, OwnerUncertain)
}
