package core

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// installIn installs two skills and a settings file below home, and returns
// the function that plans them for any home that holds the same config. With
// old, the records are those of v0.3.0: they do not say which home they are
// for, but have the skill index. A skill can hold a directory of that name too.
func installIn(t *testing.T, home string, old bool) func(home string) (plan.Config, []plan.Record) {
	t.Helper()
	planFor := func(home string) (plan.Config, []plan.Record) {
		cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
		records := []plan.Record{renderRec(cfg, home, "drop.md"), renderRec(cfg, home, "keep.md"), mergeRec(cfg, home, "set.json")}
		if old {
			index, inner := renderRec(cfg, home, "index.txt"), renderRec(cfg, home, "inner.txt")
			index.Destination = filepath.Join(StateDir(home), "index.txt")
			inner.Destination = filepath.Join(StateDir(filepath.Join(home, ".a", "skill")), "inner.txt")
			records = append(records, index, inner)
		}
		return cfg, records
	}
	cfg, records := planFor(home)
	for _, r := range records {
		write(t, r.Source, `{"k": 1}`)
	}
	if _, err := ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	if old {
		_, entries, ok := strings.Cut(read(t, statePath(home)), `"entries"`)
		if !ok {
			t.Fatal("the state has no entries")
		}
		write(t, statePath(home), `{"entries"`+entries)
	}
	return planFor
}

// contents is every file below dir with its content.
func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			out[p] = read(t, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// eachRecord runs test with the records of this version and of v0.3.0.
func eachRecord(t *testing.T, test func(t *testing.T, old bool)) {
	t.Run("records", func(t *testing.T) { test(t, false) })
	t.Run("old records", func(t *testing.T) { test(t, true) })
}

// The copy is a home like the original, so what its plan dropped goes. It
// can also be made around the original: a trial home that became the real one.
//
// matrix: proceed
func TestACopiedHomeLeavesTheOriginalAlone(t *testing.T) {
	eachRecord(t, func(t *testing.T, old bool) {
		for verb, apply := range applies {
			for _, place := range []string{"beside", "around"} {
				t.Run(verb+" "+place, func(t *testing.T) {
					top := t.TempDir()
					home, twin := filepath.Join(top, "trial"), filepath.Join(top, "twin")
					if place == "around" {
						twin = top
					}
					planFor := installIn(t, home, old)
					if err := os.CopyFS(twin, os.DirFS(home)); err != nil {
						t.Fatal(err)
					}
					before := contents(t, home)
					cfg, records := planFor(twin)
					records = records[1:]
					vs, err := Status(cfg, twin, records)
					if err != nil {
						t.Fatal(err)
					}
					drop := filepath.Join(twin, ".rt", "skills", "drop.md")
					if bad := Discrepancies(vs); len(bad) != 1 || bad[0].Code != StatusStale || bad[0].Destination != drop {
						t.Errorf("status of the copy: %v, want only %s stale", bad, drop)
					}
					reports, err := apply(cfg, twin, records)
					if err != nil || len(reports) != 0 {
						t.Fatalf("reports %v, err %v", reports, err)
					}
					if after := contents(t, home); !maps.Equal(before, after) {
						t.Errorf("the original holds %v, want %v", slices.Sorted(maps.Keys(after)), slices.Sorted(maps.Keys(before)))
					}
					assertGone(t, drop)
					_, err = os.Stat(filepath.Join(twin, ".rt", "skills", "keep.md"))
					if there := err == nil; there != (verb == "install") {
						t.Errorf("after %s, keep.md is in the copy: %v", verb, there)
					}
				})
			}
		}
	})
}

// One home can have two names: a link to it, or another spelling where the
// file system ignores case. The records are about the same files.
func TestAHomeUnderAnotherName(t *testing.T) {
	names := map[string]func(t *testing.T, home string) string{
		"link": func(t *testing.T, home string) string {
			link := filepath.Join(t.TempDir(), "home")
			if err := os.Symlink(home, link); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			return link
		},
		"spelling": func(t *testing.T, home string) string {
			upper := strings.ToUpper(home)
			if _, err := os.Stat(upper); err != nil {
				t.Skip("this file system tells upper case from lower case")
			}
			return upper
		},
	}
	eachRecord(t, func(t *testing.T, old bool) {
		for name, rename := range names {
			t.Run(name, func(t *testing.T) {
				home := t.TempDir()
				planFor := installIn(t, home, old)
				other := rename(t, home)
				cfg, records := planFor(other)
				reports, err := ApplyInstall(cfg, other, records[1:])
				if err != nil || len(reports) != 0 {
					t.Fatalf("reports %v, err %v", reports, err)
				}
				if read(t, filepath.Join(home, ".rt", "skills", "keep.md")) != `{"k": 1}` {
					t.Error("keep.md changed")
				}
				assertGone(t, filepath.Join(home, ".rt", "skills", "drop.md"))
			})
		}
	})
}
