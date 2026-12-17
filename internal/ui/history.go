package ui

import (
	"context"
	"net/http"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
)

// getHistory answers one source's recorded changes. It reads the history
// file anew, so a change made by the CLI meanwhile shows.
func (s *Server) getHistory(r *http.Request) (any, error) {
	source, err := refParam(r, "source")
	if err != nil {
		return nil, err
	}
	if source == "" {
		return nil, badRequest("query parameter source: want a source")
	}
	return s.call(nil, nil, func(revision int64) (any, error) {
		views, err := s.f.History(source)
		if err != nil {
			return nil, err
		}
		v := app.HistoryView{Source: source}
		if len(views) > 0 {
			v = views[0]
		}
		return historyResponse(revision, v), nil
	})
}

// postStageRevision starts staging a revision the history names. It is a
// check of one source: it writes nothing to the config, and its result is
// a staged update like any other.
func (s *Server) postStageRevision(r *http.Request) (any, error) {
	var req StageRevisionRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	source, err := refField("source", req.Source)
	if err != nil {
		return nil, err
	}
	if source == "" || req.ID == "" {
		return nil, badRequest("want a source and a revision id")
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		if err := s.unsaved(); err != nil {
			return jobSpec{}, err
		}
		return jobSpec{kind: KindUpdates, cancellable: true, bumps: true,
			run: func(ctx context.Context, fin *Finished, progress func(string)) error {
				view, err := s.f.StageRevision(ctx, source, req.ID, progress)
				if err != nil {
					return err
				}
				fin.Updates = &UpdatesResult{Updates: []Update{updateOf(view)}}
				return nil
			}}, nil
	})
}

// postPostponeUpdate puts off a staged update. It approves nothing and
// moves no pin, so unlike a mark it needs no terminal.
func (s *Server) postPostponeUpdate(r *http.Request) (any, error) {
	var req PostponeRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	return s.call(&req.Revision, func() error { return s.f.PostponeUpdate(id, req.Note) }, s.state)
}

func historyResponse(revision int64, v app.HistoryView) HistoryResponse {
	return HistoryResponse{
		Revision:   revision,
		Source:     newRef(v.Source),
		Entries:    each(v.Entries, historyEntryOf),
		Revisions:  each(v.Revisions, revisionOf),
		Untracked:  v.Untracked,
		Unreadable: v.Unreadable,
		Problem:    text(v.Problem),
	}
}

func revisionOf(r app.RevisionView) Revision {
	return Revision{ID: line(r.ID), Pins: each(r.Pins, pinOf), Since: stamp(r.Since), Until: stamp(r.Until), Note: text(r.Note), Current: r.Current}
}

// stamp is a time as the API writes it, empty when there is none.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return line(t.UTC().Format(time.RFC3339))
}

func historyEntryOf(e app.HistoryEntry) HistoryEntry {
	return HistoryEntry{
		ID: line(e.ID), At: stamp(e.At),
		Kind: line(e.Kind), Outcome: line(e.Outcome), GitRef: line(e.Ref), GitRefFrom: line(e.RefFrom),
		From: each(e.From, pinOf), To: each(e.To, pinOf), Proposed: each(e.Proposed, pinOf),
		Components: each(e.Components, func(c app.HistoryComponent) HistoryComponent {
			return HistoryComponent{ID: line(c.ID), Change: line(string(c.Change)), Approved: c.Approved}
		}),
		Note: text(e.Note), Error: text(e.Error),
	}
}

func postponementOf(p app.PostponementView) Postponement {
	return Postponement{
		ID: line(p.ID), Source: newRef(p.Source), At: stamp(p.At),
		GitRef: line(p.Ref), Pins: each(p.Pins, pinOf), Note: text(p.Note),
	}
}
