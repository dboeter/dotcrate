package ui

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

// A check for updates is a cancellable job of kind "updates": it passes
// the decoded source names, answers the checked updates in its result,
// raises the revision, and keeps an open browse result.
func TestCheckUpdatesJob(t *testing.T) {
	f := newFake()
	f.UpdateViews = []app.UpdateView{fullUpdate()}
	f.browsed = app.BrowseView{URL: "https://example.com/a", Ref: "main", Commit: "aaaa", Name: "a"}
	h := start(t, f)
	b := h.finished(h.startJob("/api/jobs/browse", BrowseRequest{Revision: 1, URL: "https://example.com/a"}))

	rev := h.rev()
	fin := h.finished(h.startJob("/api/jobs/check-updates", CheckUpdatesRequest{Revision: rev, Sources: []string{refOf("src-a")}}))
	if fin.Kind != KindUpdates || fin.Error != nil || fin.Updates == nil || len(fin.Updates.Updates) != 1 || fin.Updates.Updates[0].ID != "u1" {
		t.Fatalf("finished %+v", fin)
	}
	if got := f.argsOf("CheckUpdates"); len(got) != 1 || !slices.Equal(got[0].([]string), []string{"src-a"}) {
		t.Errorf("CheckUpdates got %v", got)
	}
	if h.rev() != rev+1 || fin.Revision != rev+1 {
		t.Errorf("revision %d (finished %d), want %d", h.rev(), fin.Revision, rev+1)
	}
	wantOK[PlanAddResponse](t, h.post("/api/browse/"+b.Browse.ID+"/plan", PlanAddRequest{Revision: h.rev(), Name: "a"}))

	// the state carries the updates and the plan digest
	st := wantOK[StateResponse](t, h.get("/api/state"))
	if len(st.State.Updates) != 1 || st.State.Updates[0].Source.Label != "src-a" {
		t.Errorf("state updates %+v", st.State.Updates)
	}
	// every declared source when none is named
	h.finished(h.startJob("/api/jobs/check-updates", CheckUpdatesRequest{Revision: h.rev()}))
	if got := f.argsOf("CheckUpdates"); len(got[0].([]string)) != 0 {
		t.Errorf("CheckUpdates without sources got %v", got)
	}
	wantError(t, h.post("/api/jobs/check-updates", CheckUpdatesRequest{Revision: h.rev(), Sources: []string{"!"}}), http.StatusBadRequest, CodeBadRequest)
}

// The review of an update's component is a short call that passes the
// update ID, the decoded key and the type, and does not raise the
// revision; a mark needs a terminal as an approval does.
func TestUpdateReviewAndMarkRoutes(t *testing.T) {
	f := newFake()
	f.reviews = []app.VetView{fullUpdateReview()}
	h := startWith(t, f, Options{Approval: true})
	r := wantOK[UpdateReviewResponse](t, h.post("/api/updates/u1/review", UpdateReviewRequest{Revision: 1, Key: refOf("src-a/x"), Type: "skills"}))
	if r.Review.ID != "r2" || r.Review.Update != "u1" || len(r.Review.Current) != 1 || r.Revision != 1 || h.rev() != 1 {
		t.Fatalf("review %+v at %d", r, h.rev())
	}
	if got := f.argsOf("ReviewUpdate"); len(got) != 3 || got[0] != "u1" || got[1] != "src-a/x" || got[2] != app.Skills {
		t.Errorf("ReviewUpdate got %v", got)
	}
	st := wantOK[StateResponse](t, h.post("/api/reviews/r2/mark-reviewed", RevisionRequest{Revision: 1}))
	if got := f.argsOf("MarkReviewed"); len(got) != 1 || got[0] != "r2" || st.Revision != 2 {
		t.Errorf("MarkReviewed got %v at %d", got, st.Revision)
	}
	wantOK[StateResponse](t, h.post("/api/updates/u1/discard", RevisionRequest{Revision: 2}))
	if got := f.argsOf("DiscardUpdate"); len(got) != 1 || got[0] != "u1" {
		t.Errorf("DiscardUpdate got %v", got)
	}

	for _, tc := range []struct {
		method string
		err    error
		status int
		code   string
	}{
		{"ReviewUpdate", app.ErrUnknownUpdate, http.StatusNotFound, CodeUnknownID},
		{"ReviewUpdate", app.ErrStaleUpdate, http.StatusConflict, CodeStaleUpdate},
		{"MarkReviewed", app.ErrUnknownReview, http.StatusNotFound, CodeUnknownID},
		{"MarkReviewed", app.ErrDigestChanged, http.StatusConflict, CodeDigestChanged},
		{"DiscardUpdate", app.ErrUnknownUpdate, http.StatusNotFound, CodeUnknownID},
	} {
		t.Run(tc.method+"/"+tc.code, func(t *testing.T) {
			f := newFake()
			f.fails(tc.method, fmt.Errorf("x: %w", tc.err))
			h := startWith(t, f, Options{Approval: true})
			switch tc.method {
			case "ReviewUpdate":
				wantError(t, h.post("/api/updates/u1/review", UpdateReviewRequest{Revision: 1, Key: refOf("k"), Type: "skills"}), tc.status, tc.code)
			case "MarkReviewed":
				wantError(t, h.post("/api/reviews/r1/mark-reviewed", RevisionRequest{Revision: 1}), tc.status, tc.code)
			case "DiscardUpdate":
				wantError(t, h.post("/api/updates/u1/discard", RevisionRequest{Revision: 1}), tc.status, tc.code)
			}
		})
	}
}

// A review that finds the source or the staged files changed drops the
// consent the state shows, so the revision rises and the page loads the
// state again. Any other refusal leaves the revision.
func TestStaleUpdateReviewRaisesTheRevision(t *testing.T) {
	for err, want := range map[error]int64{app.ErrStaleUpdate: 2, app.ErrUnknownUpdate: 1} {
		f := newFake()
		f.fails("ReviewUpdate", fmt.Errorf("x: %w", err))
		h := startWith(t, f, Options{Approval: true})
		a := h.post("/api/updates/u1/review", UpdateReviewRequest{Revision: 1, Key: refOf("k"), Type: "skills"})
		if got := decode[ErrorResponse](t, a).Revision; got != want || h.rev() != want {
			t.Errorf("%v: answer at revision %d, server at %d, want %d", err, got, h.rev(), want)
		}
	}
}

func TestMarkReviewedOffATerminalIsRefused(t *testing.T) {
	f := newFake()
	h := start(t, f)
	wantError(t, h.post("/api/reviews/r2/mark-reviewed", RevisionRequest{Revision: 1}), http.StatusForbidden, CodeApprovalOff)
	if f.called("MarkReviewed") != 0 || h.rev() != 1 {
		t.Errorf("MarkReviewed ran %d times at revision %d", f.called("MarkReviewed"), h.rev())
	}
}

// Apply refuses an unknown, stale or blocked update before a job exists,
// and otherwise runs as a run job with the verb apply-update.
func TestApplyUpdateJob(t *testing.T) {
	ready := app.UpdateView{ID: "u2", Source: "src-d", Result: app.UpdateAvailable, Blockers: []string{}}
	stale := fullUpdate()
	stale.ID = "u3"
	blocked := fullUpdate()
	blocked.Stale = false
	f := newFake()
	f.UpdateViews = []app.UpdateView{ready, stale, blocked}
	h := start(t, f)

	wantError(t, h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: 1, Update: "nope"}), http.StatusNotFound, CodeUnknownID)
	wantError(t, h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: 1, Update: "u3"}), http.StatusConflict, CodeStaleUpdate)
	e := wantError(t, h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: 1, Update: "u1"}), http.StatusConflict, CodeUpdateBlocked)
	if want := "needs review"; !strings.Contains(e.Message, want) {
		t.Errorf("blocked message %q lacks %q", e.Message, want)
	}
	wantError(t, h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: 1}), http.StatusBadRequest, CodeBadRequest)
	if f.called("ApplyUpdate") != 0 {
		t.Fatal("a refused apply reached the facade")
	}

	fin := h.finished(h.startJob("/api/jobs/apply-update", ApplyUpdateRequest{Revision: 1, Update: "u2"}))
	if fin.Kind != KindRun || fin.Report == nil || fin.Report.Verb != VerbApplyUpdate || fin.Error != nil {
		t.Fatalf("finished %+v", fin)
	}
	if got := f.argsOf("ApplyUpdate"); len(got) != 1 || got[0] != "u2" {
		t.Errorf("ApplyUpdate got %v", got)
	}
	// a refusal the facade finds under its lock keeps its code
	f.fails("ApplyUpdate", fmt.Errorf("x: %w", app.ErrStaleUpdate))
	fin = h.finished(h.startJob("/api/jobs/apply-update", ApplyUpdateRequest{Revision: h.rev(), Update: "u2"}))
	if fin.Error == nil || fin.Error.Code != CodeStaleUpdate || fin.Report == nil {
		t.Fatalf("finished %+v", fin)
	}
}

// An install with a plan digest goes through RunInstall, and a changed
// plan finishes with plan_changed; only install takes a digest.
func TestInstallWithPlanDigest(t *testing.T) {
	f := newFake()
	h := start(t, f)
	fin := h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: 1, Verb: "install", PlanDigest: "sha256:aa"}))
	if fin.Error != nil || f.called("RunInstall") != 1 || f.called("RunProgress") != 0 {
		t.Fatalf("finished %+v; RunInstall %d, RunProgress %d", fin, f.called("RunInstall"), f.called("RunProgress"))
	}
	if got := f.argsOf("RunInstall"); got[0] != "sha256:aa" {
		t.Errorf("RunInstall got %v", got)
	}
	f.fails("RunInstall", app.ErrPlanChanged)
	fin = h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "install", PlanDigest: "sha256:aa"}))
	if fin.Error == nil || fin.Error.Code != CodePlanChanged {
		t.Fatalf("finished %+v", fin)
	}
	wantError(t, h.post("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "update", PlanDigest: "sha256:aa"}), http.StatusBadRequest, CodeBadRequest)
	// without a digest install keeps its old path
	h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "install"}))
	if f.called("RunProgress") != 1 {
		t.Errorf("RunProgress ran %d times", f.called("RunProgress"))
	}
}

// Stopping the server closes the session once every call returned, so
// the staged updates' files go.
func TestStopClosesTheSession(t *testing.T) {
	f := newFake()
	h := start(t, f)
	h.stop()
	if f.called("Close") != 1 {
		t.Errorf("Close ran %d times, want 1", f.called("Close"))
	}
}
