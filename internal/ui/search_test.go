package ui

import (
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

// The typed query reaches the facade as typed, and the answer is the
// mapped view; a search that finds nothing answers an empty list.
func TestSearchAnswersTheMappedView(t *testing.T) {
	f := newFake()
	f.found = fullSearch()
	h := start(t, f)
	got := wantOK[SearchResponse](t, h.get("/api/search?q="+url.QueryEscape("go & é+x")))
	if !reflect.DeepEqual(got, searchResponse(1, f.found)) {
		t.Errorf("GET /search = %+v", got)
	}
	if args := f.argsOf("Search"); !reflect.DeepEqual(args, []any{"go & é+x"}) {
		t.Errorf("Search got %q", args)
	}
	f.found = app.SearchView{Query: "x"}
	if got := wantOK[SearchResponse](t, h.get("/api/search?q=x")); got.Hits == nil || len(got.Hits) != 0 {
		t.Errorf("hits of an empty result = %#v, want an empty list", got.Hits)
	}
}

// A real session through the API: the match's path opens in /file, an
// edit on disk shows without a refresh, and an empty query is refused.
func TestEndToEndSearch(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir())
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	writeFile(t, filepath.Join(repo, "skills/alpha/SKILL.md"), "---\nname: alpha\ndescription: first\n---\n")
	nested := filepath.Join(repo, "skills/alpha/docs/deep/notes.md")
	writeFile(t, nested, "one\nthe Needle\n")
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, session)

	got := wantOK[SearchResponse](t, h.get("/api/search?q=needle"))
	if len(got.Hits) != 1 || got.Hits[0].ID != "skills/own/alpha" || len(got.Hits[0].Matches) != 1 {
		t.Fatalf("search = %+v", got)
	}
	m := got.Hits[0].Matches[0]
	if m.File != "docs/deep/notes.md" || m.Line != 2 || m.Excerpt != "the Needle" || m.Path == nil {
		t.Fatalf("match = %+v", m)
	}
	if file := wantOK[FileResponse](t, h.get("/api/file?path="+m.Path.Ref)); file.Content != "one\nthe Needle\n" {
		t.Errorf("the match's path opens %q", file.Content)
	}
	writeFile(t, nested, "one\n")
	if got := wantOK[SearchResponse](t, h.get("/api/search?q=needle")); len(got.Hits) != 0 {
		t.Errorf("stale hits after the file changed: %+v", got.Hits)
	}
	wantError(t, h.get("/api/search?q=+"), http.StatusUnprocessableEntity, CodeRefused)
}
