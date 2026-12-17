package fetch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// twoSources is a config whose sources src-a and src-b follow trunk of
// the repositories at urlA and urlB.
func twoSources(t *testing.T, urlA, urlB string) string {
	t.Helper()
	repo := t.TempDir()
	putFiles(t, repo, map[string]string{"sources.yml": "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n" +
		"  - path: upstream\n    contents:\n" +
		"      - path: src-a\n        git:\n          url: " + urlA + "\n          ref: trunk\n" +
		"      - path: src-b\n        git:\n          url: " + urlB + "\n          ref: trunk\n"})
	return repo
}

// commit adds a commit that writes files to the repository at url.
func commit(t *testing.T, url string, files map[string]string, tag string) string {
	t.Helper()
	dir := strings.TrimPrefix(url, "file://")
	putFiles(t, dir, files)
	steps := [][]string{{"add", "-A"}, {"-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "next"}}
	if tag != "" {
		steps = append(steps, []string{"tag", tag})
	}
	for _, args := range steps {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func needVendir(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("vendir"); err != nil {
		t.Skip("vendir not on PATH")
	}
}

func pins(t *testing.T, repo string) map[string]string {
	t.Helper()
	p, err := manifest.LoadLockPins(repo)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// dotcrate update <source> moves that source's pin and leaves every other
// pin, and its tree, where it was, although its ref moved too.
func TestUpdateSourceMovesOnlyThatPin(t *testing.T) {
	needVendir(t)
	urlA, _ := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, headB := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, urlA, urlB)
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	newA := commit(t, urlA, map[string]string{"f.md": "a2\n"}, "")
	commit(t, urlB, map[string]string{"f.md": "b2\n"}, "")
	report, err := UpdateSource(context.Background(), repo, t.TempDir(), "src-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if p := pins(t, repo); p["upstream/src-a"] != newA || p["upstream/src-b"] != headB {
		t.Fatalf("pins = %v, want src-a at %s and src-b still at %s", p, newA, headB)
	}
	if a, b := readFile(t, filepath.Join(repo, "upstream/src-a/f.md")), readFile(t, filepath.Join(repo, "upstream/src-b/f.md")); a != "a2\n" || b != "b1\n" {
		t.Fatalf("trees: src-a %q, src-b %q", a, b)
	}
	if got := lines(report); !slices.Contains(got, "changed|upstream/src-a/f.md") || slices.ContainsFunc(got, func(l string) bool { return strings.Contains(l, "src-b") }) {
		t.Fatalf("report = %v", got)
	}
}

// --ref writes the new ref into the source's sources.yml entry, then
// moves its pin to it.
func TestUpdateSourceWithRefWritesTheRef(t *testing.T) {
	needVendir(t)
	urlA, _ := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, _ := gitRepo(t, map[string]string{"f.md": "b1\n"})
	repo := twoSources(t, urlA, urlB)
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	v2 := commit(t, urlA, map[string]string{"f.md": "a2\n"}, "v2")
	commit(t, urlA, map[string]string{"f.md": "a3\n"}, "")
	if _, err := UpdateSource(context.Background(), repo, t.TempDir(), "src-a", "v2"); err != nil {
		t.Fatal(err)
	}
	srcs, err := manifest.LoadSources(repo)
	if err != nil {
		t.Fatal(err)
	}
	if srcs[0].Ref != "v2" || srcs[1].Ref != "trunk" {
		t.Fatalf("refs = %q %q, want v2 trunk", srcs[0].Ref, srcs[1].Ref)
	}
	if p := pins(t, repo); p["upstream/src-a"] != v2 {
		t.Fatalf("src-a pin = %s, want v2's %s", p["upstream/src-a"], v2)
	}
}

// A partial update records only the source it synced: a source that went
// stale here (an edited entry) stays stale, so install still fetches it.
func TestUpdateSourceLeavesAnotherStaleSourceStale(t *testing.T) {
	needVendir(t)
	urlA, _ := gitRepo(t, map[string]string{"f.md": "a1\n"})
	urlB, _ := gitRepo(t, map[string]string{"f.md": "b1\n", "g.md": "g\n"})
	repo := twoSources(t, urlA, urlB)
	snaps := t.TempDir()
	if _, err := Update(repo, snaps); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, filepath.Join(repo, "sources.yml"))
	putFiles(t, repo, map[string]string{"sources.yml": src + "        includePaths: [f.md]\n"}) // src-b is last
	if _, err := UpdateSource(context.Background(), repo, snaps, "src-a", ""); err != nil {
		t.Fatal(err)
	}
	stale, err := Stale(repo, snaps)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stale, []string{"src-b"}) {
		t.Fatalf("stale = %v, want [src-b]", stale)
	}
}

// matrix: block
func TestUpdateSourceRestoresTheRefWhenVendirFails(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1")})
	before := readFile(t, filepath.Join(repo, "sources.yml"))
	fakeVendir(t, "grep -q 'ref: v2' sources.yml || exit 7\nexit 1") // fails after the ref was written
	if _, err := UpdateSource(context.Background(), repo, t.TempDir(), "src-a", "v2"); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("err = %v, want vendir's failure with the new ref written", err)
	}
	if got := readFile(t, filepath.Join(repo, "sources.yml")); got != before {
		t.Fatalf("sources.yml = %q, want its old bytes", got)
	}
}

// A cancel stops vendir; the ref it did not apply goes back too.
func TestUpdateSourceRestoresTheRefWhenCancelled(t *testing.T) {
	repo := repoWithSource(t)
	putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1")})
	before := readFile(t, filepath.Join(repo, "sources.yml"))
	started := filepath.Join(t.TempDir(), "started")
	fakeVendir(t, "touch '"+started+"'\nexec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			if _, err := os.Stat(started); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if _, err := UpdateSource(ctx, repo, t.TempDir(), "src-a", "v2"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := readFile(t, filepath.Join(repo, "sources.yml")); got != before {
		t.Fatalf("sources.yml = %q, want its old bytes", got)
	}
}

// matrix: block
func TestUpdateSourceRefusesBeforeVendir(t *testing.T) {
	locked := func(t *testing.T) string {
		repo := repoWithSource(t)
		putFiles(t, repo, map[string]string{"dotcrate.lock": fmt.Sprintf(lockWith, "aaaa", "v1")})
		return repo
	}
	for _, tc := range []struct {
		name, source, ref string
		repo              func(*testing.T) string
		want              string
	}{
		{"unknown source", "nope", "", locked, `sources.yml declares no source "nope"`},
		// without a lock vendir would write one that pins this source only
		{"no lock", "src-a", "", repoWithSource, ErrNoLock.Error()},
		{"option as ref", "src-a", "--upload-pack=x", locked, "refusing a ref"},
		{"newline in ref", "src-a", "v2\nx", locked, "refusing a ref"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := tc.repo(t)
			before := readFile(t, filepath.Join(repo, "sources.yml"))
			fakeVendir(t, failVendir)
			_, err := UpdateSource(context.Background(), repo, t.TempDir(), tc.source, tc.ref)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "vendir ran") {
				t.Fatalf("err = %v, want %q before vendir", err, tc.want)
			}
			if tc.name == "no lock" && !errors.Is(err, ErrNoLock) {
				t.Fatalf("err = %v, want ErrNoLock", err)
			}
			if got := readFile(t, filepath.Join(repo, "sources.yml")); got != before {
				t.Fatalf("sources.yml changed: %q", got)
			}
		})
	}
}

// A source can have several entries (one per includePaths set); update
// moves the pin of each.
func TestUpdateSourceMovesEveryEntryOfTheSource(t *testing.T) {
	needVendir(t)
	urlA, _ := gitRepo(t, map[string]string{"skills/s.md": "s1\n", "agents/a.md": "a1\n"})
	repo := t.TempDir()
	entry := func(path, glob string) string {
		return "      - path: " + path + "\n        git:\n          url: " + urlA + "\n          ref: trunk\n        includePaths: [" + glob + "]\n"
	}
	putFiles(t, repo, map[string]string{"sources.yml": "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n" +
		"  - path: upstream\n    contents:\n" + entry("src-a/skills", "skills/**") + entry("src-a/agents", "agents/**")})
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	head := commit(t, urlA, map[string]string{"skills/s.md": "s2\n", "agents/a.md": "a2\n"}, "")
	if _, err := UpdateSource(context.Background(), repo, t.TempDir(), "src-a", ""); err != nil {
		t.Fatal(err)
	}
	if p := pins(t, repo); p["upstream/src-a/skills"] != head || p["upstream/src-a/agents"] != head {
		t.Fatalf("pins = %v, want both entries at %s", p, head)
	}
}
