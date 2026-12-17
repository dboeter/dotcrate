package manifest

import (
	"os"
	"path/filepath"
	"testing"
)

// Either legacy file keeps both legacy names; files of both generations
// are refused.
func TestMachineFileNames(t *testing.T) {
	cases := []struct {
		name         string
		files        []string
		lock, ledger string
		refused      bool
	}{
		{"none", nil, "dotcrate.lock", "dotcrate.vetted", false},
		{"new lock", []string{"dotcrate.lock"}, "dotcrate.lock", "dotcrate.vetted", false},
		{"legacy lock", []string{"downhaul.lock"}, "downhaul.lock", "downhaul.vetted", false},
		{"legacy ledger", []string{"downhaul.vetted"}, "downhaul.lock", "downhaul.vetted", false},
		{"both locks", []string{"dotcrate.lock", "downhaul.lock"}, "downhaul.lock", "downhaul.vetted", true},
		{"one file each", []string{"dotcrate.vetted", "downhaul.lock"}, "downhaul.lock", "downhaul.vetted", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.files {
				if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if l, v := LockName(dir), LedgerName(dir); l != c.lock || v != c.ledger {
				t.Errorf("names %s, %s; want %s, %s", l, v, c.lock, c.ledger)
			}
			if err := CheckNames(dir); (err != nil) != c.refused {
				t.Errorf("CheckNames = %v, want refused %v", err, c.refused)
			}
		})
	}
}
