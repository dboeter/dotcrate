package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/manifest"
)

// addEnv makes an empty config (no sources) and a local remote holding
// skills at the top and nested, an agent definition and a hook
// component. It needs git,
// and vendir when the test fetches, on PATH (git's helpers need the
// rest of PATH), and skips without them; CI has git only.
func addEnv(t *testing.T, vendir bool) (repo, home, remote string) {
	t.Helper()
	bins := []string{"git"}
	if vendir {
		bins = append(bins, "vendir")
	}
	for _, bin := range bins {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home = t.TempDir()
	repo = filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    agents: all\n")
	write(t, filepath.Join(repo, "skills", "own", "SKILL.md"), "---\nname: own\ndescription: own skill\n---\n")
	src := t.TempDir()
	for p, body := range map[string]string{
		"skills/a/SKILL.md":           "---\nname: a\ndescription: a skill\n---\n# A\n",
		"skills/b/SKILL.md":           "---\nname: b\ndescription: b skill\n---\n",
		"plugins/x/skills/c/SKILL.md": "---\nname: c\ndescription: c skill\n---\n",
		"agents/rev.md":               "---\nname: rev\ndescription: reviews\n---\n",
		"hooks/guard/HOOK.md":         "---\ndescription: guards\n---\n",
		"skills/own/SKILL.md":         "---\nname: own\ndescription: shares the own skill's name\n---\n",
		"README.md":                   "not a component\n",
	} {
		write(t, filepath.Join(src, filepath.FromSlash(p)), body)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(src)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	return repo, home, u.String()
}

func browse(t *testing.T, s *Session, remote string) BrowseView {
	t.Helper()
	b, err := s.Browse(context.Background(), remote, "")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBrowseListsCandidatesWithoutWriting(t *testing.T) {
	repo, home, remote := addEnv(t, false)
	s := load(t, repo, home)
	b := browse(t, s, remote)
	var paths []string
	for _, c := range b.Candidates {
		paths = append(paths, string(c.Type)+" "+c.Path)
	}
	want := []string{"skills plugins/x/skills/c", "skills skills/a", "skills skills/b", "skills skills/own", "agents agents/rev.md", "hooks hooks/guard"}
	if !slices.Equal(paths, want) {
		t.Fatalf("candidates %v, want %v", paths, want)
	}
	if b.Ref != "main" || len(b.Commit) != 40 || b.Name == "" {
		t.Fatalf("browse %+v", b)
	}
	if _, err := os.Stat(filepath.Join(repo, "sources.yml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("browse wrote sources.yml")
	}
}

func TestAddVendorsThePicksAtTheBrowsedCommit(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	b := browse(t, s, remote)
	rep, err := s.Add(context.Background(), b, "acme", []string{"skills/a", "plugins/x/skills/c", "agents/rev.md"})
	if err != nil {
		t.Fatalf("add: %v\n%+v", err, rep)
	}
	if len(rep.Changes) == 0 {
		t.Fatal("no change report")
	}
	found, err := components.Discover(repo)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range found {
		if c.Origin != components.OriginOwn {
			got = append(got, string(c.Type)+" "+c.Key())
		}
	}
	want := []string{"skill acme/a", "skill acme-plugins-x/c", "agent definition acme/rev"}
	if !slices.Equal(got, want) {
		t.Fatalf("vendored %v, want %v", got, want)
	}
	pins, err := manifest.LoadLockPins(repo)
	if err != nil {
		t.Fatal(err)
	}
	for p, sha := range pins {
		if sha != b.Commit {
			t.Errorf("%s pinned at %s, want the browsed %s", p, sha, b.Commit)
		}
	}
	// vendir wrote the lock in its own form, filling in what dotcrate left out
	if lock := read(t, filepath.Join(repo, "dotcrate.lock")); !strings.Contains(lock, "commitTitle: init") {
		t.Fatalf("dotcrate.lock is not vendir's:\n%s", lock)
	}
	if rep, err := s.Run("check"); err != nil {
		t.Fatalf("check after add: %v\n%+v", err, rep.Findings)
	}
	if len(s.Sources()) != 3 {
		t.Fatalf("sources %+v", s.Sources())
	}
}

// matrix: block
func TestAddRestoresBothManifestsWhenTheFetchFails(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	write(t, filepath.Join(repo, "sources.yml"), "# keep me\napiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories: []\n")
	s := load(t, repo, home)
	b := browse(t, s, remote)
	b.Commit = strings.Repeat("0", 40) // no such commit: vendir fails
	before, _ := os.ReadFile(filepath.Join(repo, "sources.yml"))
	rep, err := s.Add(context.Background(), b, "acme", []string{"skills/a"})
	if err == nil || !rep.Failed {
		t.Fatalf("add of a missing commit: %v, %+v", err, rep)
	}
	after, _ := os.ReadFile(filepath.Join(repo, "sources.yml"))
	if !bytes.Equal(before, after) {
		t.Fatalf("sources.yml not restored:\n%s", after)
	}
	if _, err := os.Stat(filepath.Join(repo, "dotcrate.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("dotcrate.lock left behind")
	}
}

// matrix: block
func TestAddRefusals(t *testing.T) {
	repo, home, remote := addEnv(t, false)
	s := load(t, repo, home)
	b := browse(t, s, remote)
	ctx := context.Background()
	if _, err := s.Add(ctx, b, "acme", []string{"skills/nope"}); err == nil {
		t.Error("an unknown pick was accepted")
	}
	write(t, filepath.Join(repo, "upstream", "taken", "x"), "x")
	if _, err := s.Add(ctx, b, "taken", []string{"skills/a"}); err == nil {
		t.Error("a name upstream/ already holds was accepted")
	}
	if _, err := s.Toggle("claude", Skills, "own", false); err == nil {
		t.Fatal("setup: toggling the last own skill off should be refused")
	}
	if _, err := s.SetList("claude", Skills, []string{"own"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, b, "acme", []string{"skills/a"}); !errors.Is(err, ErrUnsaved) {
		t.Errorf("add with staged edits: %v, want ErrUnsaved", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "sources.yml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused add wrote sources.yml")
	}
}

// PlanAdd refuses a new source name that sources.yml or upstream/
// already uses, so the add job's pre-check stops it before the job
// drops the browse result.
func TestPlanAddRefusesATakenSourceName(t *testing.T) {
	repo, home, remote := addEnv(t, false)
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n"+
		"      - path: decl\n        git: {url: file:///elsewhere, ref: main}\n        includePaths: [skills/z/**]\n")
	write(t, filepath.Join(repo, "upstream", "taken", "x"), "x")
	s := load(t, repo, home)
	b := browse(t, s, remote)
	for name, want := range map[string]string{
		"decl":  `sources.yml already declares source "decl"`,
		"taken": "upstream/taken already exists",
	} {
		if _, err := s.PlanAdd(b, name, []string{"skills/a"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("PlanAdd as %s: %v, want %q", name, err, want)
		}
	}
	if lines, err := s.PlanAdd(b, "fresh", []string{"skills/a"}); err != nil || len(lines) != 1 || lines[0].Source != "fresh" {
		t.Errorf("PlanAdd as fresh: %+v, %v", lines, err)
	}
}

// A pick sharing an existing component's installed name vendors fine
// but fails the collision gate; Add reports check's findings so the
// operator learns it before install.
func TestAddReportsCheckFindings(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	rep, err := s.Add(context.Background(), browse(t, s, remote), "acme", []string{"skills/own"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if !slices.ContainsFunc(rep.Findings, func(f FindingView) bool { return f.Level == "error" && f.Gate == "collision" }) {
		t.Fatalf("no collision finding in %+v", rep.Findings)
	}
}

func TestBrowseSourceMarksVendoredThenExtendsInPlace(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	ctx := context.Background()
	if _, err := s.Add(ctx, browse(t, s, remote), "acme", []string{"skills/a"}); err != nil {
		t.Fatal(err)
	}
	b, err := s.BrowseSource(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	pins, _ := manifest.LoadLockPins(repo)
	if b.Source != "acme" || b.Commit != pins["upstream/acme"] || b.Ref != "main" || b.Name == "acme" {
		t.Fatalf("browse %+v, pins %v", b, pins)
	}
	vendored := map[string]string{}
	for _, c := range b.Candidates {
		vendored[c.Path] = c.Vendored
	}
	if vendored["skills/a"] != "acme" || vendored["skills/b"] != "" {
		t.Fatalf("vendored %v", vendored)
	}
	if _, err := s.Add(ctx, b, "", []string{"skills/a"}); !errors.Is(err, ErrVendored) {
		t.Fatalf("picking a vendored candidate: %v, want ErrVendored", err)
	}
	plan, err := s.PlanAdd(b, "", []string{"skills/b", "plugins/x/skills/c"})
	if err != nil {
		t.Fatal(err)
	}
	want := []AddLine{{Path: "skills/b", Source: "acme", Extends: true}, {Path: "plugins/x/skills/c", Source: b.Name}}
	if !slices.Equal(plan, want) {
		t.Fatalf("plan %+v, want %+v", plan, want)
	}

	lockBefore := read(t, filepath.Join(repo, "dotcrate.lock"))
	rep, err := s.Add(ctx, b, "", []string{"skills/b"})
	if err != nil {
		t.Fatalf("extend: %v\n%+v", err, rep)
	}
	for _, c := range rep.Changes {
		if c.Kind != "added" {
			t.Errorf("extending changed more than it added: %+v", c)
		}
	}
	if read(t, filepath.Join(repo, "dotcrate.lock")) != lockBefore {
		t.Fatal("extending a source rewrote dotcrate.lock")
	}
	found, _ := components.Discover(repo)
	if !slices.ContainsFunc(found, func(c components.Component) bool { return c.Key() == "acme/b" }) {
		t.Fatal("the extension is not discovered under acme")
	}
	if len(s.Sources()) != 1 {
		t.Fatalf("extending made a new source: %+v", s.Sources())
	}
	if rep, err := s.Run("check"); err != nil {
		t.Fatalf("check after extend: %v\n%+v", err, rep.Findings)
	}
}

// matrix: block
func TestBrowseSourceRefusesDisagreeingOrMissingPins(t *testing.T) {
	repo, home, remote := addEnv(t, false)
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n"+
		"      - path: two/skills\n        git: {url: "+remote+", ref: main}\n        newRootPath: skills\n        includePaths: [skills/a/**]\n"+
		"      - path: two/agents\n        git: {url: "+remote+", ref: main}\n        newRootPath: agents\n        includePaths: [agents/rev.md]\n"+
		"      - path: bare\n        git: {url: "+remote+", ref: main}\n        includePaths: [skills/b/**]\n")
	write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n- path: upstream\n  contents:\n"+
		"  - path: two/skills\n    git: {sha: "+strings.Repeat("1", 40)+"}\n  - path: two/agents\n    git: {sha: "+strings.Repeat("2", 40)+"}\n")
	s := load(t, repo, home)
	for _, src := range []string{"two", "bare", "nope"} {
		if _, err := s.BrowseSource(context.Background(), src); err == nil {
			t.Errorf("BrowseSource(%s) succeeded", src)
		}
	}
}

// matrix: block
func TestAddRefusesAVendoredCandidate(t *testing.T) {
	repo, home, remote := addEnv(t, false)
	s := load(t, repo, home)
	b := browse(t, s, remote)
	b.Candidates[1].Vendored = "acme" // skills/a, as BrowseSource marks it
	if _, err := s.Add(context.Background(), b, "x", []string{b.Candidates[1].Path}); !errors.Is(err, ErrVendored) {
		t.Fatalf("add of a vendored candidate: %v, want ErrVendored", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "sources.yml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused add wrote sources.yml")
	}
}

// matrix: block
func TestAddRollsBackWhenDiscoveryMissesAPick(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	b := browse(t, s, remote)
	// a candidate the commit does not hold: the fetch succeeds, vendoring nothing for it
	b.Candidates = append(b.Candidates, CandidateView{Type: Skills, Name: "ghost", Path: "skills/ghost"})
	// skills/a vendors files before the undo removes them again
	rep, err := s.Add(context.Background(), b, "acme", []string{"skills/a", "skills/ghost"})
	if err == nil || !rep.Failed || !strings.Contains(err.Error(), "skills/ghost") {
		t.Fatalf("add of a ghost: %v, %+v", err, rep)
	}
	if len(rep.Changes) != 0 {
		t.Errorf("an undone add reports changes: %+v", rep.Changes)
	}
	for _, f := range []string{"sources.yml", "dotcrate.lock"} {
		if _, err := os.Stat(filepath.Join(repo, f)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind", f)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "upstream", "acme")); !errors.Is(err, os.ErrNotExist) {
		t.Error("upstream/acme left behind")
	}
	if len(s.Sources()) != 0 {
		t.Fatalf("sources after rollback: %+v", s.Sources())
	}
}

// matrix: block
func TestAddRefusesWhenTheLockChangedSinceLoad(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	ctx := context.Background()
	if _, err := s.Add(ctx, browse(t, s, remote), "acme", []string{"skills/a"}); err != nil {
		t.Fatal(err)
	}
	b, err := s.BrowseSource(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(repo, "dotcrate.lock")
	moved := strings.Replace(read(t, lock), b.Commit, strings.Repeat("9", 40), 1)
	write(t, lock, moved) // dotcrate update in another terminal
	if _, err := s.Add(ctx, b, "", []string{"skills/b"}); !errors.Is(err, ErrChangedOnDisk) {
		t.Fatalf("add after the pin moved: %v, want ErrChangedOnDisk", err)
	}
	if read(t, lock) != moved {
		t.Fatal("a refused add rewrote dotcrate.lock")
	}
}

// A cancel during the add must not cancel its undo: the undo's fetch
// puts upstream/ back to the restored manifests either way.
func TestAddUndoesWhenCancelled(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	if _, err := s.Add(context.Background(), browse(t, s, remote), "acme", []string{"skills/a"}); err != nil {
		t.Fatal(err)
	}
	b, err := s.BrowseSource(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(repo, "sources.yml"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = s.Add(ctx, b, "", []string{"skills/b"}) // extends acme
	if err == nil || !strings.Contains(err.Error(), "nothing was added") {
		t.Fatalf("cancelled add: %v, want an undo that fetched back", err)
	}
	if after, _ := os.ReadFile(filepath.Join(repo, "sources.yml")); !bytes.Equal(before, after) {
		t.Errorf("sources.yml not restored:\n%s", after)
	}
	if _, err := os.Stat(filepath.Join(repo, "upstream", "acme", "skills", "b")); !errors.Is(err, os.ErrNotExist) {
		t.Error("upstream/acme/skills/b left behind")
	}
}

// Pause vendir after it has written the extension, then cancel while
// the fetch process is still running. Rollback must remove those files.
func TestAddUndoesWhenCancelledAfterFetchWrites(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("fetch pause uses a POSIX shell wrapper")
	}
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	if _, err := s.Add(context.Background(), browse(t, s, remote), "acme", []string{"skills/a"}); err != nil {
		t.Fatal(err)
	}
	b, err := s.BrowseSource(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	beforeSources := read(t, filepath.Join(repo, "sources.yml"))
	beforeLock := read(t, filepath.Join(repo, "dotcrate.lock"))
	beforeSkill := read(t, filepath.Join(repo, "upstream/acme/skills/a/SKILL.md"))
	realVendir, err := exec.LookPath("vendir")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	marker := filepath.Join(bin, "written")
	// The first invocation signals only after real vendir succeeds.
	// Later invocations run normally so rollback uses the real fetcher.
	wrapper := `#!/bin/sh
set -eu
"$RIG_TEST_VENDIR" "$@"
if [ ! -e "$RIG_TEST_WRITTEN" ]; then
    touch "$RIG_TEST_WRITTEN"
    exec sleep 30
fi
`
	if err := os.WriteFile(filepath.Join(bin, "vendir"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RIG_TEST_VENDIR", realVendir)
	t.Setenv("RIG_TEST_WRITTEN", marker)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		rep Report
		err error
	}
	done := make(chan result, 1)
	go func() {
		rep, err := s.Add(ctx, b, "", []string{"skills/b"})
		done <- result{rep, err}
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
waitForWrite:
	for {
		select {
		case r := <-done:
			t.Fatalf("add finished before cancellation: %v", r.err)
		case <-timer.C:
			t.Fatal("vendir did not signal a completed write")
		case <-ticker.C:
			if _, err := os.Stat(marker); err == nil {
				break waitForWrite
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "upstream/acme/skills/b/SKILL.md")); err != nil {
		t.Fatalf("fetch did not write the extension before cancellation: %v", err)
	}
	cancel()
	select {
	case r := <-done:
		if !errors.Is(r.err, context.Canceled) || !strings.Contains(r.err.Error(), "nothing was added") || !r.rep.Failed {
			t.Fatalf("cancelled add: %+v, %v", r.rep, r.err)
		}
		if len(r.rep.Changes) != 0 {
			t.Errorf("rolled-back add reports changes: %+v", r.rep.Changes)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled add did not finish rollback")
	}
	for path, want := range map[string]string{
		"sources.yml":                     beforeSources,
		"dotcrate.lock":                   beforeLock,
		"upstream/acme/skills/a/SKILL.md": beforeSkill,
	} {
		if got := read(t, filepath.Join(repo, path)); got != want {
			t.Errorf("%s changed after rollback", path)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "upstream/acme/skills/b")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("extension remains after rollback: %v", err)
	}
}

// An unreadable upstream/ fails the browse instead of trying names forever.
func TestUnusedNameReturnsFilesystemErrors(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Windows chmod does not remove directory search permission")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	repo, home, _ := addEnv(t, false)
	up := filepath.Join(repo, "upstream")
	if err := os.MkdirAll(up, 0o755); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	if err := os.Chmod(up, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(up, 0o755) })
	done := make(chan error, 1)
	go func() { _, err := s.unusedName("acme"); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("unusedName: %v, want a permission error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("unusedName still looping on an unreadable upstream/")
	}
}
