package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
)

// matrix: block
func TestVendirFailureFailsSync(t *testing.T) {
	repo := t.TempDir()
	sources := "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n" +
		"  - path: upstream\n    contents:\n      - path: src-a\n        git:\n          url: https://example.com/repo\n          ref: v1\n"
	if err := os.WriteFile(filepath.Join(repo, "sources.yml"), []byte(sources), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // no vendir: the delegated step fails
	for name, fn := range map[string]func(string, string) ([]Change, error){"fetch": Fetch, "update": Update} {
		_, err := fn(repo, "")
		if err == nil {
			t.Fatalf("%s: err = %v, want the vendir failure", name, err)
		}
	}
}

// fakeVendir puts a vendir on PATH that runs body (POSIX sh) in the repo.
func fakeVendir(t *testing.T, body string) {
	t.Helper()
	fetchtest.Script(t, body)
}

const noisyVendir = "echo ' * [new branch]      noise -> origin/noise'\necho 'git fetch detail' >&2\nexit %d"

func repoWithSource(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	sources := "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n" +
		"  - path: upstream\n    contents:\n      - path: src-a\n        git:\n          url: https://example.com/repo\n          ref: v1\n"
	if err := os.WriteFile(filepath.Join(repo, "sources.yml"), []byte(sources), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

// captureOutput returns everything fn writes to stdout and stderr.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	defer func() { os.Stdout, os.Stderr = origOut, origErr }()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSuccessfulSyncPrintsNothing(t *testing.T) {
	repo := repoWithSource(t)
	fakeVendir(t, fmt.Sprintf(noisyVendir, 0))
	out := captureOutput(t, func() {
		if _, err := Fetch(repo, ""); err != nil {
			t.Fatal(err)
		}
	})
	if out != "" {
		t.Fatalf("successful fetch printed %q, want nothing", out)
	}
}

func TestFailedSyncCarriesVendirOutput(t *testing.T) {
	repo := repoWithSource(t)
	fakeVendir(t, fmt.Sprintf(noisyVendir, 3))
	var err error
	out := captureOutput(t, func() { _, err = Fetch(repo, "") })
	if out != "" {
		t.Fatalf("failed fetch printed %q directly, want it in the error", out)
	}
	if err == nil || !strings.Contains(err.Error(), "noise -> origin/noise") || !strings.Contains(err.Error(), "git fetch detail") {
		t.Fatalf("err = %v, want vendir's stdout and stderr in it", err)
	}
}

func TestSyncAsksGitForATreelessPartialClone(t *testing.T) {
	repo := repoWithSource(t)
	envFile := filepath.Join(t.TempDir(), "env")
	fakeVendir(t, "env > '"+envFile+"'")
	// a GIT_CONFIG_* the user already set must survive, ours go after it
	t.Setenv("GIT_ASKPASS", "")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "someone")
	if _, err := Fetch(repo, ""); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"GIT_CONFIG_COUNT=6",
		"GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=someone",
		"GIT_CONFIG_KEY_1=core.askPass", "GIT_CONFIG_VALUE_1=", // go test gives no terminal
		"GIT_CONFIG_KEY_2=remote.origin.promisor", "GIT_CONFIG_VALUE_2=true",
		"GIT_CONFIG_KEY_3=remote.origin.partialclonefilter", "GIT_CONFIG_VALUE_3=tree:0",
		"GIT_CONFIG_KEY_4=core.autocrlf", "GIT_CONFIG_VALUE_4=false", "GIT_CONFIG_KEY_5=core.eol", "GIT_CONFIG_VALUE_5=lf",
	} {
		if !strings.Contains(string(env), want+"\n") {
			t.Errorf("vendir env lacks %s", want)
		}
	}
}

const lockWith = "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n" +
	"- contents:\n  - git:\n      sha: %s\n      tags:\n      - %s\n    path: src-a\n  path: upstream\n"

// rewriteLock is a fake vendir that rewrites dotcrate.lock with sha and
// a describe tag.
func rewriteLock(sha, tag string) string {
	return "printf '" + strings.ReplaceAll(fmt.Sprintf(lockWith, sha, tag), "\n", "\\n") + "' > dotcrate.lock"
}

func TestSyncKeepsLockBytesWhenNoPinChanged(t *testing.T) {
	repo := repoWithSource(t)
	orig := fmt.Sprintf(lockWith, "aaaa", "v1-2-gaaaa")
	if err := os.WriteFile(filepath.Join(repo, "dotcrate.lock"), []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	// same sha, longer abbreviation in the describe tag: no pin changed
	fakeVendir(t, rewriteLock("aaaa", "v1-2-gaaaa1"))
	for name, fn := range map[string]func(string, string) ([]Change, error){"fetch": Fetch, "update": Update} {
		if _, err := fn(repo, ""); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(repo, "dotcrate.lock")); string(got) != orig {
			t.Fatalf("%s rewrote dotcrate.lock although no sha changed:\n%s", name, got)
		}
	}
}

// What is no git repository has an entry without a commit. It is no pin, but
// install needs it, and an old one is in the way.
func TestSyncKeepsVendirLockWhenAnEntryComesOrGoes(t *testing.T) {
	repo, lock := repoWithSource(t), ""
	alone := fmt.Sprintf(lockWith, "aaaa", "v1")
	both := strings.Replace(alone, "  path: upstream\n", "  - inline: {}\n    path: kit\n  path: upstream\n", 1)
	lock = filepath.Join(repo, "dotcrate.lock")
	for _, c := range [][2]string{{alone, both}, {both, alone}} {
		if err := os.WriteFile(lock, []byte(c[0]), 0o644); err != nil {
			t.Fatal(err)
		}
		fakeVendir(t, "printf '"+strings.ReplaceAll(c[1], "\n", "\\n")+"' > dotcrate.lock")
		if _, err := Update(repo, ""); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(lock); string(got) != c[1] {
			t.Errorf("lock = %q, want vendir's %q", got, c[1])
		}
	}
}

func TestSyncKeepsVendirLockWhenAPinChanged(t *testing.T) {
	repo := repoWithSource(t)
	if err := os.WriteFile(filepath.Join(repo, "dotcrate.lock"), []byte(fmt.Sprintf(lockWith, "aaaa", "v1")), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeVendir(t, rewriteLock("bbbb", "v2"))
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(lockWith, "bbbb", "v2")
	if got, _ := os.ReadFile(filepath.Join(repo, "dotcrate.lock")); string(got) != want {
		t.Fatalf("lock = %q, want vendir's new pins %q", got, want)
	}
}

func TestSyncReportsMovedPinsAndChangedFiles(t *testing.T) {
	repo := repoWithSource(t)
	for path, content := range map[string]string{
		"dotcrate.lock":                    fmt.Sprintf(lockWith, "aaaa", "v1"),
		"upstream/src-a/kept.md":           "same\n",
		"upstream/src-a/edited.md":         "old\n",
		"upstream/src-a/gone/SKILL.md":     "bye\n",
		"upstream/src-a/skills/x/notes.md": "x\n",
	} {
		p := filepath.Join(repo, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fakeVendir(t, rewriteLock("bbbb", "v2")+"\n"+
		"printf 'new\\n' > upstream/src-a/edited.md\n"+
		"rm -r upstream/src-a/gone\n"+
		"printf 'hi\\n' > upstream/src-a/added.md")
	report, err := Update(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	got := lines(report)
	want := []string{
		"pin|upstream/src-a|aaaa|bbbb",
		"added|upstream/src-a/added.md",
		"changed|upstream/src-a/edited.md",
		"removed|upstream/src-a/gone/SKILL.md",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("report:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSyncWithNothingChangedReportsNothing(t *testing.T) {
	repo := repoWithSource(t)
	if err := os.WriteFile(filepath.Join(repo, "dotcrate.lock"), []byte(fmt.Sprintf(lockWith, "aaaa", "v1")), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeVendir(t, rewriteLock("aaaa", "v1"))
	got, err := Fetch(repo, "")
	if err != nil || len(got) != 0 {
		t.Fatalf("report %v, err %v; want nothing", got, err)
	}
}

// vendir leaves a source's .git/ in place when it has no includePaths;
// its churn is not upstream content and must not drown the report.
func TestReportSkipsGitDirsAndCoversSymlinks(t *testing.T) {
	if err := os.Symlink("x", filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skip("this account may not make symlinks:", err)
	}
	t.Setenv("MSYS", "winsymlinks:nativestrict") // or Git's ln copies on Windows
	repo := repoWithSource(t)
	if err := os.WriteFile(filepath.Join(repo, "dotcrate.lock"), []byte(fmt.Sprintf(lockWith, "aaaa", "v1")), 0o644); err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(repo, "upstream", "src-a", ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(git, "FETCH_HEAD"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeVendir(t, rewriteLock("aaaa", "v1")+"\n"+
		"printf 'new\\n' > upstream/src-a/.git/FETCH_HEAD\n"+
		"printf 'x\\n' > upstream/src-a/.git/index\n"+
		"ln -s ../../sources.yml upstream/src-a/link")
	report, err := Fetch(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	got := lines(report)
	if want := []string{"added|upstream/src-a/link"}; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("report %v, want %v", got, want)
	}
}

func lines(report []Change) []string {
	out := make([]string, len(report))
	for i, c := range report {
		out[i] = c.String()
	}
	return out
}

// putFiles writes repo-relative files.
func putFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, content := range files {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A sync that changes a source keeps that source's tree as it was
// before, so the change can be diffed without git (vendoring-and-checks.md, Summary).
func TestSyncSnapshotsTheSourceItChanged(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{
		"dotcrate.lock":            fmt.Sprintf(lockWith, "aaaa1111aaaa1111", "v1"),
		"upstream/src-a/edited.md": "old\n",
		"upstream/src-a/.git/HEAD": "ref\n",
	})
	fakeVendir(t, rewriteLock("bbbb", "v2")+"\nprintf 'new\\n' > upstream/src-a/edited.md")
	if _, err := Update(repo, snaps); err != nil {
		t.Fatal(err)
	}
	dir, ok, err := LatestSnapshot(snaps, "src-a")
	if err != nil || !ok {
		t.Fatalf("snapshot missing: ok %v, err %v", ok, err)
	}
	if !strings.HasSuffix(dir, "_aaaa1111aaaa") {
		t.Fatalf("snapshot %s should be named after the old pin", dir)
	}
	tree, err := ReadTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || string(tree["edited.md"]) != "old\n" {
		t.Fatalf("snapshot holds %v, want only edited.md before the change (no .git)", tree)
	}

	// a later sync that changes nothing keeps that snapshot as latest
	fakeVendir(t, rewriteLock("bbbb", "v2"))
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := LatestSnapshot(snaps, "src-a"); again != dir {
		t.Fatalf("no-op fetch replaced the snapshot: %s, want %s", again, dir)
	}
	entries, _ := os.ReadDir(filepath.Join(snaps, "src-a"))
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { return e.Name() == syncedFile })
	if len(entries) != 1 {
		t.Fatalf("no-op fetch left %d entries, want the one snapshot", len(entries))
	}
}

func TestSnapshotsKeepTheNewestFive(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	for i := 1; i <= 7; i++ {
		// each round pins a new commit, as a pulled lock would
		putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, fmt.Sprintf("sha%d", i), "v1")})
		fakeVendir(t, fmt.Sprintf("printf '%d\\n' > upstream/src-a/f.md", i))
		if _, err := Fetch(repo, snaps); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(snaps, "src-a"))
	if err != nil {
		t.Fatal(err)
	}
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { return e.Name() == syncedFile })
	if len(entries) != SnapshotsKept {
		t.Fatalf("%d snapshots kept, want %d", len(entries), SnapshotsKept)
	}
	dir, _, _ := LatestSnapshot(snaps, "src-a")
	if tree, _ := ReadTree(dir); string(tree["f.md"]) != "6\n" {
		t.Fatalf("latest snapshot holds %q, want the tree before the last sync", tree["f.md"])
	}
}

// matrix: block
func TestSnapshotFailureBlocksBeforeVendir(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	snaps := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(snaps, nil, 0o644); err != nil { // a file where the dir must go
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	fakeVendir(t, "touch '"+ran+"'")
	if _, err := Update(repo, snaps); err == nil {
		t.Fatal("update succeeded without a snapshot")
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("vendir ran although the snapshot failed")
	}
}

// A failed sync that left a source untouched (vendir offline, say) keeps
// no snapshot of it, so repeated failures never evict the snapshot of
// the last real change; one that rewrote the source keeps the tree.
func TestFailedSyncKeepsOnlyTouchedSnapshots(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	for range SnapshotsKept + 1 {
		fakeVendir(t, "exit 1")
		if _, err := Fetch(repo, snaps); err == nil {
			t.Fatal("fetch succeeded although vendir failed")
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(snaps, "src-a")); len(entries) != 0 {
		t.Fatalf("untouched failed fetches left %d entries, want none", len(entries))
	}
	fakeVendir(t, "printf '1\\n' > upstream/src-a/f.md\nexit 1")
	if _, err := Fetch(repo, snaps); err == nil {
		t.Fatal("fetch succeeded although vendir failed")
	}
	dir, ok, _ := LatestSnapshot(snaps, "src-a")
	if tree, _ := ReadTree(dir); !ok || string(tree["f.md"]) != "0\n" {
		t.Fatalf("failed fetch that rewrote the source kept %q, want the tree before it", tree["f.md"])
	}
}

// A fetch whose source is unchanged since the last sync (same pin, same
// sources.yml entry, same files) writes no snapshot at all: vendir
// --locked reproduces the tree, so the copy would only be dropped.
func TestNoOpFetchWritesNoSnapshot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, "true")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(snaps, "src-a")
	if err := os.Chmod(dir, 0o555); err != nil { // any write there now fails
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatalf("no-op fetch tried to write a snapshot: %v", err)
	}
}

// The skip holds only while everything matches the last sync: files
// changed by hand, a moved pin, or lock (which may move a ref) copy.
func TestFetchSnapshotsWhenSourceDiffersFromLastSync(t *testing.T) {
	repo := repoWithSource(t)
	snaps := t.TempDir()
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
	fakeVendir(t, "true")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	latest := func() string {
		t.Helper()
		dir, ok, err := LatestSnapshot(snaps, "src-a")
		if err != nil || !ok {
			t.Fatalf("no snapshot: %v", err)
		}
		tree, err := ReadTree(dir)
		if err != nil {
			t.Fatal(err)
		}
		return string(tree["f.md"])
	}
	// edited by hand since the last sync; fetch restores the pinned tree
	putFiles(t, repo, map[string]string{"upstream/src-a/f.md": "hand\n"})
	fakeVendir(t, "printf '0\\n' > upstream/src-a/f.md")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	if got := latest(); got != "hand\n" {
		t.Fatalf("snapshot holds %q, want the hand-edited tree", got)
	}
	// the lock moved (a git pull, say); fetch then rewrites the source
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "bbbb", "v2")})
	fakeVendir(t, "printf '2\\n' > upstream/src-a/f.md")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	if got := latest(); got != "0\n" {
		t.Fatalf("snapshot holds %q, want the tree before the moved pin", got)
	}
	// lock may move a ref, so it always copies
	fakeVendir(t, "printf '3\\n' > upstream/src-a/f.md")
	if _, err := Update(repo, snaps); err != nil {
		t.Fatal(err)
	}
	if got := latest(); got != "2\n" {
		t.Fatalf("snapshot holds %q, want the tree before lock", got)
	}
	// a changed sources.yml entry breaks the match too
	data, err := os.ReadFile(filepath.Join(repo, "sources.yml"))
	if err != nil {
		t.Fatal(err)
	}
	putFiles(t, repo, map[string]string{"sources.yml": strings.Replace(string(data), "ref: v1", "ref: v2", 1)})
	fakeVendir(t, "printf '4\\n' > upstream/src-a/f.md")
	if _, err := Fetch(repo, snaps); err != nil {
		t.Fatal(err)
	}
	if got := latest(); got != "3\n" {
		t.Fatalf("snapshot holds %q, want the tree before the entry changed", got)
	}
}

// If a source the no-op check skipped changes anyway (vendir not
// reproducing it, or a failed sync half-rewriting it), the report says
// that change has no snapshot rather than leaving it silent.
func TestSkippedSourceThatChangesIsReported(t *testing.T) {
	for _, tc := range []struct {
		name, vendir string
		fails        bool
	}{
		{"rewritten", "printf 'x\\n' > upstream/src-a/f.md", false},
		{"half-written by a failed sync", "printf 'x\\n' > upstream/src-a/f.md\nexit 1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := repoWithSource(t)
			snaps := t.TempDir()
			putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1"), "upstream/src-a/f.md": "0\n"})
			fakeVendir(t, "true")
			if _, err := Fetch(repo, snaps); err != nil {
				t.Fatal(err)
			}
			fakeVendir(t, tc.vendir)
			report, err := Fetch(repo, snaps)
			if (err != nil) != tc.fails {
				t.Fatalf("err = %v, want failure %v", err, tc.fails)
			}
			want := Change{Kind: ChangeNoSnapshot, Path: "upstream/src-a"}
			if !slices.Contains(report, want) {
				t.Fatalf("report %v lacks %v", report, want)
			}
			if want.String() != "no-snapshot|upstream/src-a" {
				t.Fatalf("line %q", want.String())
			}
		})
	}
}

// A git child of vendir holds vendir's output pipes after vendir is
// killed; cancelling must not wait for it.
func TestCancelDoesNotWaitForVendirChildren(t *testing.T) {
	fakeVendir(t, "sleep 30 &\nsleep 30")
	repo := repoWithSource(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := FetchContext(ctx, repo, "")
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled fetch still waiting on vendir's children")
	}
}

// vendir runs git in its own temp dirs. A repository inherited from a
// git hook must not reach it, while the user's GIT_CONFIG_* still does.
func TestSyncDropsAnInheritedRepository(t *testing.T) {
	repo := repoWithSource(t)
	envFile := filepath.Join(t.TempDir(), "env")
	fakeVendir(t, "env > '"+envFile+"'")
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX"} {
		t.Setenv(k, "/elsewhere")
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "someone")
	if _, err := Fetch(repo, ""); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(env), "\n") {
		if strings.HasSuffix(line, "=/elsewhere") {
			t.Errorf("vendir inherited %s", line)
		}
	}
	if !strings.Contains(string(env), "GIT_CONFIG_KEY_0=user.name\n") {
		t.Error("vendir env lost the user's GIT_CONFIG_*")
	}
}

// What vendir and git print can name a borrowed file. Each line of it is
// marked, so a line break in that name starts no line of dotcrate.
func TestAnErrorMarksTheOutputOfATool(t *testing.T) {
	fakeVendir(t, "printf 'vendir: Error: lstat a\\nremoved 3 files: too long\\n'\nexit 1\n")
	if _, err := Fetch(repoWithSource(t), ""); err == nil || err.Error() != "vendir sync: exit status 1\n  | vendir: Error: lstat a\n  | removed 3 files: too long" {
		t.Errorf("vendir: %q", err)
	}
	if _, err := git(context.Background(), "", "ls-remote", "--", "a\nremoved 3 files"); err == nil || !strings.Contains(err.Error(), "a\n  | removed 3 files") {
		t.Errorf("git: %q", err)
	}
}

// A clone holds borrowed files. A line break in the name of one does not start
// a line in the error that the clone cannot be removed.
func TestAnErrorNamesAFileOfACloneOnOneLine(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a line break in a file name and a directory that cannot be written")
	}
	repo := t.TempDir()
	putFiles(t, repo, map[string]string{".vendir-tmp-1/a\nb/x": ""})
	dir := filepath.Join(repo, ".vendir-tmp-1", "a\nb")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := removeVendirTemps(repo, nil); err == nil || !strings.Contains(err.Error(), `a\nb/x: permission denied`) {
		t.Errorf("got %v", err)
	}
}

// A clone's .git/config holds the source's URL with its password, so a
// cancelled or failed fetch leaves none in the config directory. What was
// there before stays.
// matrix: block
func TestFailedSyncLeavesNoVendirClone(t *testing.T) {
	const clone = "mkdir -p .vendir-tmp-2/incoming/git/.git\necho 'url = http://bob:S3CRET@example.com/x' >.vendir-tmp-2/incoming/git/.git/config\n"
	for name, end := range map[string]string{"cancelled": "sleep 30", "failed": "exit 1"} {
		t.Run(name, func(t *testing.T) {
			fakeVendir(t, clone+end)
			repo := repoWithSource(t)
			mine := filepath.Join(repo, ".vendir-tmp-1", "keep")
			putFiles(t, repo, map[string]string{".vendir-tmp-1/keep": "x"})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := FetchContext(ctx, repo, "")
				done <- err
			}()
			if name == "cancelled" {
				for range 100 {
					if _, err := os.Stat(filepath.Join(repo, ".vendir-tmp-2/incoming/git/.git/config")); err == nil {
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				cancel()
			}
			if err := <-done; err == nil || errors.Is(err, context.Canceled) != (name == "cancelled") {
				t.Fatalf("fetch = %v", err)
			}
			if _, err := os.Stat(filepath.Join(repo, ".vendir-tmp-2")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the clone stays: %v", err)
			}
			if _, err := os.Stat(mine); err != nil {
				t.Errorf("removed a directory it did not make: %v", err)
			}
		})
	}
}
