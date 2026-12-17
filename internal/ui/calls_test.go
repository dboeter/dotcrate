package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

func refOf(raw string) string { return newRef(raw).Ref }

// Every sentinel the facade exports has a row in the error table, so
// none reaches the page as a bare "refused".
func TestEveryFacadeErrorHasARow(t *testing.T) {
	for _, e := range app.Errors {
		if !slices.ContainsFunc(errorRows, func(row struct {
			err    error
			status int
			code   string
		}) bool {
			return row.err == e
		}) {
			t.Errorf("app.Errors lists %q, which the error table has no row for", e)
		}
	}
	for _, row := range errorRows {
		if !slices.Contains(Codes, row.code) {
			t.Errorf("the row of %q has the code %q, which Codes does not list", row.err, row.code)
		}
	}
}

// Each row of the design's error table, through a short call: the
// facade's error, wrapped as the facade wraps it, gets its status and
// its stable code.
func TestErrorTable(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{app.ErrLocked, 409, CodeLocked},
		{app.ErrUnsaved, 409, CodeUnsaved},
		{app.ErrChangedOnDisk, 409, CodeChangedOnDisk},
		{app.ErrTagsChanged, 409, CodeTagsChanged},
		{app.ErrDigestChanged, 409, CodeDigestChanged},
		{app.ErrUnknownReview, 404, CodeUnknownID},
		{app.ErrVendored, 409, CodeVendored},
		{app.ErrNotAdoptable, 409, CodeNotAdoptable},
		{app.ErrNotRestorable, 409, CodeNotRestorable},
		{context.Canceled, 409, CodeCanceled},
		{errors.New("vendir sync: exit status 1"), 422, CodeRefused},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f := newFake()
			f.fails("Save", fmt.Errorf("install.yml: %w", tc.err))
			h := start(t, f)
			e := wantError(t, h.post("/api/save", RevisionRequest{Revision: 1}), tc.status, tc.code)
			if !strings.Contains(e.Message, tc.err.Error()) {
				t.Errorf("message %q does not hold the facade's error %q", e.Message, tc.err)
			}
			// A failed call can still have changed the session, so the
			// revision rose and the error carries the new one.
			if e.Revision != 2 || h.rev() != 2 {
				t.Errorf("revision in the error = %d, server at %d; want 2", e.Revision, h.rev())
			}
		})
	}
}

// matrix: block
func TestSaveAfterTheConfigChangedOnDiskIsRefused(t *testing.T) {
	f := newFake()
	f.fails("Save", fmt.Errorf("install.yml: %w", app.ErrChangedOnDisk))
	h := start(t, f)
	wantError(t, h.post("/api/save", RevisionRequest{Revision: 1}), http.StatusConflict, CodeChangedOnDisk)
	// An auto-saving edit that hits ErrChangedOnDisk reverts the uncommitted draft in memory.
	wantError(t, h.post("/api/edits/toggle", ToggleRequest{
		Revision: h.rev(), Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: true,
	}), http.StatusConflict, CodeChangedOnDisk)
	if f.called("Revert") != 1 {
		t.Error("Revert did not run after auto-save failed")
	}
	// Refresh re-reads, and the page works on.
	wantOK[StateResponse](t, h.post("/api/refresh", RevisionRequest{Revision: h.rev()}))
	if f.called("Refresh") != 1 {
		t.Error("Refresh did not run")
	}
}

// A bad request is refused before it asks for the session: nothing
// runs, and the revision stays.
func TestBadRequests(t *testing.T) {
	f := newFake()
	h := start(t, f)
	for what, a := range map[string]answer{
		"a body that is not JSON":      h.post("/api/save", []byte("not json")),
		"an unknown field":             h.post("/api/save", []byte(`{"revision":1,"extra":true}`)),
		"data after the object":        h.post("/api/save", []byte(`{"revision":1} {}`)),
		"a field of the wrong type":    h.post("/api/save", []byte(`{"revision":"1"}`)),
		"a missing query parameter":    h.get("/api/file"),
		"a search without a query":     h.get("/api/search"),
		"a malformed ref in a query":   h.get("/api/file?path=not+base64url!"),
		"a malformed ref in a body":    h.post("/api/edits/toggle", ToggleRequest{Revision: 1, Runtime: "claude", Type: "skills", Installed: "!!"}),
		"a name with ref and text":     h.post("/api/edits/list", []byte(`{"revision":1,"runtime":"claude","type":"skills","names":[{"ref":"aGk","text":"hi"}]}`)),
		"a name with neither":          h.post("/api/edits/list", []byte(`{"revision":1,"runtime":"claude","type":"skills","names":[{}]}`)),
		"an unknown verb":              h.post("/api/jobs/run", []byte(`{"revision":1,"verb":"destroy"}`)),
		"a source on install":          h.post("/api/jobs/run", RunRequest{Revision: 1, Verb: "install", Source: refOf("s")}),
		"a malformed source":           h.post("/api/jobs/run", RunRequest{Revision: 1, Verb: "update", Source: "!!"}),
		"a browse with url and source": h.post("/api/jobs/browse", BrowseRequest{Revision: 1, URL: "u", Source: refOf("s")}),
		"a browse with neither":        h.post("/api/jobs/browse", BrowseRequest{Revision: 1}),
		"a cancel with a field":        h.post("/api/jobs/x/cancel", []byte(`{"revision":1}`)),
		"a malformed Last-Event-ID": h.send(h.request(http.MethodGet, "/api/jobs/x/events", nil, func(r *http.Request) {
			r.Header.Set("Last-Event-ID", "soon")
		})),
	} {
		e := decode[ErrorResponse](t, a)
		if a.status != http.StatusBadRequest || e.Code != CodeBadRequest {
			t.Errorf("%s: status %d, code %q, message %q; want 400 bad_request", what, a.status, e.Code, e.Message)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("bad requests reached the facade: %v", f.calls)
	}
	if h.rev() != 1 {
		t.Errorf("revision = %d after bad requests, want 1", h.rev())
	}
	if cur, _ := h.srv.jobs.current(); cur != nil {
		t.Errorf("a bad job start left the job slot taken: %+v", cur)
	}
	// An unknown route under /api answers in the API's error shape.
	if a := h.get("/api/nowhere"); a.status != http.StatusNotFound || decode[ErrorResponse](t, a).Code != CodeBadRequest {
		t.Errorf("an unknown route: status %d, body %q", a.status, a.body)
	}
}

// matrix: block
func TestRequestWithAnOldRevisionChangesNothing(t *testing.T) {
	f := newFake()
	h := start(t, f)
	// Another tab makes an edit: the session is at revision 2.
	wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{Revision: 1, Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: true}))
	if h.rev() != 2 {
		t.Fatalf("revision = %d after one edit, want 2", h.rev())
	}
	// This tab still shows revision 1: nothing it sends may run.
	for path, body := range map[string]any{
		"/api/save":                RevisionRequest{Revision: 1},
		"/api/discard":             RevisionRequest{Revision: 1},
		"/api/refresh":             RevisionRequest{Revision: 1},
		"/api/edits/toggle":        ToggleRequest{Revision: 1, Runtime: "claude", Type: "skills", Installed: refOf("hi")},
		"/api/edits/list":          ListRequest{Revision: 1, Runtime: "claude", Type: "skills"},
		"/api/edits/exclude":       ListRequest{Revision: 1, Runtime: "claude", Type: "skills"},
		"/api/edits/preset":        PresetRequest{Revision: 1, Runtime: "claude", Preset: "lean"},
		"/api/edits/preset-toggle": PresetToggleRequest{Revision: 1, Preset: "lean", Installed: refOf("hi")},
		"/api/edits/override":      OverrideRequest{Revision: 1, Key: refOf("own/hello")},
		"/api/tags":                TagsRequest{Revision: 1, ID: refOf("skills/own/hello"), Tags: []string{}},
		"/api/edits/ref":           RefRequest{Revision: 1, Source: refOf("src"), GitRef: "v2"},
		"/api/adopt":               AdoptRequest{Revision: 1, Dest: refOf("/d")},
		"/api/restore":             RestoreRequest{Revision: 1, Dest: refOf("/d"), Generation: refOf("g")},
		"/api/jobs/run":            RunRequest{Revision: 1, Verb: "install"},
		"/api/jobs/browse":         BrowseRequest{Revision: 1, URL: "https://example.com/a.git"},
		"/api/jobs/add":            AddRequest{Revision: 1, Browse: "b", Name: "n", Paths: []string{}},
		"/api/jobs/vet":            VetRequest{Revision: 1},
		"/api/browse/b/plan":       PlanAddRequest{Revision: 1, Name: "n", Paths: []string{}},
	} {
		e := wantError(t, h.post(path, body), http.StatusConflict, CodeStale)
		if e.Revision != 2 {
			t.Errorf("%s: the stale answer carries revision %d, want the current 2", path, e.Revision)
		}
	}
	if got := f.calls; !reflect.DeepEqual(got, []string{"Toggle", "Save"}) {
		t.Errorf("stale requests reached the facade: %v", got)
	}
	if h.rev() != 2 {
		t.Errorf("revision = %d after stale requests, want 2", h.rev())
	}
	if cur, _ := h.srv.jobs.current(); cur != nil {
		t.Errorf("a stale job start left the job slot taken: %+v", cur)
	}
}

// Only an empty list removes tags: a request that forgot them does not.
func TestTagsRequestNeedsItsTags(t *testing.T) {
	f := newFake()
	h := start(t, f)
	for _, body := range []any{
		map[string]any{"revision": 1, "id": refOf("skills/own/hello")},
		map[string]any{"revision": 1, "id": refOf("skills/own/hello"), "tags": nil},
	} {
		wantError(t, h.post("/api/tags", body), http.StatusBadRequest, CodeBadRequest)
	}
	if len(f.calls) != 0 {
		t.Errorf("the facade got %v", f.calls)
	}
	wantOK[StateResponse](t, h.post("/api/tags", TagsRequest{Revision: 1, ID: refOf("skills/own/hello"), Tags: []string{}}))
	if got := f.argsOf("SetTags"); !reflect.DeepEqual(got, []any{"skills/own/hello", []string{}}) {
		t.Errorf("SetTags got %q", got)
	}
}

// The revision rises after every call that can change the session, and
// never after a read.
func TestRevisionRisesAfterEveryCallThatCanChangeTheSession(t *testing.T) {
	f := newFake()
	h := start(t, f)
	for _, path := range []string{"/api/state", "/api/pending", "/api/file?path=" + refOf("p"), "/api/diff?dest=" + refOf("d"),
		"/api/backups?dest=" + refOf("d"), "/api/backup-diff?dest=" + refOf("d") + "&gen=" + refOf("g"),
		"/api/upstream-diff?source=" + refOf("s"), "/api/search?q=x", "/api/jobs/current"} {
		if a := h.get(path); a.status != http.StatusOK {
			t.Errorf("GET %s: status %d, body %q", path, a.status, a.body)
		}
	}
	if h.rev() != 1 {
		t.Fatalf("revision = %d after reads, want 1", h.rev())
	}
	want := int64(1)
	for _, c := range []struct {
		path string
		body func(rev int64) any
	}{
		{"/api/edits/toggle", func(r int64) any {
			return ToggleRequest{Revision: r, Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: true}
		}},
		{"/api/edits/list", func(r int64) any { return ListRequest{Revision: r, Runtime: "claude", Type: "skills"} }},
		{"/api/edits/exclude", func(r int64) any { return ListRequest{Revision: r, Runtime: "claude", Type: "skills"} }},
		{"/api/edits/preset", func(r int64) any { return PresetRequest{Revision: r, Runtime: "claude", Preset: "lean"} }},
		{"/api/edits/preset-toggle", func(r int64) any {
			return PresetToggleRequest{Revision: r, Preset: "lean", Installed: refOf("hi")}
		}},
		{"/api/edits/override", func(r int64) any { return OverrideRequest{Revision: r, Key: refOf("own/hello"), Installed: "hi"} }},
		{"/api/edits/ref", func(r int64) any { return RefRequest{Revision: r, Source: refOf("src"), GitRef: "v2"} }},
		{"/api/tags", func(r int64) any { return TagsRequest{Revision: r, ID: refOf("skills/own/hello"), Tags: []string{"a"}} }},
		{"/api/save", func(r int64) any { return RevisionRequest{Revision: r} }},
		{"/api/discard", func(r int64) any { return RevisionRequest{Revision: r} }},
		{"/api/refresh", func(r int64) any { return RevisionRequest{Revision: r} }},
		{"/api/adopt", func(r int64) any { return AdoptRequest{Revision: r, Dest: refOf("/d")} }},
		{"/api/restore", func(r int64) any { return RestoreRequest{Revision: r, Dest: refOf("/d"), Generation: refOf("g")} }},
	} {
		a := h.post(c.path, c.body(want))
		want++
		if a.status != http.StatusOK {
			t.Fatalf("POST %s: status %d, body %q", c.path, a.status, a.body)
		}
		// each of these answers carries the state at the new revision
		if got := decode[struct {
			Revision int64 `json:"revision"`
			State    State `json:"state"`
			Written  string
			Changed  bool
		}](t, a).Revision; got != want || h.rev() != want {
			t.Errorf("POST %s: answer at revision %d, server at %d; want %d", c.path, got, h.rev(), want)
		}
	}
}

// A value the page sends back reaches the facade as the raw bytes its
// ref names, and typed text as typed (gui.md, API types).
func TestRefsReachTheFacadeAsRawValues(t *testing.T) {
	f := newFake()
	f.written, f.changed = "skills/x\x1b/SKILL.md", true
	h := start(t, f)
	rev := func() int64 { return h.rev() }
	text := "typed"

	wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{Revision: rev(), Runtime: "claude", Type: "skills", Installed: refOf(hostile), On: true}))
	if got := f.argsOf("Toggle"); !reflect.DeepEqual(got, []any{"claude", app.ComponentType("skills"), hostile, true}) {
		t.Errorf("Toggle got %q", got)
	}

	names := []NameItem{{Ref: ptr(refOf(hostile))}, {Text: &text}}
	wantOK[StateResponse](t, h.post("/api/edits/list", ListRequest{Revision: rev(), Runtime: "claude", Type: "skills", Names: names}))
	if got := f.argsOf("SetList"); !reflect.DeepEqual(got, []any{"claude", app.ComponentType("skills"), []string{hostile, "typed"}}) {
		t.Errorf("SetList got %q", got)
	}
	// null names drop the key; an empty list writes an empty list
	wantOK[StateResponse](t, h.post("/api/edits/list", []byte(fmt.Sprintf(`{"revision":%d,"runtime":"claude","type":"skills","names":null}`, rev()))))
	if got := f.argsOf("SetList")[2].([]string); got != nil {
		t.Errorf("null names reached SetList as %#v, want nil", got)
	}
	wantOK[StateResponse](t, h.post("/api/edits/list", []byte(fmt.Sprintf(`{"revision":%d,"runtime":"claude","type":"skills","names":[]}`, rev()))))
	if got := f.argsOf("SetList")[2].([]string); got == nil || len(got) != 0 {
		t.Errorf("empty names reached SetList as %#v, want an empty list that is not nil", got)
	}
	wantOK[StateResponse](t, h.post("/api/edits/exclude", ListRequest{Revision: rev(), Runtime: "codex", Type: "agents", Names: names}))
	if got := f.argsOf("SetExclude"); !reflect.DeepEqual(got, []any{"codex", app.ComponentType("agents"), []string{hostile, "typed"}}) {
		t.Errorf("SetExclude got %q", got)
	}

	wantOK[StateResponse](t, h.post("/api/edits/preset-toggle", PresetToggleRequest{Revision: rev(), Preset: "lean", Installed: refOf(hostile), On: true}))
	if got := f.argsOf("TogglePreset"); !reflect.DeepEqual(got, []any{"lean", hostile, true}) {
		t.Errorf("TogglePreset got %q", got)
	}
	wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{Revision: rev(), Runtime: "codex", Type: "skills", Installed: refOf(hostile), OwnList: true}))
	if got := f.argsOf("ToggleOwn"); !reflect.DeepEqual(got, []any{"codex", hostile, false}) {
		t.Errorf("ToggleOwn got %q", got)
	}
	wantError(t, h.post("/api/edits/toggle", ToggleRequest{Revision: rev(), Runtime: "codex", Type: "agents", Installed: refOf("a"), OwnList: true}), http.StatusBadRequest, CodeBadRequest)
	wantOK[StateResponse](t, h.post("/api/edits/preset", PresetRequest{Revision: rev(), Runtime: "codex"}))
	if got := f.argsOf("UsePreset"); !reflect.DeepEqual(got, []any{"codex", ""}) {
		t.Errorf("UsePreset got %q", got)
	}
	wantOK[StateResponse](t, h.post("/api/edits/override", OverrideRequest{Revision: rev(), Key: refOf("src/" + hostile), Installed: "plain"}))
	if got := f.argsOf("SetOverride"); !reflect.DeepEqual(got, []any{"src/" + hostile, "plain"}) {
		t.Errorf("SetOverride got %q", got)
	}
	wantOK[StateResponse](t, h.post("/api/edits/ref", RefRequest{Revision: rev(), Source: refOf(hostile), GitRef: "v2"}))
	if got := f.argsOf("SetRef"); !reflect.DeepEqual(got, []any{hostile, "v2"}) {
		t.Errorf("SetRef got %q", got)
	}

	adopt := wantOK[AdoptResponse](t, h.post("/api/adopt", AdoptRequest{Revision: rev(), Dest: refOf(hostile)}))
	if got := f.argsOf("Adopt"); !reflect.DeepEqual(got, []any{hostile}) {
		t.Errorf("Adopt got %q", got)
	}
	if adopt.Written != `skills/x\x1b/SKILL.md` {
		t.Errorf("written = %q, want the path escaped", adopt.Written)
	}
	restore := wantOK[RestoreResponse](t, h.post("/api/restore", RestoreRequest{Revision: rev(), Dest: refOf(hostile), Generation: refOf("gen\xff")}))
	if got := f.argsOf("Restore"); !reflect.DeepEqual(got, []any{hostile, "gen\xff"}) {
		t.Errorf("Restore got %q", got)
	}
	if !restore.Changed {
		t.Error("restore: changed = false")
	}

	q := url.Values{"dest": {refOf(hostile)}, "gen": {refOf("gen\xff")}, "path": {refOf(hostile)}, "source": {refOf(hostile)}}
	for path, call := range map[string]string{
		"/api/file?path=" + q.Get("path"):                                 "File",
		"/api/diff?dest=" + q.Get("dest"):                                 "Diff",
		"/api/backups?dest=" + q.Get("dest"):                              "Backups",
		"/api/upstream-diff?source=" + q.Get("source"):                    "UpstreamDiff",
		"/api/backup-diff?dest=" + q.Get("dest") + "&gen=" + q.Get("gen"): "BackupDiff",
	} {
		if a := h.get(path); a.status != http.StatusOK {
			t.Errorf("GET %s: status %d, body %q", path, a.status, a.body)
		}
		if got := f.argsOf(call); len(got) == 0 || got[0] != hostile {
			t.Errorf("%s got %q", call, got)
		}
	}
	if got := f.argsOf("BackupDiff"); !reflect.DeepEqual(got, []any{hostile, "gen\xff"}) {
		t.Errorf("BackupDiff got %q", got)
	}
}

// What the reads answer: the mapped views of the facade's results.
func TestReadsAnswerTheMappedViews(t *testing.T) {
	f := newFake()
	f.fakeState = fullState()
	f.pending = fullDiff().Files[:1]
	f.file = []byte("line\x1b\n")
	f.diff = fullDiff()
	f.backups = []string{"g1", "g2"}
	h := start(t, f)

	state := wantOK[StateResponse](t, h.get("/api/state"))
	if !reflect.DeepEqual(state, stateResponse(1, fullState())) {
		t.Errorf("GET /state differs from the mapped state:\n%+v", state)
	}
	if got := wantOK[PendingResponse](t, h.get("/api/pending")); !reflect.DeepEqual(got, pendingResponse(1, f.pending)) {
		t.Errorf("GET /pending = %+v", got)
	}
	if got := wantOK[FileResponse](t, h.get("/api/file?path="+refOf("p"))); got.Content != "line\\x1b\n" {
		t.Errorf("GET /file content = %q, want the escape character escaped", got.Content)
	}
	if got := wantOK[DiffResponse](t, h.get("/api/diff?dest="+refOf("d"))); !reflect.DeepEqual(got, diffOf(1, fullDiff())) {
		t.Errorf("GET /diff = %+v", got)
	}
	if got := wantOK[BackupsResponse](t, h.get("/api/backups?dest="+refOf("d"))); !reflect.DeepEqual(got, backupsResponse(1, f.backups)) {
		t.Errorf("GET /backups = %+v", got)
	}

	// /upstream-diff with a file answers that file's entry alone, and
	// no entry for a file the diff does not list.
	one := wantOK[DiffResponse](t, h.get("/api/upstream-diff?source="+refOf("s")+"&file="+refOf("b.md")))
	if len(one.Files) != 1 || one.Files[0].Path != "b.md" || one.Old != "installed" {
		t.Errorf("upstream-diff of b.md = %+v", one)
	}
	none := wantOK[DiffResponse](t, h.get("/api/upstream-diff?source="+refOf("s")+"&file="+refOf("absent.md")))
	if none.Files == nil || len(none.Files) != 0 {
		t.Errorf("upstream-diff of a file the diff does not list = %+v, want no files", none.Files)
	}
	if !strings.Contains(string(h.get("/api/upstream-diff?source="+refOf("s")+"&file="+refOf("absent.md")).body), `"files":[]`) {
		t.Error("an empty file list is not written as []")
	}
	all := wantOK[DiffResponse](t, h.get("/api/upstream-diff?source="+refOf("s")))
	if len(all.Files) != len(fullDiff().Files) {
		t.Errorf("upstream-diff without a file has %d files, want %d", len(all.Files), len(fullDiff().Files))
	}
}

// Strings from a component, a remote or an error leave the server
// escaped, and a ref gives the raw bytes back (gui.md, API types), through the real
// handlers.
func TestHandlersEscapeWhatTheySend(t *testing.T) {
	f := newFake()
	f.fakeState = filled[fakeState](hostile)
	f.fails("Refresh", errors.New("cannot read "+hostile))
	h := start(t, f)

	a := h.get("/api/state")
	for _, want := range []string{`a\\x1bb`, `b\\rc`, `c\\u202ed`, `d\\xffe`} {
		if !strings.Contains(string(a.body), want) {
			t.Errorf("GET /state does not hold the escaped form %s", want)
		}
	}
	// JSON writes an escape character as \u001b, a carriage return as \r
	// and a byte that is not UTF-8 as \ufffd; it writes a bidirectional
	// override as the character itself.
	for _, raw := range []string{`\u001b`, `\r`, "\u202e", `\ufffd`} {
		if strings.Contains(strings.ReplaceAll(string(a.body), `\\`, ""), raw) {
			t.Errorf("GET /state holds the raw character %s", raw)
		}
	}
	state := wantOK[StateResponse](t, a)
	if raw, err := decodeRef(state.State.Components[0].Installed.Ref); err != nil || raw != hostile {
		t.Errorf("the installed ref decodes to %q, %v", raw, err)
	}

	e := wantError(t, h.post("/api/refresh", RevisionRequest{Revision: 1}), http.StatusUnprocessableEntity, CodeRefused)
	if e.Message != "cannot read "+text(hostile) {
		t.Errorf("error message = %q, want it escaped", e.Message)
	}
}

func TestInstallEditsKeepBrowseWhileSetRefDropsIt(t *testing.T) {
	f := newFake()
	f.browsed = app.BrowseView{URL: "https://example.com/a", Ref: "main", Commit: "aaaa", Name: "a"}
	f.addLines = []app.AddLine{{Path: "skills/x", Source: "a"}}
	h := start(t, f)

	fin := h.finished(h.startJob("/api/jobs/browse", BrowseRequest{Revision: 1, URL: "https://example.com/a"}))
	if fin.Browse == nil {
		t.Fatalf("browse finished without result: %+v", fin)
	}
	id := fin.Browse.ID

	// Toggling a component only changes install.yml, so the open browse stays usable.
	wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{
		Revision: h.rev(), Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: false,
	}))
	wantOK[PlanAddResponse](t, h.post("/api/browse/"+id+"/plan", PlanAddRequest{Revision: h.rev(), Name: "a", Paths: []string{refOf("skills/x")}}))

	// Editing a source's git ref changes sources.yml, which expires the browse result.
	wantOK[StateResponse](t, h.post("/api/edits/ref", RefRequest{
		Revision: h.rev(), Source: refOf("src"), GitRef: "v2",
	}))
	wantError(t, h.post("/api/browse/"+id+"/plan", PlanAddRequest{Revision: h.rev(), Name: "a", Paths: []string{refOf("skills/x")}}), http.StatusNotFound, CodeUnknownID)
}
