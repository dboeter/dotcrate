//go:build unix

package vet

import (
	"path/filepath"
	"syscall"
	"testing"

	"github.com/dboeter/dotcrate/internal/components"
)

// A FIFO in an own skill is no link into upstream/: the skill stays own
// (the junk gate reports the FIFO), and the gate does not refuse it.
func TestOwnSkillWithAFIFOStaysOwn(t *testing.T) {
	repo := fixture(t)
	dir := filepath.Join(repo, "skills", "mine")
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	c := components.Component{Type: components.Skill, Name: "mine", Origin: "own", Path: dir}
	if _, vendored, err := Inspect(repo, c); err != nil || vendored {
		t.Fatalf("Inspect = vendored %v, %v; want own", vendored, err)
	}
}
