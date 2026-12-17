package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var scenarioHeader = regexp.MustCompile(`(?m)^-- (.+?)(?: -> (.+?))? --\n`)

// importScenario unpacks testdata/import/<name>.txtar into a new home and
// returns it with the scenario's directives, by name. README.md beside the
// archives explains both.
func importScenario(t *testing.T, name string) (home string, directives map[string][]string) {
	t.Helper()
	home = t.TempDir()
	archive := strings.ReplaceAll(read(t, filepath.Join("testdata", "import", name+".txtar")), "\r\n", "\n")
	heads := scenarioHeader.FindAllStringSubmatchIndex(archive, -1)
	if len(heads) == 0 {
		t.Fatalf("%s holds no files", name)
	}
	directives = map[string][]string{}
	for _, line := range strings.Split(archive[:heads[0][0]], "\n") {
		key, value, ok := strings.Cut(line, ": ")
		switch key {
		case "install", "handover", "replaced", "adopted", "kept", "lost", "still", "manual", "found":
			if ok {
				directives[key] = append(directives[key], value)
			}
		}
	}
	for i, h := range heads {
		p := filepath.Join(home, filepath.FromSlash(archive[h[2]:h[3]]))
		if h[4] >= 0 {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			target := filepath.FromSlash(strings.ReplaceAll(archive[h[4]:h[5]], "{{HOME}}", filepath.ToSlash(home)))
			if err := os.Symlink(target, p); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			continue
		}
		end := len(archive)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		write(t, p, archive[h[1]:end])
	}
	return home, directives
}

// scenarioTree maps each path below root to its content or link target,
// following no link. DotCrate's own records are left out.
func scenarioTree(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		switch {
		case rel == ".dotcrate":
			return filepath.SkipDir
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			tree[filepath.ToSlash(rel)] = "link to " + target
			return err
		case !d.IsDir():
			tree[filepath.ToSlash(rel)] = read(t, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// The cases from the Dotagents migration, and what install does
// with each. TestImportScenariosAreGrouped uses the same cases.
func TestImportScenarios(t *testing.T) {
	archives, err := filepath.Glob(filepath.Join("testdata", "import", "*.txtar"))
	if err != nil || len(archives) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}
	for _, a := range archives {
		name := strings.TrimSuffix(filepath.Base(a), ".txtar")
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir()) // no git, no vendir
			home, want := importScenario(t, name)
			repo := filepath.Join(home, "config")
			before := scenarioTree(t, home)
			install := func() error {
				_, err := load(t, repo, home).Run("install")
				return err
			}
			if len(want["install"]) != 1 {
				t.Fatalf("want one install directive, got %q", want["install"])
			}
			if text, refused := strings.CutPrefix(want["install"][0], "refused "); refused {
				if err := install(); err == nil || !strings.Contains(err.Error(), text) {
					t.Fatalf("install: %v, want a refusal with %q", err, text)
				}
				after := scenarioTree(t, home)
				if len(after) != len(before) {
					t.Errorf("a refused install left %d paths, want %d", len(after), len(before))
				}
				for p := range before {
					if after[p] != before[p] {
						t.Errorf("a refused install changed %s", p)
					}
				}
				for _, p := range want["handover"] {
					replaceLink(t, filepath.Join(home, filepath.FromSlash(p)))
				}
				before = scenarioTree(t, home)
			}
			if err := install(); err != nil {
				t.Fatalf("install: %v", err)
			}
			after := scenarioTree(t, home)
			s := load(t, repo, home)
			backups := func(p string) int {
				gens, err := s.Backups(filepath.Join(home, filepath.FromSlash(p)))
				if err != nil {
					t.Fatalf("backups of %s: %v", p, err)
				}
				return len(gens)
			}
			for _, p := range want["replaced"] {
				if before[p] == "" || after[p] == before[p] || backups(p) == 0 {
					t.Errorf("%s was not replaced with a backup", p)
				}
			}
			for _, p := range want["adopted"] {
				if before[p] == "" || after[p] != before[p] || backups(p) != 0 {
					t.Errorf("%s was not adopted as it was", p)
				}
			}
			for _, p := range want["kept"] {
				if before[p] == "" || after[p] != before[p] {
					t.Errorf("%s was not kept", p)
				}
			}
			for _, key := range []string{"lost", "still"} {
				for _, d := range want[key] {
					p, text, _ := strings.Cut(d, " ")
					if !strings.Contains(before[p], text) || strings.Contains(after[p], text) != (key == "still") {
						t.Errorf("%s: %s %q does not hold", p, key, text)
					}
				}
			}
			for _, v := range s.Status() {
				if v.Code != "OK" {
					t.Errorf("status after install: %v", v)
				}
			}
		})
	}
}

// replaceLink puts a copy of what the link at p resolves to in its place.
func replaceLink(t *testing.T, p string) {
	t.Helper()
	from, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if fi.IsDir() {
		err = os.CopyFS(p, os.DirFS(from))
	} else {
		write(t, p, read(t, from))
	}
	if err != nil {
		t.Fatal(err)
	}
}
