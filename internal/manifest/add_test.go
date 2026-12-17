package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sourcesHeader = `# sources.yml — header survives
apiVersion: vendir.k14s.io/v1alpha1
kind: Config
directories:
  - path: upstream
    contents:
      - path: old # pinned for a reason
        git:
          url: https://x/old
          ref: main
`

func TestAddContentsAppendsAndKeepsComments(t *testing.T) {
	add := []Content{
		{Path: "acme/skills", URL: "https://x/acme", Ref: "v1", NewRootPath: "plugins/skills", IncludePaths: []string{"plugins/skills/{a,b}/**"}},
		{Path: "solo/skills/solo", URL: "https://x/solo", Ref: "main", ExcludePaths: []string{".git/**"}},
	}
	out, err := AddContents([]byte(sourcesHeader), add)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# sources.yml — header survives", "# pinned for a reason"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("lost %q:\n%s", want, out)
		}
	}
	got, err := ParseSources(out)
	if err != nil {
		t.Fatal(err)
	}
	want := []Source{
		{Name: "old", ContentPath: "old", URL: "https://x/old", Ref: "main"},
		{Name: "acme", ContentPath: "acme/skills", URL: "https://x/acme", Ref: "v1", NewRootPath: "plugins/skills", IncludePaths: []string{"plugins/skills/{a,b}/**"}},
		{Name: "solo", ContentPath: "solo/skills/solo", URL: "https://x/solo", Ref: "main", ExcludePaths: []string{".git/**"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed back:\n%+v\nwant\n%+v\n%s", got, want, out)
	}
}

func TestAddContentsCreatesAMissingFile(t *testing.T) {
	for _, orig := range []string{"", "# just a comment\n"} {
		out, err := AddContents([]byte(orig), []Content{{Path: "acme", URL: "u", Ref: "main", IncludePaths: []string{"skills/a/**"}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"apiVersion: vendir.k14s.io/v1alpha1", "kind: Config", "path: upstream", "path: acme"} {
			if !strings.Contains(string(out), want) {
				t.Fatalf("from %q: lacks %q:\n%s", orig, want, out)
			}
		}
		if got, _ := ParseSources(out); len(got) != 1 || got[0].Name != "acme" {
			t.Fatalf("from %q: parsed %+v", orig, got)
		}
	}
}

func TestAddContentsRefusesAnExistingSourceName(t *testing.T) {
	if _, err := AddContents([]byte(sourcesHeader), []Content{{Path: "old/skills", URL: "u", Ref: "main"}}); err == nil {
		t.Fatal("a second entry for an existing source was accepted")
	}
	if _, err := AddContents(nil, nil); err == nil {
		t.Fatal("adding nothing was accepted")
	}
}

const lockHeader = `apiVersion: vendir.k14s.io/v1alpha1
directories:
- contents:
  - git:
      commitTitle: keep me
      sha: aaaa
    path: old
  path: upstream
kind: LockConfig
`

func TestAddLockPinsAppendsUnderUpstream(t *testing.T) {
	out, err := AddLockPins([]byte(lockHeader), map[string]string{"acme/skills": "bbbb", "acme/agents": "bbbb"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "commitTitle: keep me") {
		t.Fatalf("lost an existing entry:\n%s", out)
	}
	pins := map[string]string{}
	if err := parseLockPins(out, pins); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"upstream/old": "aaaa", "upstream/acme/skills": "bbbb", "upstream/acme/agents": "bbbb"}
	if !reflect.DeepEqual(pins, want) {
		t.Fatalf("pins %v, want %v\n%s", pins, want, out)
	}
}

func TestAddLockPinsCreatesAMissingLock(t *testing.T) {
	out, err := AddLockPins(nil, map[string]string{"acme": "bbbb"})
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{}
	if err := parseLockPins(out, pins); err != nil {
		t.Fatal(err)
	}
	if pins["upstream/acme"] != "bbbb" || !strings.Contains(string(out), "kind: LockConfig") {
		t.Fatalf("pins %v:\n%s", pins, out)
	}
}

func TestAddLockPinsRefusesAPinnedPath(t *testing.T) {
	if _, err := AddLockPins([]byte(lockHeader), map[string]string{"old": "bbbb"}); err == nil {
		t.Fatal("re-pinning an existing content path was accepted")
	}
}

// dotcrate init's scaffold: contents holds only a commented example, so it
// parses as null.
func TestAddContentsIntoTheInitScaffold(t *testing.T) {
	scaffold, err := os.ReadFile(filepath.Join("..", "..", "cmd", "dotcrate", "scaffold", "sources.yml"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := AddContents(scaffold, []Content{{Path: "acme", URL: "u", Ref: "main", IncludePaths: []string{"skills/a/**"}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseSources(out)
	if err != nil || len(got) != 1 || got[0].Name != "acme" {
		t.Fatalf("parsed %+v, %v:\n%s", got, err, out)
	}
	if !strings.Contains(string(out), "# sources.yml") {
		t.Fatalf("lost the header:\n%s", out)
	}
}

func TestAddIncludePathsExtendsAnEntryInPlace(t *testing.T) {
	orig := sourcesHeader + "        includePaths:\n          - skills/{a,b}/** # the first two\n"
	out, err := AddIncludePaths([]byte(orig), map[string][]string{"old": {"skills/c/**"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := ParseSources(out)
	if len(got) != 1 || !reflect.DeepEqual(got[0].IncludePaths, []string{"skills/{a,b}/**", "skills/c/**"}) {
		t.Fatalf("parsed %+v:\n%s", got, out)
	}
	for _, want := range []string{"# pinned for a reason", "# the first two"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("lost %q:\n%s", want, out)
		}
	}
}

func TestAddIncludePathsRefusals(t *testing.T) {
	// an entry without includePaths takes everything; one glob would narrow it
	if _, err := AddIncludePaths([]byte(sourcesHeader), map[string][]string{"old": {"skills/c/**"}}); err == nil {
		t.Error("narrowing an include-everything entry was accepted")
	}
	if _, err := AddIncludePaths([]byte(sourcesHeader), map[string][]string{"nope": {"x/**"}}); err == nil {
		t.Error("an unknown content path was accepted")
	}
}

// SetLockPins moves existing pins in place, keeps every other entry and
// refuses a path the lock does not pin.
func TestSetLockPinsMovesOnlyNamedPins(t *testing.T) {
	two, err := AddLockPins([]byte(lockHeader), map[string]string{"acme/skills": "bbbb"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := SetLockPins(two, map[string]string{"acme/skills": "cccc"})
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{}
	if err := parseLockPins(out, pins); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"upstream/old": "aaaa", "upstream/acme/skills": "cccc"}; !reflect.DeepEqual(pins, want) {
		t.Fatalf("pins %v, want %v\n%s", pins, want, out)
	}
	if !strings.Contains(string(out), "commitTitle: keep me") {
		t.Fatalf("lost an existing entry's fields:\n%s", out)
	}
	if _, err := SetLockPins(two, map[string]string{"nope": "cccc"}); err == nil {
		t.Fatal("SetLockPins of an unpinned path succeeded")
	}
	if _, err := SetLockPins(two, nil); err == nil {
		t.Fatal("SetLockPins of nothing succeeded")
	}
}
