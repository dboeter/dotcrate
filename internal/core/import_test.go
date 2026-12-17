package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func importFile(p, content string) ImportFile {
	sum := sha256.Sum256([]byte(content))
	return ImportFile{Path: p, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]),
		Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }}
}

// linkDir makes at lead to the directory target. On Windows it is a
// junction, which needs no privilege.
func linkDir(t *testing.T, target, at string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v: %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
}

// entries lists every path below dir, files with their content.
func entries(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		line := filepath.ToSlash(rel)
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			line += "=" + string(data)
		}
		out = append(out, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

func TestApplyImportCopiesTheWholeComponent(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	script := importFile("bin/run.sh", "echo\n")
	script.Executable = true
	err := ApplyImport(context.Background(), home, Import{RepoRoot: repo, Dest: "skills/tidy", Directory: true,
		Files: []ImportFile{importFile("SKILL.md", "main"), script, importFile("empty", ""), importFile(".env.example", "KEY=")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyImport(context.Background(), home, Import{RepoRoot: repo, Dest: "agents/helper.md", Files: []ImportFile{importFile("", "help")}}); err != nil {
		t.Fatal(err)
	}
	want := ". agents agents/helper.md=help skills skills/tidy skills/tidy/.env.example=KEY= skills/tidy/SKILL.md=main skills/tidy/bin skills/tidy/bin/run.sh=echo\n skills/tidy/empty="
	if got := entries(t, repo); got != want {
		t.Errorf("config = %q\nwant %q", got, want)
	}
	if runtime.GOOS != "windows" { // which has no executable bit
		for p, exec := range map[string]bool{"SKILL.md": false, "bin/run.sh": true} {
			fi, err := os.Stat(filepath.Join(repo, "skills", "tidy", p))
			if err != nil || (fi.Mode()&0o100 != 0) != exec {
				t.Errorf("%s: %v %v", p, fi.Mode(), err)
			}
		}
	}
}

// Whatever ApplyImport refuses leaves the config, upstream/ and what a
// link leads to exactly as they were.
// matrix: block
func TestApplyImportRefusesAndLeavesNothing(t *testing.T) {
	ok := []ImportFile{importFile("SKILL.md", "main")}
	failing := importFile("SKILL.md", "main")
	failing.Open = func() (io.ReadCloser, error) { return nil, errors.New("gone") }
	grown, shrunk, other := importFile("SKILL.md", "main"), importFile("SKILL.md", "main"), importFile("SKILL.md", "main")
	grown.Open, shrunk.Open, other.Open = importFile("", "main and more").Open, importFile("", "ma").Open, importFile("", "niam").Open
	ended, end := context.WithCancel(context.Background())
	end()
	for _, c := range []struct {
		name, want string
		im         Import
		ctx        context.Context
		setup      func(t *testing.T, repo string)
	}{
		{name: "below upstream", im: Import{Dest: "upstream/src", Files: ok}, want: "own component directories"},
		{name: "below upstream in another spelling", im: Import{Dest: "Upstream/src/skills/x", Files: ok}, want: "own component directories"},
		{name: "a file of the config", im: Import{Dest: "install.yml", Files: ok}, want: "own component directories"},
		{name: "a hidden directory", im: Import{Dest: ".git/hooks", Files: ok}, want: "own component directories"},
		{name: "outside the config", im: Import{Dest: "../skills/x", Files: ok}, want: "plain relative path"},
		{name: "a file outside the component", im: Import{Dest: "skills/x", Files: []ImportFile{importFile("../y", "")}}, want: "plain relative path"},
		{name: "an absolute file", im: Import{Dest: "skills/x", Files: []ImportFile{importFile("/y", "")}}, want: "plain relative path"},
		{name: "a name with a pipe", im: Import{Dest: "skills/x", Files: []ImportFile{importFile("a|b", "")}}, want: "a plan cannot hold"},
		{name: "a name with a line break", im: Import{Dest: "skills/x", Files: []ImportFile{importFile("a\nb", "")}}, want: "a plan cannot hold"},
		{name: "a file twice", im: Import{Dest: "skills/x", Files: []ImportFile{ok[0], ok[0]}}, want: "listed twice"},
		{name: "no file", im: Import{Dest: "skills/x"}, want: "0 files"},
		{name: "a secret-shaped file", im: Import{Dest: "skills/x", Files: []ImportFile{ok[0], importFile("deep/.env", "")}}, want: "secret-shaped"},
		{name: "a package manager's credentials", im: Import{Dest: "skills/x", Files: []ImportFile{ok[0], importFile("deep/.npmrc", "")}}, want: "secret-shaped"},
		{name: "a variant of .env", im: Import{Dest: "skills/x", Files: []ImportFile{ok[0], importFile(".env.Local", "")}}, want: "secret-shaped"},
		{name: "a secret-shaped name", im: Import{Dest: "skills/secrets", Files: ok}, want: "secret-shaped"},
		{name: "a file that cannot be opened", im: Import{Dest: "skills/x", Files: []ImportFile{importFile("a", "a"), failing}}, want: "gone"},
		{name: "a file that grew", im: Import{Dest: "skills/x", Files: []ImportFile{grown}}, want: "changed since it was read"},
		{name: "a file that shrank", im: Import{Dest: "skills/x", Files: []ImportFile{shrunk}}, want: "changed since it was read"},
		{name: "a file with other bytes", im: Import{Dest: "skills/x", Files: []ImportFile{other}}, want: "changed since it was read"},
		{name: "a stale preview", im: Import{Dest: "skills/x", Files: ok, Unchanged: func() error { return errors.New("stale") }}, want: "stale"},
		{name: "an ended context", im: Import{Dest: "skills/x", Files: ok}, ctx: ended, want: context.Canceled.Error()},
		{name: "a component already there", im: Import{Dest: "skills/x", Files: ok}, want: "never overwrites", setup: func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "skills", "x", "SKILL.md"), "mine")
		}},
		{name: "an empty directory already there", im: Import{Dest: "skills/x", Files: ok}, want: "never overwrites", setup: func(t *testing.T, repo string) {
			if err := os.MkdirAll(filepath.Join(repo, "skills", "x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a type directory that links into upstream", im: Import{Dest: "skills/x", Files: ok}, want: "not a real directory", setup: func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "upstream", "src", "skills", "y", "SKILL.md"), "theirs")
			linkDir(t, filepath.Join(repo, "upstream", "src", "skills"), filepath.Join(repo, "skills"))
		}},
		{name: "a file where the stage goes", im: Import{Dest: "skills/x", Files: ok}, want: "in the way", setup: func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, importStage), "mine")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			repo := filepath.Join(root, "config")
			write(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
			if c.setup != nil {
				c.setup(t, repo)
			}
			before := entries(t, root)
			c.im.RepoRoot, c.im.Directory = repo, true
			if c.ctx == nil {
				c.ctx = context.Background()
			}
			err := ApplyImport(c.ctx, t.TempDir(), c.im)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
			if after := entries(t, root); after != before {
				t.Errorf("left %q, want %q", after, before)
			}
		})
	}
}

// A single file never replaces one that appears at the last moment.
func TestApplyImportNeverReplacesAFile(t *testing.T) {
	repo := t.TempDir()
	dest := filepath.Join(repo, "agents", "helper.md")
	staged := filepath.Join(repo, "staged")
	write(t, dest, "mine")
	write(t, filepath.Join(staged, "helper.md"), "new")
	if err := publish(staged, dest, false); err == nil {
		t.Error("publish replaced a file")
	}
	if got := entries(t, filepath.Join(repo, "agents")); got != ". helper.md=mine" {
		t.Errorf("agents = %q", got)
	}
}

const killedImport = "DOTCRATE_TEST_KILLED_IMPORT"

func halfImport(repo string, die func()) Import {
	last := importFile("z.md", "last")
	if die != nil {
		last.Open = func() (io.ReadCloser, error) { die(); return nil, errors.New("still alive") }
	}
	return Import{RepoRoot: repo, Dest: "skills/tidy", Directory: true, Files: []ImportFile{importFile("SKILL.md", "main"), last}}
}

// A process that dies in the middle of the copy leaves nothing at the
// destination. The next import takes over its lock, removes its leftovers
// and finishes.
// matrix: proceed
func TestApplyImportAfterAKilledOne(t *testing.T) {
	if dir := os.Getenv(killedImport); dir != "" { // the process that dies
		_ = ApplyImport(context.Background(), filepath.Join(dir, "home"), halfImport(filepath.Join(dir, "config"), func() { os.Exit(7) }))
		os.Exit(1)
	}
	dir := t.TempDir()
	repo := filepath.Join(dir, "config")
	write(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
	cmd := exec.Command(os.Args[0], "-test.run=^TestApplyImportAfterAKilledOne$")
	cmd.Env = append(os.Environ(), killedImport+"="+dir)
	var exit *exec.ExitError
	if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("the killed import ended with %v: %s", err, out)
	}
	if got := entries(t, repo); !strings.Contains(got, "SKILL.md=main") || strings.Contains(got, "skills") {
		t.Fatalf("after the kill the config holds %q", got)
	}
	if err := ApplyImport(context.Background(), filepath.Join(dir, "home"), halfImport(repo, nil)); err != nil {
		t.Fatal(err)
	}
	if got, want := entries(t, repo), ". install.yml=runtimes: {}\n skills skills/tidy skills/tidy/SKILL.md=main skills/tidy/z.md=last"; got != want {
		t.Errorf("config = %q, want %q", got, want)
	}
}
