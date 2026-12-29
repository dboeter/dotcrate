package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	tagAlpha = "skills/own/alpha"
	tagBeta  = "skills/src/beta"
)

// tagRepo holds an own skill, a vendored one, a hook-free manifest with a
// preset and an override, and no tags.
func tagRepo(t *testing.T) (repo, home string) {
	t.Helper()
	root := t.TempDir()
	repo, home = filepath.Join(root, "repo"), filepath.Join(root, "home")
	for path, content := range map[string]string{
		"install.yml": "overrides:\n  src/beta: renamed\npresets:\n  lean: [alpha, renamed]\n" +
			"runtimes:\n  claude:\n    skills: preset:lean\n  codex:\n    skills: [alpha]\n",
		"skills/alpha/SKILL.md":             "---\nname: alpha\ndescription: a\n---\n",
		"upstream/src/skills/beta/SKILL.md": "---\nname: beta\ndescription: b\n---\n",
	} {
		writeTagFile(t, filepath.Join(repo, path), content)
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return repo, home
}

func writeTagFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadTagRepo(t *testing.T, repo, home string) *Session {
	t.Helper()
	s, err := Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func tagsByID(s *Session) map[string][]string { return s.Tags().ByID }

// decisions is everything a tag must not change: the components
// (digest, approval, selection and installed name included),
// the plan and its digest, the checks, the status and the manifests.
func decisions(t *testing.T, s *Session) []any {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join(s.ConfigDir(), "install.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return []any{s.Components(), s.Runtimes(), s.Presets(), s.Records(), s.PlanDigest(), s.PlanError(),
		s.Findings(), s.Status(), s.Needs(), s.Dirty(), string(manifest)}
}

func TestTagsChangeNoDigestApprovalPlanOrSelection(t *testing.T) {
	repo, home := tagRepo(t)
	s := loadTagRepo(t, repo, home)
	before := decisions(t, s)
	if s.PlanDigest() == "" {
		t.Fatalf("the config has no plan: %s", s.PlanError())
	}
	same := func(when string, s *Session) {
		t.Helper()
		if got := decisions(t, s); !reflect.DeepEqual(got, before) {
			t.Errorf("%s: something else than the tags changed", when)
		}
	}
	for _, id := range []string{tagAlpha, tagBeta} {
		if err := s.SetTags(id, []string{"Writing ", "a b", "writing"}); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string][]string{tagAlpha: {"a b", "writing"}, tagBeta: {"a b", "writing"}}
	if got := tagsByID(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("tags = %v, want %v", got, want)
	}
	same("after tagging", s)
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	same("after a refresh", s)
	same("in a new session", loadTagRepo(t, repo, home))
	for _, content := range []string{"tags:\n  skills/own/gone: [x]\n", "tags: [", "tags:\n  " + tagAlpha + ": ['']\n"} {
		writeTagFile(t, filepath.Join(repo, tagsFile), content)
		same("with tags.yml "+content, loadTagRepo(t, repo, home))
	}
	// the files in upstream/ are as they were
	entries, err := os.ReadDir(filepath.Join(repo, "upstream/src/skills/beta"))
	if err != nil || len(entries) != 1 {
		t.Errorf("upstream holds %v, %v", entries, err)
	}
}

// Tagging while an edit is staged neither saves nor drops the edit.
func TestTagsLeaveAStagedEditAlone(t *testing.T) {
	repo, home := tagRepo(t)
	s := loadTagRepo(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "renamed", true); err != nil {
		t.Fatal(err)
	}
	before := decisions(t, s)
	if err := s.SetTags(tagAlpha, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if got := decisions(t, s); !reflect.DeepEqual(got, before) || len(s.Dirty()) != 1 {
		t.Error("the staged edit changed")
	}
	if s.Revert(); len(tagsByID(s)) != 1 {
		t.Error("Revert dropped the tags, which are not staged")
	}
}

// A new component has no tags, an override keeps them, and a renamed or
// removed component leaves an entry that can only be removed.
func TestTagsOfNewRenamedAndRemovedComponents(t *testing.T) {
	repo, home := tagRepo(t)
	s := loadTagRepo(t, repo, home)
	for _, id := range []string{tagAlpha, tagBeta} {
		if err := s.SetTags(id, []string{"x"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetOverride("src/beta", "other"); err != nil {
		t.Fatal(err)
	}
	if got := tagsByID(s)[tagBeta]; !reflect.DeepEqual(got, []string{"x"}) {
		t.Errorf("after an override the tags are %v", got)
	}
	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, "skills/alpha"), filepath.Join(repo, "skills/gamma")); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if got := tagsByID(s); !reflect.DeepEqual(got, map[string][]string{tagBeta: {"x"}}) {
		t.Errorf("after a rename the tags are %v", got)
	}
	want := []StaleTags{{ID: tagAlpha, Tags: []string{"x"}}}
	if got := s.Tags().Stale; !reflect.DeepEqual(got, want) {
		t.Errorf("stale = %v, want %v", got, want)
	}
	if err := s.SetTags(tagAlpha, []string{"y"}); err == nil {
		t.Error("a component that is gone took a tag")
	}
	if err := s.SetTags(tagAlpha, nil); err != nil {
		t.Fatal(err)
	}
	if got := s.Tags().Stale; len(got) != 0 {
		t.Errorf("stale = %v after the removal", got)
	}
}

func TestSetTagsKeepsTheRestOfTheFile(t *testing.T) {
	repo, home := tagRepo(t)
	path := filepath.Join(repo, tagsFile)
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	s := loadTagRepo(t, repo, home)
	if err := s.SetTags(tagAlpha, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("no tags created the file: %v", err)
	}
	if err := s.SetTags(tagAlpha, []string{"true", "b"}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(), tagsHeader+"tags:\n  skills/own/alpha: [b, \"true\"]\n"; got != want {
		t.Errorf("a new file holds\n%s\nwant\n%s", got, want)
	}
	// an edit made elsewhere since the session read the file survives
	writeTagFile(t, path, "# mine\ntags:\n  # why\n  skills/src/beta: [Second] # note\n  skills/own/alpha: [b]\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTags(tagAlpha, []string{"c"}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(), "# mine\ntags:\n  # why\n  skills/src/beta: [Second] # note\n  skills/own/alpha: [c]\n"; got != want {
		t.Errorf("after an edit the file holds\n%s\nwant\n%s", got, want)
	}
	if got := tagsByID(s)[tagBeta]; !reflect.DeepEqual(got, []string{"second"}) {
		t.Errorf("the other entry reads %v", got)
	}
}

func TestTagsRefusals(t *testing.T) {
	repo, home := tagRepo(t)
	path := filepath.Join(repo, tagsFile)
	s := loadTagRepo(t, repo, home)
	many := strings.Split(strings.Repeat("x ", maxTags+1), " ")[:maxTags+1]
	for i := range many {
		many[i] += string(rune('a' + i))
	}
	for name, tags := range map[string][]string{
		"empty": {" "}, "comma": {"a,b"}, "newline": {"a\nb"}, "hidden": {"a\u202eb"}, "emoji with a variation selector": {"\u2764\ufe0f"},
		"long": {strings.Repeat("é", maxTag+1)}, "not UTF-8": {"\xff"}, "many": many,
	} {
		if err := s.SetTags(tagAlpha, tags); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := s.SetTags("skills/own/ghost", []string{"x"}); err == nil {
		t.Error("an unknown component took a tag")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a refusal wrote the file: %v", err)
	}
	// an unreadable file is reported and never overwritten; an edit that
	// would change another entry is refused
	for _, content := range []string{
		"tags: [",
		"tags:\n  skills/own/alpha: &a [x]\n  skills/src/beta: *a\n",
		"tags:\n  skills/own/alpha: [x]\n---\nmine: 1\n",
		"tags:\n  skills/own/alpha: [x]\n---\n",
		"tags:\n  skills/own/alpha: [x]\n...\n\n# mine\n",
		"tags:\n  skills/own/alpha: [x]\n... # mine\n",
	} {
		writeTagFile(t, path, content)
		if err := s.Refresh(); err != nil {
			t.Fatal(err)
		}
		if broken := !strings.Contains(content, "*a"); broken != (s.Tags().Problem != "") {
			t.Errorf("%q: problem = %q", content, s.Tags().Problem)
		}
		if err := s.SetTags(tagAlpha, []string{"y"}); err == nil {
			t.Errorf("%q: edited", content)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("%q became %q", content, got)
		}
	}
}

// An entry is named by its component. A line break in that name does not
// start a line in the error about the entry.
func TestAnErrorNamesATaggedComponentOnOneLine(t *testing.T) {
	_, err := parseTags([]byte("tags:\n  \"skills/src/a\\nb\": [\"\"]\n"))
	if err == nil || !strings.Contains(err.Error(), `skills/src/a\nb: a tag is empty`) {
		t.Errorf("got %v", err)
	}
}

// An outside edit of the same component is refused and then shown; one of
// another component is kept.
func TestSetTagsKeepsAnOutsideEdit(t *testing.T) {
	repo, home := tagRepo(t)
	path := filepath.Join(repo, tagsFile)
	writeTagFile(t, path, "tags:\n  skills/own/alpha: [x]\n")
	s := loadTagRepo(t, repo, home)
	if got := tagsByID(s)[tagAlpha]; !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("shown = %v", got)
	}
	outside := "tags:\n  skills/own/alpha: [x, by-hand]\n  skills/src/beta: [z]\n"
	writeTagFile(t, path, outside)
	for _, tags := range [][]string{{"x", "y"}, nil} {
		s.tags = &tagsRead{byID: map[string][]string{tagAlpha: {"x"}}}
		if err := s.SetTags(tagAlpha, tags); !errors.Is(err, ErrTagsChanged) {
			t.Fatalf("SetTags(%v) = %v, want ErrTagsChanged", tags, err)
		}
		if got, _ := os.ReadFile(path); string(got) != outside {
			t.Fatalf("the refusal wrote %q", got)
		}
		if got := tagsByID(s)[tagAlpha]; !reflect.DeepEqual(got, []string{"by-hand", "x"}) {
			t.Errorf("after the refusal the session shows %v", got)
		}
	}
	if err := s.SetTags(tagAlpha, []string{"x", "y", "by-hand"}); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{tagAlpha: {"by-hand", "x", "y"}, tagBeta: {"z"}}
	if got := tagsByID(s); !reflect.DeepEqual(got, want) {
		t.Errorf("tags = %v, want %v", got, want)
	}
	// nobody saw the file that was broken when it was shown
	s.tags = &tagsRead{err: errors.New("broken")}
	if err := s.SetTags(tagAlpha, nil); !errors.Is(err, ErrTagsChanged) {
		t.Errorf("an entry that was not shown: %v", err)
	}
}

func TestEditTagsKeepsCommentsAndLineEndings(t *testing.T) {
	const file = "tags:\n  # about alpha\n  skills/own/alpha:\n    - keep # why\n    - drop\n  # about beta\n  skills/src/beta: [z]\n"
	for _, c := range []struct {
		name, in, id string
		tags         []string
		want         string
	}{
		{"a tag that stays keeps its comment", file, tagAlpha, []string{"keep", "new"},
			"tags:\n  # about alpha\n  skills/own/alpha:\n    - keep # why\n    - new\n  # about beta\n  skills/src/beta: [z]\n"},
		{"a removed entry hands its comment down", file, tagAlpha, nil,
			"tags:\n  # about alpha\n  # about beta\n  skills/src/beta: [z]\n"},
		{"the last entry leaves its comment", file, tagBeta, nil,
			"tags:\n  # about alpha\n  skills/own/alpha:\n    - keep # why\n    - drop\n  # about beta\n"},
		{"CRLF", "# mine\r\ntags:\r\n  skills/own/alpha: [x]\r\n", tagAlpha, []string{"y"},
			"# mine\r\ntags:\r\n  skills/own/alpha: [y]\r\n"},
	} {
		got, err := editTags([]byte(c.in), c.id, c.tags)
		if err != nil || string(got) != c.want {
			t.Errorf("%s:\n%q, %v\nwant\n%q", c.name, got, err, c.want)
		}
	}
}

// A file over the limit is reported and left alone, and loading a config
// does not read tags.yml at all.
func TestTagsFileIsBoundedAndReadOnDemand(t *testing.T) {
	repo, home := tagRepo(t)
	path := filepath.Join(repo, tagsFile)
	big := "tags: {}\n" + strings.Repeat("#", maxTagsFile)
	writeTagFile(t, path, big)
	s := loadTagRepo(t, repo, home)
	if s.tags != nil {
		t.Error("Load read tags.yml")
	}
	if got := s.Tags().Problem; !strings.Contains(got, "larger than 256 KiB") {
		t.Errorf("problem = %q", got)
	}
	if err := s.SetTags(tagAlpha, []string{"x"}); err == nil {
		t.Error("a file over the limit was edited")
	}
	if got, _ := os.ReadFile(path); string(got) != big {
		t.Error("a file over the limit was changed")
	}
	// an edit does not make a file that could not be read again
	full := "tags: {}\n" + strings.Repeat("#", maxTagsFile-10) + "\n"
	writeTagFile(t, path, full)
	if err := s.SetTags(tagAlpha, []string{"x"}); !errors.Is(err, errTagsSize) {
		t.Errorf("an edit over the limit: %v", err)
	}
	// a link to a regular file is followed, also when it is written
	target := filepath.Join(home, "elsewhere.yml")
	writeTagFile(t, target, "tags:\n  skills/own/alpha: [x]\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTags(tagAlpha, []string{"y"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "tags:\n  skills/own/alpha: [y]\n" {
		t.Errorf("the link's target holds %q", got)
	}
}
