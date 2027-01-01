package fetch

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Staging fetches the proposed revision of one source into a directory
// of its own and changes nothing in the config: not the lock, not
// upstream/, not the other source.
func TestStageLeavesTheConfigAlone(t *testing.T) {
	needVendir(t)
	urlA, headA := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, _ := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, urlA, urlB)
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	newA := commit(t, urlA, map[string]string{"f.md": "a2\n"}, "")
	lockBefore := readFile(t, filepath.Join(repo, "dotcrate.lock"))
	fpBefore, err := SourceFingerprint(repo, "src-a")
	if err != nil {
		t.Fatal(err)
	}

	st, err := Stage(context.Background(), repo, []byte(readFile(t, filepath.Join(repo, "sources.yml"))), []byte(lockBefore), "src-a")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.Pins["src-a"] != newA || st.Current["src-a"] != headA {
		t.Fatalf("staged pins %v current %v, want %s from %s", st.Pins, st.Current, newA, headA)
	}
	if got := readFile(t, filepath.Join(st.Dir, "upstream/src-a/f.md")); got != "a2\n" {
		t.Fatalf("staged f.md = %q", got)
	}
	if _, err := os.Stat(filepath.Join(st.Dir, "upstream/src-b")); !os.IsNotExist(err) {
		t.Fatalf("staging fetched src-b too: %v", err)
	}
	if got := readFile(t, filepath.Join(repo, "dotcrate.lock")); got != lockBefore {
		t.Fatal("staging rewrote the config's dotcrate.lock")
	}
	if got := readFile(t, filepath.Join(repo, "upstream/src-a/f.md")); got != "a1\n" {
		t.Fatalf("staging rewrote upstream/: %q", got)
	}
	if fp, _ := SourceFingerprint(repo, "src-a"); fp != fpBefore {
		t.Fatal("staging changed the source's fingerprint")
	}
	cur, _ := TreeHashes(repo, "src-a")
	next, _ := TreeHashes(st.Dir, "src-a")
	if cur["f.md"] == "" || cur["f.md"] == next["f.md"] {
		t.Fatalf("tree hashes %v vs %v", cur, next)
	}
	dir := st.Dir
	st.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("Close left the staging directory")
	}
}

// sources.yml can have "src-a/" for what the lock has as src-a, and "upstream/"
// for upstream. An update of it is staged and applied as any other.
func TestStageFindsAPathWithASlash(t *testing.T) {
	needVendir(t)
	urlA, headA := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, _ := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, urlA, urlB)
	sources := strings.NewReplacer("path: src-a\n", "path: src-a/\n", "path: upstream\n", "path: upstream/\n").Replace(readFile(t, filepath.Join(repo, "sources.yml")))
	if strings.Count(sources, "/\n") != 2 {
		t.Fatalf("no slash in\n%s", sources)
	}
	if err := os.WriteFile(filepath.Join(repo, "sources.yml"), []byte(sources), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	newA := commit(t, urlA, map[string]string{"f.md": "a2\n"}, "")
	st, err := Stage(context.Background(), repo, []byte(sources), []byte(readFile(t, filepath.Join(repo, "dotcrate.lock"))), "src-a")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.Pins["src-a"] != newA || st.Current["src-a"] != headA {
		t.Errorf("staged pins %v current %v, want %s from %s", st.Pins, st.Current, newA, headA)
	}
	if _, err := ApplyPins(context.Background(), repo, "", "src-a", st.Pins); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(repo, "upstream/src-a/f.md")); got != "a2\n" {
		t.Errorf("applied f.md = %q", got)
	}
}

// Applying a staged pin fetches exactly that commit, even when the ref
// moved on since, moves only that source's pin, snapshots the old tree
// under the old pin and reports the moved pin.
func TestApplyPinsFetchesTheStagedCommitNotTheRef(t *testing.T) {
	needVendir(t)
	urlA, headA := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, headB := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, urlA, urlB)
	snaps := t.TempDir()
	// a sync on this machine records the source, as in real use
	if _, err := Update(repo, snaps); err != nil {
		t.Fatal(err)
	}
	reviewed := commit(t, urlA, map[string]string{"f.md": "a2\n"}, "")
	st, err := Stage(context.Background(), repo, []byte(readFile(t, filepath.Join(repo, "sources.yml"))),
		[]byte(readFile(t, filepath.Join(repo, "dotcrate.lock"))), "src-a")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// the remote moves on after the check: apply must not pick this up
	commit(t, urlA, map[string]string{"f.md": "unseen\n"}, "")
	commit(t, urlB, map[string]string{"f.md": "b2\n"}, "")

	report, err := ApplyPins(context.Background(), repo, snaps, "src-a", st.Pins)
	if err != nil {
		t.Fatal(err)
	}
	if p := pins(t, repo); p["upstream/src-a"] != reviewed || p["upstream/src-b"] != headB {
		t.Fatalf("pins = %v, want src-a at %s, src-b at %s", p, reviewed, headB)
	}
	if got := readFile(t, filepath.Join(repo, "upstream/src-a/f.md")); got != "a2\n" {
		t.Fatalf("applied f.md = %q, want the reviewed a2", got)
	}
	if got := readFile(t, filepath.Join(repo, "upstream/src-b/f.md")); got != "b1\n" {
		t.Fatalf("src-b f.md = %q", got)
	}
	want := "pin|upstream/src-a|" + headA + "|" + reviewed
	if got := lines(report); !slices.Contains(got, want) || !slices.Contains(got, "changed|upstream/src-a/f.md") ||
		slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, "no-snapshot") }) {
		t.Fatalf("report = %v, want %s", got, want)
	}
	snap, ok, err := LatestSnapshot(snaps, "src-a")
	if err != nil || !ok || !strings.HasSuffix(snap, "_"+headA[:12]) {
		t.Fatalf("snapshot %q %v %v, want one named after the old pin", snap, ok, err)
	}
	if got := readFile(t, filepath.Join(snap, "f.md")); got != "a1\n" {
		t.Fatalf("snapshot f.md = %q", got)
	}
}

// A failed apply puts the old lock bytes back.
func TestApplyPinsFailurePutsTheLockBack(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, strings.Repeat("1", 40), "v1")})
	before := readFile(t, filepath.Join(repo, "dotcrate.lock"))
	// vendir sees the new pin, then fails
	fakeVendir(t, "grep -q "+strings.Repeat("2", 40)+" dotcrate.lock && echo saw-new-pin > saw; echo boom >&2; exit 1")
	_, err := ApplyPins(context.Background(), repo, "", "src-a", map[string]string{"src-a": strings.Repeat("2", 40)})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("apply with a failing vendir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "saw")); err != nil {
		t.Fatal("vendir did not run with the new pin in dotcrate.lock")
	}
	if got := readFile(t, filepath.Join(repo, "dotcrate.lock")); got != before {
		t.Fatalf("lock after a failed apply:\n%s\nwant\n%s", got, before)
	}
}

// ApplyPins refuses pins that are not the source's content paths or not
// full commits, before vendir runs.
func TestApplyPinsRefusesBadPins(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, strings.Repeat("1", 40), "v1")})
	fakeVendir(t, "echo ran > "+filepath.Join(repo, "ran"))
	for _, pins := range []map[string]string{
		{"other": strings.Repeat("2", 40)},
		{"src-a": "main"},
		{"src-a": "-" + strings.Repeat("2", 39)},
		{},
	} {
		if _, err := ApplyPins(context.Background(), repo, "", "src-a", pins); err == nil {
			t.Fatalf("ApplyPins(%v) succeeded", pins)
		}
	}
	if _, err := ApplyPins(context.Background(), repo, "", "nope", map[string]string{"src-a": strings.Repeat("2", 40)}); err == nil {
		t.Fatal("ApplyPins of an undeclared source succeeded")
	}
	if _, err := os.Stat(filepath.Join(repo, "ran")); !os.IsNotExist(err) {
		t.Fatal("vendir ran for a refused apply")
	}
}

// A git URL that is a relative local path names, in a staged check, the
// repository a sync of the config reaches with it: git resolves it from
// vendir's clone directory under the config, not from the staging root.
func TestStageResolvesARelativeURLAsASyncOfTheConfig(t *testing.T) {
	needVendir(t)
	url, head := gitRepo(t, map[string]string{"f.md": "a1\n"})
	remote, err := filepath.EvalSymlinks(repoDir(url))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Join(append([]string{repo}, gitBase...)...), remote)
	if err != nil {
		t.Fatal(err)
	}
	rel = filepath.ToSlash(rel)
	sources := "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n" +
		"  - path: upstream\n    contents:\n      - path: src-a\n        git:\n          url: " + rel + "\n          ref: trunk\n"
	putFiles(t, repo, map[string]string{"sources.yml": sources})
	// the relative URL works for a sync of the config itself
	if _, err := Update(repo, ""); err != nil {
		t.Fatalf("update with url %s: %v", rel, err)
	}
	if pins(t, repo)["upstream/src-a"] != head {
		t.Fatalf("pins %v, want %s", pins(t, repo), head)
	}
	next := commit(t, url, map[string]string{"f.md": "a2\n"}, "")
	lockBefore := readFile(t, filepath.Join(repo, "dotcrate.lock"))
	before := snapshotTree(t, repo)

	st, err := Stage(context.Background(), repo, []byte(sources), []byte(lockBefore), "src-a")
	if err != nil {
		t.Fatalf("stage with url %s: %v", rel, err)
	}
	defer st.Close()
	if st.Pins["src-a"] != next || st.Current["src-a"] != head {
		t.Fatalf("staged pins %v current %v, want %s from %s", st.Pins, st.Current, next, head)
	}
	if got := readFile(t, filepath.Join(st.Dir, "upstream/src-a/f.md")); got != "a2\n" {
		t.Fatalf("staged f.md = %q", got)
	}
	if after := snapshotTree(t, repo); !maps.Equal(before, after) {
		t.Fatal("staging wrote to the config directory")
	}
}

// Only a relative local path is rewritten; every other URL form stays
// byte for byte.
func TestAbsoluteGitURLsRewritesOnlyRelativeLocalPaths(t *testing.T) {
	repo := t.TempDir()
	root, _ := filepath.EvalSymlinks(repo)
	keep := []string{"https://example.com/r.git", "githost:o/r.git", "example.com:r", "file:///srv/r", "/srv/r", "ssh://h/r"}
	var b strings.Builder
	b.WriteString("apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n")
	for i, u := range append(slices.Clone(keep), "../../../../r", "./x:y/r") {
		fmt.Fprintf(&b, "      - path: s%d\n        git:\n          url: %q\n          ref: main\n", i, u)
	}
	out, err := absoluteGitURLs(repo, []byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, u := range keep {
		if !strings.Contains(got, u) {
			t.Errorf("url %s was rewritten:\n%s", u, got)
		}
	}
	for _, want := range []string{filepath.Join(filepath.Dir(root), "r"), filepath.Join(root, ".vendir-tmp", "incoming", "git", "x:y", "r")} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in:\n%s", want, got)
		}
	}
}

// snapshotTree reads every file under root by path.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// StageAt stages the commit it is given, not the one the ref names, and
// fails for a commit the remote does not have; the config stays as it is.
func TestStageAtFetchesExactlyTheGivenCommit(t *testing.T) {
	needVendir(t)
	url, first := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, _ := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, url, urlB)
	commit(t, url, map[string]string{"f.md": "a2\n"}, "")
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	sources, lock := []byte(readFile(t, filepath.Join(repo, "sources.yml"))), []byte(readFile(t, filepath.Join(repo, "dotcrate.lock")))
	before := snapshotTree(t, repo)
	st, err := StageAt(context.Background(), repo, sources, lock, "src-a", map[string]string{"src-a": first})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := readFile(t, filepath.Join(st.Dir, "upstream/src-a/f.md")); got != "a1\n" || st.Pins["src-a"] != first {
		t.Errorf("staged %q at %v", got, st.Pins)
	}
	for _, sha := range []string{strings.Repeat("d", 40), "main", "--upload-pack=x"} {
		if st, err := StageAt(context.Background(), repo, sources, lock, "src-a", map[string]string{"src-a": sha}); err == nil {
			st.Close()
			t.Errorf("staged %q", sha)
		}
	}
	if !maps.Equal(before, snapshotTree(t, repo)) {
		t.Error("staging changed the config")
	}
	// the route the guide names for a terminal: the commit as the ref
	if _, err := UpdateSource(context.Background(), repo, "", "src-a", first); err != nil || pins(t, repo)["upstream/src-a"] != first {
		t.Errorf("update --ref <commit> = %v at %v", err, pins(t, repo))
	}
}
