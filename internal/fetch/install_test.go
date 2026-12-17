package fetch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// failVendir makes any vendir call fail, so a test proves none ran.
const failVendir = "echo vendir ran >&2\nexit 1"

func TestForInstallWithoutSourcesRunsNothing(t *testing.T) {
	repo := t.TempDir()
	fakeVendir(t, failVendir)
	if _, fetched, err := ForInstall(context.Background(), repo, t.TempDir(), nil); err != nil || fetched {
		t.Fatalf("fetched %v, err %v", fetched, err)
	}
}

// matrix: block
func TestForInstallRefusesWithoutLock(t *testing.T) {
	repo := repoWithSource(t)
	fakeVendir(t, failVendir)
	if _, _, err := ForInstall(context.Background(), repo, t.TempDir(), nil); !errors.Is(err, ErrNoLock) {
		t.Fatalf("err = %v, want ErrNoLock", err)
	}
}

// A fresh clone carries upstream/ and the lock but no fingerprint from
// an earlier sync on this machine: install trusts the committed tree
// (the approval gate hashes it) and needs no network.
func TestForInstallSkipsVendirForACommittedTree(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, failVendir)
	if _, fetched, err := ForInstall(context.Background(), repo, t.TempDir(), nil); err != nil || fetched {
		t.Fatalf("fetched %v, err %v", fetched, err)
	}
}

func TestForInstallFetchesAMissingSource(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1")})
	fakeVendir(t, "mkdir -p upstream/src-a && printf '0\\n' > upstream/src-a/f.md")
	changes, fetched, err := ForInstall(context.Background(), repo, t.TempDir(), nil)
	if err != nil || !fetched {
		t.Fatalf("fetched %v, err %v", fetched, err)
	}
	if got := lines(changes); len(got) != 1 || got[0] != "added|upstream/src-a/f.md" {
		t.Fatalf("changes = %v", got)
	}
}

// After a sync on this machine, a tree that no longer matches its
// fingerprint (a hand edit, a moved pin) is fetched again.
func TestForInstallFetchesAfterTheTreeChanged(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, "true")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	fakeVendir(t, failVendir)
	if _, fetched, err := ForInstall(context.Background(), repo, snaps, nil); err != nil || fetched {
		t.Fatalf("in sync: fetched %v, err %v", fetched, err)
	}
	if err := os.WriteFile(filepath.Join(repo, "upstream", "src-a", "f.md"), []byte("hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeVendir(t, "printf '0\\n' > upstream/src-a/f.md")
	if _, fetched, err := ForInstall(context.Background(), repo, snaps, nil); err != nil || !fetched {
		t.Fatalf("hand edit: fetched %v, err %v", fetched, err)
	}
}

// A git pull that brings a bump moves the pin and its committed tree
// together. That is not this machine's sync going stale: install trusts
// the tree, as on a fresh clone, and needs no network.
func TestForInstallTrustsAPulledBump(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, "true")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "bbbb", "v2"), "upstream/src-a/f.md": "2\n"})
	fakeVendir(t, failVendir)
	if _, fetched, err := ForInstall(context.Background(), repo, snaps, nil); err != nil || fetched {
		t.Fatalf("pulled bump: fetched %v, err %v", fetched, err)
	}
}

// An edited sources.yml entry (includePaths, say) at the same pin needs
// the sync that applies it.
func TestForInstallFetchesAnEditedEntry(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, "true")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, "sources.yml"))
	if err != nil {
		t.Fatal(err)
	}
	putFiles(t, repo, map[string]string{"sources.yml": strings.Replace(string(data), "ref: v1", "ref: v1.0", 1)})
	if _, fetched, err := ForInstall(context.Background(), repo, snaps, nil); err != nil || !fetched {
		t.Fatalf("edited entry: fetched %v, err %v", fetched, err)
	}
}

// An edited excludePaths at the same pin needs the sync that applies it,
// as an edited includePaths does.
func TestForInstallFetchesAnEditedExcludePaths(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, "true")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, "sources.yml"))
	if err != nil {
		t.Fatal(err)
	}
	putFiles(t, repo, map[string]string{"sources.yml": string(data) + "        excludePaths: [f.md]\n"})
	if _, fetched, err := ForInstall(context.Background(), repo, snaps, nil); err != nil || !fetched {
		t.Fatalf("edited excludePaths: fetched %v, err %v", fetched, err)
	}
}

// Install fetches only the stale sources: restoring a missing src-a must
// not touch src-b, whose committed tree is trusted, even when src-b's
// remote is gone.
func TestForInstallFetchesOnlyTheStaleSources(t *testing.T) {
	needVendir(t)
	urlA, _ := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, _ := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, urlA, urlB)
	snaps := t.TempDir()
	if _, err := Update(repo, snaps); err != nil {
		t.Fatal(err)
	}
	lockBefore := readFile(t, filepath.Join(repo, "dotcrate.lock"))
	if err := os.RemoveAll(filepath.Join(repo, "upstream", "src-a")); err != nil {
		t.Fatal(err)
	}
	dirB := strings.TrimPrefix(urlB, "file://")
	if err := os.Rename(dirB, dirB+".gone"); err != nil {
		t.Fatal(err)
	}
	if _, fetched, err := ForInstall(context.Background(), repo, snaps, nil); err != nil || !fetched {
		t.Fatalf("fetched %v, err %v", fetched, err)
	}
	if a, b := readFile(t, filepath.Join(repo, "upstream/src-a/f.md")), readFile(t, filepath.Join(repo, "upstream/src-b/f.md")); a != "a1\n" || b != "b1\n" {
		t.Fatalf("trees: src-a %q, src-b %q", a, b)
	}
	if got := readFile(t, filepath.Join(repo, "dotcrate.lock")); got != lockBefore {
		t.Fatalf("lock changed:\n%s\nwas\n%s", got, lockBefore)
	}
}
