package ui

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

// An approval sends only the review's ID and the revision (gui.md, One session). It
// answers the new state at a higher revision, because the facade
// recomputes the findings.
func TestApproveRoute(t *testing.T) {
	f := newFake()
	h := startWith(t, f, Options{Approval: true})
	st := wantOK[StateResponse](t, h.post("/api/reviews/r7/approve", RevisionRequest{Revision: 1}))
	if got := f.argsOf("Approve"); len(got) != 1 || got[0] != "r7" {
		t.Errorf("Approve got %v, want the ID r7", got)
	}
	if st.Revision != 2 || h.rev() != 2 {
		t.Errorf("answer at revision %d, server at %d; want 2", st.Revision, h.rev())
	}
	// a page that shows an older session approves nothing
	wantError(t, h.post("/api/reviews/r8/approve", RevisionRequest{Revision: 1}), http.StatusConflict, CodeStale)
	if f.called("Approve") != 1 {
		t.Errorf("Approve ran %d times, want 1", f.called("Approve"))
	}
}

// Off a terminal the server never approves: the facade is not called
// and the session does not change.
func TestApproveOffATerminalIsRefused(t *testing.T) {
	f := newFake()
	h := start(t, f)
	e := wantError(t, h.post("/api/reviews/r7/approve", RevisionRequest{Revision: 1}), http.StatusForbidden, CodeApprovalOff)
	if e.Revision != 1 || h.rev() != 1 || f.called("Approve") != 0 {
		t.Errorf("revision %d (server %d), Approve ran %d times; want 1, 1, 0", e.Revision, h.rev(), f.called("Approve"))
	}
}

// An ID Vet did not issue, or one already used, is unknown_id; files
// changed since Vet showed them are digest_changed.
func TestApproveRefusals(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{app.ErrUnknownReview, http.StatusNotFound, CodeUnknownID},
		{app.ErrDigestChanged, http.StatusConflict, CodeDigestChanged},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f := newFake()
			f.fails("Approve", fmt.Errorf("review r7: %w", tc.err))
			h := startWith(t, f, Options{Approval: true})
			wantError(t, h.post("/api/reviews/r7/approve", RevisionRequest{Revision: 1}), tc.status, tc.code)
		})
	}
}
