//go:build unix

package core

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A FIFO as state.json is refused; reading it would wait forever. A link
// to a regular state file is still read.
func TestLoadStateTakesOnlyARegularFile(t *testing.T) {
	home := t.TempDir()
	p := statePath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadState(home); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("FIFO: err = %v", err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, maxState+1); err != nil {
		t.Fatal(err)
	}
	if _, err := loadState(home); err == nil || !strings.Contains(err.Error(), "over the limit") {
		t.Errorf("oversized: err = %v", err)
	}
	target, dest := filepath.Join(home, "real.json"), filepath.Join(home, "x")
	if err := os.WriteFile(target, []byte(`{"entries":{"`+dest+`":{"hash":"h"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if st, err := loadState(home); err != nil || st.Entries[dest].Hash != "h" {
		t.Errorf("link: %+v, %v", st, err)
	}
}
