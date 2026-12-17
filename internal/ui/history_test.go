package ui

import (
	"errors"
	"net/http"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

func TestHistoryRoute(t *testing.T) {
	f := newFake()
	f.history = []app.HistoryView{fullHistory()}
	h := start(t, f)
	got := wantOK[HistoryResponse](t, h.get("/api/history?source="+refOf("src-a")))
	if got.Revision != 1 || got.Source.Label != "src-a" || len(got.Entries) != 5 || len(got.Revisions) != 2 || !got.Untracked {
		t.Errorf("history %+v", got)
	}
	if a := f.argsOf("History"); a[0] != "src-a" {
		t.Errorf("History got %v", a)
	}
	wantError(t, h.get("/api/history"), http.StatusBadRequest, CodeBadRequest)
	wantError(t, h.get("/api/history?source="), http.StatusBadRequest, CodeBadRequest)
	f.fails("History", errors.New("no such source"))
	wantError(t, h.get("/api/history?source="+refOf("x")), http.StatusUnprocessableEntity, CodeRefused)
}

// Postponing is a short call that needs no terminal: it approves nothing.
func TestPostponeAndResumeRoutes(t *testing.T) {
	f := newFake()
	h := start(t, f)
	st := wantOK[StateResponse](t, h.post("/api/updates/u1/postpone", PostponeRequest{Revision: 1, Note: "later"}))
	if a := f.argsOf("PostponeUpdate"); len(a) != 2 || a[0] != "u1" || a[1] != "later" || st.Revision != 2 {
		t.Errorf("PostponeUpdate got %v at %d", a, st.Revision)
	}
	wantError(t, h.post("/api/updates/u1/postpone", PostponeRequest{Revision: 1}), http.StatusConflict, CodeStale)

	fin := h.finished(h.startJob("/api/jobs/check-updates", CheckUpdatesRequest{Revision: 2, Sources: []string{refOf("src-a")}, Resume: true}))
	if fin.Kind != KindUpdates || f.argsOf("ResumeUpdate")[0] != "src-a" || f.called("CheckUpdates") != 0 || h.rev() != 3 {
		t.Errorf("resume %+v", fin)
	}
	wantError(t, h.post("/api/jobs/check-updates", CheckUpdatesRequest{Revision: 3, Resume: true}), http.StatusBadRequest, CodeBadRequest)
}

// Staging a revision is a cancellable check that names it by ID; the page
// cannot send a commit of its own.
func TestStageRevisionJob(t *testing.T) {
	f := newFake()
	f.UpdateViews = []app.UpdateView{fullUpdate()}
	h := start(t, f)
	fin := h.finished(h.startJob("/api/jobs/stage-revision", StageRevisionRequest{Revision: 1, Source: refOf("src-a"), ID: "h3.from"}))
	if fin.Kind != KindUpdates || fin.Error != nil || len(fin.Updates.Updates) != 1 || h.rev() != 2 {
		t.Errorf("finished %+v at %d", fin, h.rev())
	}
	if a := f.argsOf("StageRevision"); a[0] != "src-a" || a[1] != "h3.from" {
		t.Errorf("StageRevision got %v", a)
	}
	wantError(t, h.post("/api/jobs/stage-revision", StageRevisionRequest{Revision: 2, Source: refOf("src-a")}), http.StatusBadRequest, CodeBadRequest)
	f.fails("StageRevision", app.ErrUnknownRevision)
	fin = h.finished(h.startJob("/api/jobs/stage-revision", StageRevisionRequest{Revision: 2, Source: refOf("src-a"), ID: "x"}))
	if fin.Error == nil || fin.Error.Code != CodeUnknownID {
		t.Errorf("finished %+v", fin)
	}
}
