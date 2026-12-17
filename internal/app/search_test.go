package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

func search(t *testing.T, s *Session, query string) SearchView {
	t.Helper()
	return searchWith(t, s, query, defaultSearchLimits)
}

func searchWith(t *testing.T, s *Session, query string, lim searchLimits) SearchView {
	t.Helper()
	v, err := s.search(context.Background(), query, lim)
	if err != nil {
		t.Fatalf("search %q: %v", query, err)
	}
	return v
}

// places renders a result one match per line, "id field file:line excerpt".
func places(v SearchView) []string {
	var out []string
	for _, h := range v.Hits {
		for _, m := range h.Matches {
			out = append(out, fmt.Sprintf("%s %s %s:%d %s", h.ID, m.Field, m.File, m.Line, m.Excerpt))
		}
	}
	return out
}

func wantPlaces(t *testing.T, v SearchView, want ...string) {
	t.Helper()
	if got := places(v); !slices.Equal(got, want) {
		t.Errorf("matches of %q:\n  %s\nwant\n  %s", v.Query, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skip("cannot create a symlink: ", err)
	}
}

func TestSearchFindsNamesDescriptionsAndNestedText(t *testing.T) {
	repo, home := fixture(t)
	alpha := filepath.Join(repo, "skills", "alpha")
	write(t, filepath.Join(alpha, "docs", "deep", "notes.md"), "one\r\nthe Needle (x) here\r\nneedle again")
	write(t, filepath.Join(repo, "hooks", "guard", "HOOK.md"), "---\ndescription: >\n  stops a\n  needle\n---\n")
	s := load(t, repo, home)

	v := search(t, s, "  nEEdle ")
	if v.Query != "nEEdle" || v.Truncated || v.Skipped != (SearchSkipped{}) {
		t.Errorf("view %+v", v)
	}
	wantPlaces(t, v,
		"skills/own/alpha text docs/deep/notes.md:2 the Needle (x) here",
		"skills/own/alpha text docs/deep/notes.md:3 needle again",
		"hooks/own/guard description HOOK.md:4 stops a needle")
	if got, want := v.Hits[0].Matches[0].Path, filepath.Join(alpha, "docs", "deep", "notes.md"); got != want {
		t.Errorf("path %s, want %s", got, want)
	}
	if _, err := s.File(v.Hits[0].Matches[0].Path); err != nil {
		t.Errorf("File refuses the match's path: %v", err)
	}

	// The name, then the description once, then the other lines.
	wantPlaces(t, search(t, s, "gamma"),
		"skills/src-a/gamma name :0 gamma",
		"skills/src-a/gamma description SKILL.md:3 gamma skill for tests",
		"skills/src-a/gamma text SKILL.md:2 name: gamma",
		"skills/src-a/gamma text SKILL.md:6 # Gamma")
	// an agent definition's root is its one file, not agents/
	write(t, filepath.Join(repo, "agents", "stray.txt"), "helper\n")
	write(t, filepath.Join(repo, "agents", "sub", "x.md"), "helper\n")
	wantPlaces(t, search(t, s, "helper"),
		"agents/own/helper name :0 helper",
		"agents/own/helper description helper.md:3 helper agent for tests",
		"agents/own/helper text helper.md:2 name: helper",
		"agents/own/helper text helper.md:6 # Helper")
	// the query is literal, and a description matches across its lines
	wantPlaces(t, search(t, s, "n.edle"))
	wantPlaces(t, search(t, s, "Needle (X)"), "skills/own/alpha text docs/deep/notes.md:2 the Needle (x) here")
	wantPlaces(t, search(t, s, "a needle"), "hooks/own/guard description HOOK.md:2 stops a needle")
	// the key of the description is not the description
	for _, p := range places(search(t, s, "description")) {
		if strings.Contains(p, " description ") {
			t.Errorf("the key matched as a description: %s", p)
		}
	}
}

// Nothing outside a component's root is read or returned: not the
// config's own files, a stray file beside the components, or the target
// of a link in a component, wherever it points.
// matrix: proceed
func TestSearchStaysInsideComponentRoots(t *testing.T) {
	repo, home := fixture(t)
	const secret = "topsecret"
	for _, p := range []string{
		filepath.Join(home, "outside", "secret.txt"),
		filepath.Join(home, "outside", "dir", "SKILL.md"),
		filepath.Join(repo, "notes.md"),
		filepath.Join(repo, "skills", "README.md"),
		filepath.Join(repo, "upstream", "src-a", "README.md"),
	} {
		write(t, p, secret+"\n")
	}
	s := load(t, repo, home)
	wantPlaces(t, search(t, s, secret))

	alpha := filepath.Join(repo, "skills", "alpha")
	symlink(t, filepath.Join(home, "outside", "secret.txt"), filepath.Join(alpha, "file"))
	symlink(t, filepath.Join("..", "..", "notes.md"), filepath.Join(alpha, "relative"))
	symlink(t, filepath.Join(home, "outside"), filepath.Join(alpha, "dir"))
	symlink(t, filepath.Join(home, "nowhere"), filepath.Join(alpha, "dangling"))
	symlink(t, "SKILL.md", filepath.Join(alpha, "inner")) // also inside the root
	symlink(t, filepath.Join(home, "outside", "dir"), filepath.Join(repo, "skills", "linked"))
	// a main file that is a link gives no description either
	if err := os.Mkdir(filepath.Join(repo, "skills", "epsilon"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "outside", "e.md"), "---\nname: epsilon\ndescription: "+secret+"\n---\n")
	symlink(t, filepath.Join(home, "outside", "e.md"), filepath.Join(repo, "skills", "epsilon", "SKILL.md"))

	v := search(t, s, secret)
	wantPlaces(t, v)
	// five in alpha, and epsilon's main file, counted once
	if v.Skipped.NonRegular != 6 {
		t.Errorf("skipped %+v, want 6 links", v.Skipped)
	}
	if got := places(search(t, s, "# alpha")); len(got) != 1 {
		t.Errorf("a link inside the root was followed: %v", got)
	}
}

// A type directory that links out of the config: its components keep
// their names, and no file of them is read. One that links inside works.
func TestSearchTypeDirectoryLinks(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	for _, tc := range []struct {
		dir     string
		outside int
		want    []string
	}{
		{filepath.Join(home, "elsewhere"), 1, []string{"hooks/own/ward name :0 ward"}},
		{filepath.Join(repo, "my-hooks"), 0, []string{"hooks/own/ward name :0 ward", "hooks/own/ward description HOOK.md:2 a ward"}},
	} {
		write(t, filepath.Join(tc.dir, "ward", "HOOK.md"), "---\ndescription: a ward\n---\n")
		link := filepath.Join(repo, "hooks")
		_ = os.Remove(link)
		symlink(t, tc.dir, link)
		v := search(t, s, "ward")
		wantPlaces(t, v, tc.want...)
		if v.Skipped.Outside != tc.outside {
			t.Errorf("%s: skipped %+v, want %d outside", tc.dir, v.Skipped, tc.outside)
		}
	}
}

// matrix: proceed
func TestSearchSkipsBinaryAndLargeFiles(t *testing.T) {
	repo, home := fixture(t)
	alpha := filepath.Join(repo, "skills", "alpha")
	write(t, filepath.Join(alpha, "a.bin"), "needle\n\x00")
	write(t, filepath.Join(alpha, "big.txt"), "needle\n"+strings.Repeat("x", defaultSearchLimits.file))
	write(t, filepath.Join(alpha, "fits.txt"), "needle\n"+strings.Repeat("x", defaultSearchLimits.file-7))
	write(t, filepath.Join(alpha, "latin1.txt"), "\xe9 needle \xff\n")
	// a main file over the size limit still gives its description
	write(t, filepath.Join(repo, "skills", "beta", "SKILL.md"),
		"---\nname: beta\ndescription: a needle\n---\nneedle\n"+strings.Repeat("x", defaultSearchLimits.file))
	s := load(t, repo, home)
	v := search(t, s, "needle")
	wantPlaces(t, v,
		"skills/own/alpha text fits.txt:1 needle",
		"skills/own/alpha text latin1.txt:1 \xe9 needle \xff",
		"skills/own/beta description SKILL.md:3 a needle")
	if want := (SearchSkipped{Binary: 1, Large: 2}); v.Skipped != want {
		t.Errorf("skipped %+v, want %+v", v.Skipped, want)
	}
	if v.Truncated {
		t.Error("a skipped file is counted, it does not truncate the search")
	}
}

func TestSearchCountsAnUnreadableFile(t *testing.T) {
	if goruntime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("file modes do not stop this user from reading")
	}
	repo, home := fixture(t)
	s := load(t, repo, home)
	alpha := filepath.Join(repo, "skills", "alpha")
	write(t, filepath.Join(alpha, "locked.txt"), "needle\n")
	write(t, filepath.Join(alpha, "open.txt"), "needle\n")
	if err := os.Chmod(filepath.Join(alpha, "locked.txt"), 0); err != nil {
		t.Fatal(err)
	}
	v := search(t, s, "needle")
	wantPlaces(t, v, "skills/own/alpha text open.txt:1 needle")
	if v.Skipped.Unreadable != 1 {
		t.Errorf("skipped %+v", v.Skipped)
	}
}

func TestSearchLimits(t *testing.T) {
	repo, home := fixture(t)
	alpha := filepath.Join(repo, "skills", "alpha")
	write(t, filepath.Join(alpha, "a.txt"), strings.Repeat("needle\n", 5))
	write(t, filepath.Join(alpha, "b.txt"), "needle\n")
	write(t, filepath.Join(repo, "skills", "beta", "a.txt"), strings.Repeat("needle\n", 3))
	// the last component in the order matches by name only
	write(t, filepath.Join(repo, "hooks", "needle", "HOOK.md"), "---\ndescription: last\n---\n")
	s := load(t, repo, home)

	type counts struct {
		alpha, beta         int
		moreAlpha, moreBeta bool
		truncated           bool
	}
	for name, tc := range map[string]struct {
		set  func(*searchLimits)
		want counts
	}{
		"none reached":               {func(*searchLimits) {}, counts{6, 3, false, false, false}},
		"exactly reached":            {func(l *searchLimits) { l.componentMatches, l.matches = 6, 9 }, counts{6, 3, false, false, false}},
		"matches per component":      {func(l *searchLimits) { l.componentMatches = 2 }, counts{2, 2, true, true, true}},
		"matches of the search":      {func(l *searchLimits) { l.matches = 7 }, counts{6, 1, false, true, true}},
		"entries per component":      {func(l *searchLimits) { l.componentEntries = 2 }, counts{5, 3, false, false, true}},
		"entries of the search":      {func(l *searchLimits) { l.entries = 3 }, counts{6, 0, false, false, true}},
		"bytes per component":        {func(l *searchLimits) { l.componentBytes = 100 }, counts{5, 3, false, false, true}},
		"bytes of the search":        {func(l *searchLimits) { l.bytes = 100 }, counts{5, 0, false, false, true}},
		"time":                       {func(l *searchLimits) { l.time = 0 }, counts{0, 0, false, false, true}},
		"bytes for the description ": {func(l *searchLimits) { l.head = 1 }, counts{6, 3, false, false, false}},
	} {
		lim := defaultSearchLimits
		tc.set(&lim)
		v := searchWith(t, s, "needle", lim)
		got := counts{truncated: v.Truncated}
		named := false
		for _, h := range v.Hits {
			switch h.Name {
			case "alpha":
				got.alpha, got.moreAlpha = len(h.Matches), h.More
			case "beta":
				got.beta, got.moreBeta = len(h.Matches), h.More
			case "needle":
				named = h.Matches[0].Field == SearchName
			}
		}
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
		if !named {
			t.Errorf("%s: the limit hid a name match", name)
		}
	}

	for name, q := range map[string]string{
		"empty": " \t", "too long": strings.Repeat("a", defaultSearchLimits.query+1),
		"two lines": "a\nb", "not UTF-8": "a\xff",
	} {
		if _, err := s.Search(context.Background(), q); err == nil {
			t.Errorf("%s query: no error", name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Search(ctx, "needle"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled search: %v", err)
	}
}

func TestSearchExcerptIsCutAroundTheMatch(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "skills", "alpha", "long.txt"), strings.Repeat("é", 500)+"needle"+strings.Repeat("ü", 500))
	v := search(t, load(t, repo, home), "needle")
	want := "…" + strings.Repeat("é", excerptContext) + "needle" + strings.Repeat("ü", excerptContext) + "…"
	if got := v.Hits[0].Matches[0].Excerpt; got != want {
		t.Errorf("excerpt %q", got)
	}
}

// One session, no Refresh: each search shows the files as they are.
func TestSearchHasNoStaleHitsAfterEdits(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	notes := filepath.Join(repo, "skills", "alpha", "notes.md")
	write(t, notes, "needle\n")
	wantPlaces(t, search(t, s, "needle"), "skills/own/alpha text notes.md:1 needle")
	write(t, notes, "first\nneedle\n")
	wantPlaces(t, search(t, s, "needle"), "skills/own/alpha text notes.md:2 needle")
	write(t, notes, "gone\n")
	wantPlaces(t, search(t, s, "needle"))

	// a component added, then removed on disk
	fresh := filepath.Join(repo, "skills", "fresh")
	write(t, filepath.Join(fresh, "SKILL.md"), "---\nname: fresh\ndescription: needle\n---\n")
	wantPlaces(t, search(t, s, "needle"), "skills/own/fresh description SKILL.md:3 needle")
	if err := os.RemoveAll(fresh); err != nil {
		t.Fatal(err)
	}
	wantPlaces(t, search(t, s, "needle"))

	// the installed name follows a staged override, and its discard
	if _, err := s.SetOverride("own/alpha", "needle"); err != nil {
		t.Fatal(err)
	}
	v := search(t, s, "needle")
	wantPlaces(t, v, "skills/own/alpha name :0 needle")
	if v.Hits[0].Name != "alpha" || v.Hits[0].Installed != "needle" {
		t.Errorf("hit %+v", v.Hits[0])
	}
	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	wantPlaces(t, search(t, s, "needle"))
}

// Vendoring, update and a staged update's apply change what a search
// finds in the same session; a staged update alone does not.
func TestSearchFollowsUpdates(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	both := func(text string) []string {
		return []string{
			"skills/acme/format-on-write text SKILL.md:5 " + text,
			"skills/acme/go-profiling text SKILL.md:5 " + text,
		}
	}
	wantPlaces(t, search(t, s, "v1"), both("v1")...)
	bump(t, src, "v2")
	if _, err := s.Run("update"); err != nil {
		t.Fatal(err)
	}
	wantPlaces(t, search(t, s, "v1"))
	wantPlaces(t, search(t, s, "v2"), both("v2")...)

	bump(t, src, "v3")
	u := checkOne(t, s)
	wantPlaces(t, search(t, s, "v3")) // staged, not in the config
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	wantPlaces(t, search(t, s, "v2"))
	wantPlaces(t, search(t, s, "v3"), both("v3")...)
}

func TestSearchFollowsVendoring(t *testing.T) {
	repo, home, remote := addEnv(t, true)
	s := load(t, repo, home)
	wantPlaces(t, search(t, s, "a skill"))
	b := browse(t, s, remote)
	if _, err := s.Add(context.Background(), b, b.Name, []string{"skills/a"}); err != nil {
		t.Fatal(err)
	}
	wantPlaces(t, search(t, s, "a skill"), "skills/"+b.Name+"/a description SKILL.md:3 a skill")
}

// endsAfter is a context that is cancelled from its nth check on.
type endsAfter struct {
	context.Context
	checks int
}

func (c *endsAfter) Err() error {
	if c.checks--; c.checks < 0 {
		return context.Canceled
	}
	return nil
}

// A tree of directories without a file must not keep a cancelled search
// running.
func TestSearchIsCancelledBetweenDirectories(t *testing.T) {
	repo, home := fixture(t)
	deep := filepath.Join(repo, "skills", "alpha", strings.Repeat("d"+string(filepath.Separator), 30))
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	count := &endsAfter{context.Background(), 1 << 20}
	if _, err := s.Search(count, "needle"); err != nil {
		t.Fatal(err)
	}
	if used := 1<<20 - count.checks; used < 30 {
		t.Fatalf("the search checked its context %d times over 30 nested directories", used)
	}
	if _, err := s.Search(&endsAfter{context.Background(), 20}, "needle"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled search: %v", err)
	}
}

func TestSearchRefusesDuringAWrite(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	release, err := flock.Acquire(core.RepoLockPath(home, repo))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := s.Search(context.Background(), "alpha"); !errors.Is(err, ErrLocked) {
		t.Errorf("search during a write: %v, want ErrLocked", err)
	}
}
