package core

import (
	"os"
	"path/filepath"
	"testing"
)

// The state directory table of docs/plans/dotcrate-upgrade.md. Locks
// alone do not make a directory count.
func TestStateDirKeepsALegacyRecord(t *testing.T) {
	cases := []struct {
		name    string
		files   []string
		want    string
		refused bool
	}{
		{"fresh", nil, ".dotcrate", false},
		{"legacy", []string{".downhaul/state.json"}, ".downhaul", false},
		{"legacy snapshots only", []string{".downhaul/upstream-snapshots/k/x"}, ".downhaul", false},
		{"legacy locks only", []string{".downhaul/lock", ".downhaul/repos/a.lock"}, ".dotcrate", false},
		{"new", []string{".dotcrate/state.json"}, ".dotcrate", false},
		{"new and legacy locks", []string{".dotcrate/state.json", ".downhaul/lock"}, ".dotcrate", false},
		{"legacy and new locks", []string{".downhaul/state.json", ".dotcrate/lock"}, ".downhaul", false},
		{"both", []string{".downhaul/state.json", ".dotcrate/backups/x"}, ".downhaul", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			for _, f := range c.files {
				p := filepath.Join(home, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := StateDir(home); got != filepath.Join(home, c.want) {
				t.Errorf("StateDir = %s, want %s", got, c.want)
			}
			if err := CheckStateDir(home); (err != nil) != c.refused {
				t.Errorf("CheckStateDir = %v, want refused %v", err, c.refused)
			}
			if _, err := loadState(home); (err != nil) != c.refused {
				t.Errorf("loadState = %v, want refused %v", err, c.refused)
			}
		})
	}
}
