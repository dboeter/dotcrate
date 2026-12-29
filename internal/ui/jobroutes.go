package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/dboeter/dotcrate/internal/app"
)

// jobSpec is what a job start's checks decide: what the job is, and
// the facade call it makes. run fills the result into fin and returns
// the call's error; a failed run or add still fills its report. It can
// send progress lines, each of which becomes a "progress" event.
type jobSpec struct {
	kind, verb  string
	cancellable bool
	rereads     bool
	// bumps marks a call that changes the session without re-reading
	// the repository (a check for updates): the revision rises, and an
	// open browse result stays.
	bumps bool
	run   func(ctx context.Context, fin *Finished, progress func(line string)) error
}

// startJob reserves the job slot, takes the session mutex once no short
// call holds it, and runs check under it. A failed check frees both and
// returns its error at once. Otherwise the job's goroutine takes both
// over, and the answer is 202 with the job's ID.
func (s *Server) startJob(rev int64, check func() (jobSpec, error)) (any, error) {
	if refused := s.jobs.reserve(); refused != nil {
		return nil, refused
	}
	// Both releases are deferred until the goroutine owns them, so a
	// panic in the checks cannot leave the server busy.
	handed := false
	defer func() {
		if !handed {
			s.jobs.unreserve()
		}
	}()
	s.mu.Lock()
	defer func() {
		if !handed {
			s.mu.Unlock()
		}
	}()
	if rev != s.revision.Load() {
		return nil, errStale
	}
	spec, err := check()
	if err != nil {
		return nil, err
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(s.ctx)
	j := &job{id: id, kind: spec.kind, verb: spec.verb, cancellable: spec.cancellable, rereads: spec.rereads, cancel: cancel}
	started, err := json.Marshal(j.info())
	if err != nil {
		cancel()
		return nil, err
	}
	if s.jobs.start(j, started) {
		// no "keeps running": a second Ctrl-C may have begun the stop
		s.say("%s cannot stop early and runs to its end", j.describe())
	}
	handed = true
	go s.runJob(ctx, j, spec)
	return JobStarted{Revision: s.revision.Load(), JobID: line(id)}, nil
}

// runJob makes the job's facade call. It owns the session mutex and
// gives it back before the job is marked finished.
func (s *Server) runJob(ctx context.Context, j *job, spec jobSpec) {
	fin := Finished{Kind: j.kind}
	// progress runs on this goroutine and must not block the facade:
	// publishing hands the event to streams that have room and drops
	// the rest, which reconnect and replay it.
	progress := func(l string) {
		if data, err := json.Marshal(Progress{Line: line(l)}); err == nil {
			s.jobs.progress(j, data)
		}
	}
	func() {
		defer s.mu.Unlock()
		defer func() {
			if rec := recover(); rec != nil {
				fin = Finished{Kind: j.kind, Error: jobError(CodeInternal, fmt.Sprintf("internal error: %v", rec))}
			}
			fin.Revision = s.revision.Load()
		}()
		if spec.bumps {
			defer s.changed()
		}
		if j.rereads {
			// A run or an add re-reads the repository, also when it
			// fails: the revision rises and the browse result expires.
			defer func() {
				s.dropBrowse()
				s.changed()
			}()
		}
		if err := spec.run(ctx, &fin, progress); err != nil {
			fin.Error = s.failure(j, err)
		}
	}()
	j.cancel()
	data, err := json.Marshal(fin)
	if err != nil {
		data, _ = json.Marshal(Finished{
			Kind: j.kind, Revision: fin.Revision,
			Error: jobError(CodeInternal, "encode the job's result: "+err.Error()),
		})
	}
	s.jobs.finish(j, data)
}

// failure says why a job failed. A job that was told to stop failed
// because of that, whatever its error says: Ctrl-C can reach a vendir
// or git child before the context does, and then the error is the
// child's, not a context error.
func (s *Server) failure(j *job, err error) *JobError {
	code := asAPIError(err).code
	if s.jobs.wasCanceled(j) || interruptedChild(err) {
		code = CodeCanceled
	}
	return jobError(code, errorText(err))
}

// unsaved refuses a job that needs the saved config while edits are
// staged, as the facade would, before the job starts.
func (s *Server) unsaved() error {
	if len(s.f.Dirty()) > 0 {
		return app.ErrUnsaved
	}
	return nil
}

// verbs maps each verb a run job takes to whether a cancel can stop it
// early (facade.md, RunProgress).
var verbs = map[string]bool{
	"update": true, "install": true, // install stops during its fetch or before it applies
	"check": false, "uninstall": false,
}

func (s *Server) postRun(r *http.Request) (any, error) {
	var req RunRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	cancellable, ok := verbs[req.Verb]
	if !ok {
		return nil, badRequest("verb: want update, check, install or uninstall")
	}
	run := func(ctx context.Context, progress func(string)) (app.Report, error) {
		return s.f.RunProgress(ctx, req.Verb, progress)
	}
	if req.PlanDigest != "" {
		if req.Verb != "install" {
			return nil, badRequest("planDigest: only install takes one")
		}
		run = func(ctx context.Context, progress func(string)) (app.Report, error) {
			return s.f.RunInstall(ctx, req.PlanDigest, progress)
		}
	}
	if req.Source != "" {
		if req.Verb != "update" {
			return nil, badRequest("source: only update takes one")
		}
		source, err := refField("source", req.Source)
		if err != nil {
			return nil, err
		}
		run = func(ctx context.Context, progress func(string)) (app.Report, error) {
			return s.f.UpdateSource(ctx, source, progress)
		}
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		if err := s.unsaved(); err != nil {
			return jobSpec{}, err
		}
		return jobSpec{kind: KindRun, verb: req.Verb, cancellable: cancellable, rereads: true,
			run: func(ctx context.Context, fin *Finished, progress func(string)) error {
				rep, err := run(ctx, progress)
				report := reportOf(rep)
				fin.Report = &report
				return err
			}}, nil
	})
}

func (s *Server) postBrowse(r *http.Request) (any, error) {
	var req BrowseRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	var browse func(ctx context.Context) (app.BrowseView, error)
	switch {
	case req.URL != "" && req.Source == "":
		browse = func(ctx context.Context) (app.BrowseView, error) { return s.f.Browse(ctx, req.URL, req.GitRef) }
	case req.Source != "" && req.URL == "" && req.GitRef == "":
		source, err := refField("source", req.Source)
		if err != nil {
			return nil, err
		}
		browse = func(ctx context.Context) (app.BrowseView, error) { return s.f.BrowseSource(ctx, source) }
	default:
		return nil, badRequest("want url (and gitRef), or source")
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		if err := s.unsaved(); err != nil {
			return jobSpec{}, err
		}
		// The kept result expires when the next browse starts.
		s.dropBrowse()
		return jobSpec{kind: KindBrowse, cancellable: true,
			run: func(ctx context.Context, fin *Finished, _ func(string)) error {
				view, err := browse(ctx)
				if err != nil {
					return err
				}
				id, err := newID()
				if err != nil {
					return err
				}
				s.browse = &browseResult{id: id, view: view}
				result := browseOf(id, view)
				fin.Browse = &result
				return nil
			}}, nil
	})
}

func (s *Server) postAdd(r *http.Request) (any, error) {
	var req AddRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	paths, err := refFields("paths", req.Paths)
	if err != nil {
		return nil, err
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		if err := s.unsaved(); err != nil {
			return jobSpec{}, err
		}
		if s.browse == nil || s.browse.id != req.Browse {
			return jobSpec{}, unknownID("browse result: browse again")
		}
		view := s.browse.view
		// Add runs PlanAdd again inside; here it refuses a bad pick
		// before a job exists.
		if _, err := s.f.PlanAdd(view, req.Name, paths); err != nil {
			return jobSpec{}, err
		}
		return jobSpec{kind: KindAdd, cancellable: true, rereads: true,
			run: func(ctx context.Context, fin *Finished, _ func(string)) error {
				rep, err := s.f.Add(ctx, view, req.Name, paths)
				report := reportOf(rep)
				fin.Report = &report
				return err
			}}, nil
	})
}

func (s *Server) postVet(r *http.Request) (any, error) {
	var req VetRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	key := ""
	if req.Key != "" {
		var err error
		if key, err = refField("key", req.Key); err != nil {
			return nil, err
		}
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		// Vet takes no context, so a cancel cannot stop it.
		return jobSpec{kind: KindVet,
			run: func(_ context.Context, fin *Finished, _ func(string)) error {
				views, err := s.f.Vet(key)
				if err != nil {
					return err
				}
				result := vetResult(views)
				fin.Vet = &result
				return nil
			}}, nil
	})
}

// postCheckUpdates starts a check for updates of the named sources, or
// of every declared source. It writes nothing to the config; the
// revision rises because the session's updates change.
func (s *Server) postCheckUpdates(r *http.Request) (any, error) {
	var req CheckUpdatesRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	sources, err := refFields("sources", req.Sources)
	if err != nil {
		return nil, err
	}
	check := func(ctx context.Context, progress func(string)) ([]app.UpdateView, error) {
		return s.f.CheckUpdates(ctx, sources, progress)
	}
	if req.Resume {
		if len(sources) != 1 {
			return nil, badRequest("resume: want the one source to resume")
		}
		check = func(ctx context.Context, progress func(string)) ([]app.UpdateView, error) {
			return s.f.ResumeUpdate(ctx, sources[0], progress)
		}
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		if err := s.unsaved(); err != nil {
			return jobSpec{}, err
		}
		return jobSpec{kind: KindUpdates, cancellable: true, bumps: true,
			run: func(ctx context.Context, fin *Finished, progress func(string)) error {
				views, err := check(ctx, progress)
				fin.Updates = &UpdatesResult{Updates: each(views, updateOf)}
				return err
			}}, nil
	})
}

// postApplyUpdate starts the apply of a staged update. Its checks refuse
// an unknown, stale or blocked update before a job exists, from the
// state the session shows; the facade checks again under the lock.
func (s *Server) postApplyUpdate(r *http.Request) (any, error) {
	var req ApplyUpdateRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	if req.Update == "" {
		return nil, badRequest("update: want an update id")
	}
	return s.startJob(req.Revision, func() (jobSpec, error) {
		if err := s.unsaved(); err != nil {
			return jobSpec{}, err
		}
		if err := s.f.CanApplyUpdate(req.Update); err != nil {
			return jobSpec{}, err
		}
		return jobSpec{kind: KindRun, verb: VerbApplyUpdate, cancellable: true, rereads: true,
			run: func(ctx context.Context, fin *Finished, progress func(string)) error {
				rep, err := s.f.ApplyUpdate(ctx, req.Update, req.Note, progress)
				report := reportOf(rep)
				fin.Report = &report
				return err
			}}, nil
	})
}

// The routes below read only the job table. They never wait for the
// session mutex, so they answer while a job runs.

func (s *Server) getCurrentJob(r *http.Request) (any, error) {
	current, last := s.jobs.current()
	return JobsResponse{Revision: s.revision.Load(), Current: current, Last: last}, nil
}

func (s *Server) postCancel(r *http.Request) (any, error) {
	var req CancelRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	if !s.jobs.cancelJob(r.PathValue("id")) {
		return nil, unknownID("job")
	}
	return Ack{Revision: s.revision.Load()}, nil
}

// streamEvents sends a job's events as a text/event-stream: first the
// ones after Last-Event-ID (all of them without one), then the live
// ones. It ends after "finished". When the reader falls behind, the
// stream ends early, and the reader connects again with the last ID it
// got.
func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	after := 0
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		n, err := strconv.Atoi(last)
		if err != nil || n < 0 {
			s.writeError(w, badRequest("Last-Event-ID: want an event number"))
			return
		}
		after = n
	}
	backlog, sub, j := s.jobs.subscribe(r.PathValue("id"), after)
	if j == nil {
		s.writeError(w, unknownID("job"))
		return
	}
	if sub != nil {
		defer s.jobs.unsubscribe(j, sub)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flush := http.NewResponseController(w).Flush
	send := func(ev event) bool {
		_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.id, ev.name, ev.data)
		return err == nil && flush() == nil
	}
	for _, ev := range backlog {
		if !send(ev) {
			return
		}
	}
	if sub == nil {
		return
	}
	// Without a first flush an empty backlog would leave the reader
	// waiting for the response headers.
	_ = flush()
	for {
		select {
		case ev, ok := <-sub.ch:
			if !ok || !send(ev) {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}
