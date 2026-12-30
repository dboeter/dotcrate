package ui

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/dboeter/dotcrate/internal/app"
)

// The short calls: reads, staged edits, and the writes that are quick.
// Each one decodes and checks its request before it asks for the
// session, so a bad request never waits and never changes anything.

// refParam reads a query parameter that holds a ref.
func refParam(r *http.Request, name string) (string, error) {
	if !r.URL.Query().Has(name) {
		return "", badRequest("missing query parameter " + name)
	}
	raw, err := decodeRef(r.URL.Query().Get(name))
	if err != nil {
		return "", badRequest("query parameter " + name + ": " + err.Error())
	}
	return raw, nil
}

// refField decodes a body field that holds a ref.
func refField(name, ref string) (string, error) {
	raw, err := decodeRef(ref)
	if err != nil {
		return "", badRequest(name + ": " + err.Error())
	}
	return raw, nil
}

// refFields decodes a list of refs.
func refFields(name string, refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		raw, err := refField(name, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

// namesOf reads the names of a list edit: each item is the ref of a
// name the server sent, or text the user typed. A null list stays nil,
// which SetList reads as "drop the key".
func namesOf(items []NameItem) ([]string, error) {
	if items == nil {
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		switch {
		case it.Ref != nil && it.Text == nil:
			raw, err := refField("names", *it.Ref)
			if err != nil {
				return nil, err
			}
			out = append(out, raw)
		case it.Text != nil && it.Ref == nil:
			out = append(out, *it.Text)
		default:
			return nil, badRequest("names: each item holds either ref or text")
		}
	}
	return out, nil
}

func (s *Server) getState(r *http.Request) (any, error) {
	return s.call(nil, nil, s.state)
}

// editAndSave applies a manifest edit and saves it immediately so
// dotcrate-ui has one apply step (install). If a previously valid config
// would stop composing (out.PlanErr != "") or if Save fails (for
// instance on ErrLocked or ErrChangedOnDisk), Revert restores the clean
// in-memory state without touching the lock or disk, so the session is
// never left stuck dirty and a valid manifest on disk is not broken.
// dropBrowse is true only for edits that change sources.yml, so toggling
// components in install.yml keeps an open browse result alive.
func (s *Server) editAndSave(dropBrowse bool, fn func() (app.Outcome, error)) func() error {
	return func() error {
		wasBroken := s.f.PlanError() != ""
		out, err := fn()
		if err != nil {
			return err
		}
		if !wasBroken && out.PlanErr != "" {
			s.f.Revert()
			return errors.New(line(out.PlanErr))
		}
		if err := s.f.Save(); err != nil {
			s.f.Revert()
			return err
		}
		if dropBrowse {
			s.dropBrowse()
		}
		return nil
	}
}

func (s *Server) postToggle(r *http.Request) (any, error) {
	var req ToggleRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	installed, err := refField("installed", req.Installed)
	if err != nil {
		return nil, err
	}
	if req.OwnList && app.ComponentType(req.Type) != app.Skills {
		return nil, badRequest("ownList: presets hold skills only")
	}
	return s.call(&req.Revision, s.editAndSave(false, func() (app.Outcome, error) {
		if req.OwnList {
			return s.f.ToggleOwn(req.Runtime, installed, req.On)
		}
		return s.f.Toggle(req.Runtime, app.ComponentType(req.Type), installed, req.On)
	}), s.state)
}

func (s *Server) postExclude(r *http.Request) (any, error) {
	return s.postNames(r, s.f.SetExclude)
}

func (s *Server) postList(r *http.Request) (any, error) {
	return s.postNames(r, s.f.SetList)
}

func (s *Server) postNames(r *http.Request, set func(string, app.ComponentType, []string) (app.Outcome, error)) (any, error) {
	var req ListRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	names, err := namesOf(req.Names)
	if err != nil {
		return nil, err
	}
	return s.call(&req.Revision, s.editAndSave(false, func() (app.Outcome, error) {
		return set(req.Runtime, app.ComponentType(req.Type), names)
	}), s.state)
}

func (s *Server) postPreset(r *http.Request) (any, error) {
	var req PresetRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	return s.call(&req.Revision, s.editAndSave(false, func() (app.Outcome, error) {
		return s.f.UsePreset(req.Runtime, req.Preset)
	}), s.state)
}

func (s *Server) postPresetToggle(r *http.Request) (any, error) {
	var req PresetToggleRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	installed, err := refField("installed", req.Installed)
	if err != nil {
		return nil, err
	}
	return s.call(&req.Revision, s.editAndSave(false, func() (app.Outcome, error) {
		return s.f.TogglePreset(req.Preset, installed, req.On)
	}), s.state)
}

func (s *Server) postOverride(r *http.Request) (any, error) {
	var req OverrideRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	key, err := refField("key", req.Key)
	if err != nil {
		return nil, err
	}
	return s.call(&req.Revision, s.editAndSave(false, func() (app.Outcome, error) {
		return s.f.SetOverride(key, req.Installed)
	}), s.state)
}

// postTags replaces a component's tags. They are not part of a manifest,
// so nothing is staged or saved with it.
func (s *Server) postTags(r *http.Request) (any, error) {
	var req TagsRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	if req.Tags == nil {
		return nil, badRequest("want tags; an empty list removes them")
	}
	id, err := refField("id", req.ID)
	if err != nil {
		return nil, err
	}
	return s.call(&req.Revision, func() error { return s.f.SetTags(id, req.Tags) }, s.state)
}

func (s *Server) postRef(r *http.Request) (any, error) {
	var req RefRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	source, err := refField("source", req.Source)
	if err != nil {
		return nil, err
	}
	return s.call(&req.Revision, s.editAndSave(true, func() (app.Outcome, error) {
		return app.Outcome{}, s.f.SetRef(source, req.GitRef)
	}), s.state)
}

func (s *Server) getPending(r *http.Request) (any, error) {
	return s.call(nil, nil, func(revision int64) (any, error) {
		files, err := s.f.Pending()
		if err != nil {
			return nil, err
		}
		return pendingResponse(revision, files), nil
	})
}

// reread wraps a call after which the session has read the repository
// again: the kept browse result may then name what is vendored wrongly,
// so it expires (gui.md, One session).
func (s *Server) reread(fn func() error) func() error {
	return func() error {
		s.dropBrowse()
		return fn()
	}
}

// dropBrowse expires the kept browse result, and with it the finished
// browse job, so a page that loads later does not replay a result the
// server no longer keeps. Callers hold the session mutex.
func (s *Server) dropBrowse() {
	s.browse = nil
	s.jobs.forget(KindBrowse)
}

func (s *Server) postSave(r *http.Request) (any, error)    { return s.postRevision(r, s.f.Save) }
func (s *Server) postDiscard(r *http.Request) (any, error) { return s.postRevision(r, s.f.Discard) }
func (s *Server) postRefresh(r *http.Request) (any, error) { return s.postRevision(r, s.f.Refresh) }

func (s *Server) postRevision(r *http.Request, fn func() error) (any, error) {
	var req RevisionRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	return s.call(&req.Revision, s.reread(fn), s.state)
}

func (s *Server) getFile(r *http.Request) (any, error) {
	path, err := refParam(r, "path")
	if err != nil {
		return nil, err
	}
	return s.call(nil, nil, func(revision int64) (any, error) {
		content, err := s.f.File(path)
		if err != nil {
			return nil, err
		}
		return fileResponse(revision, content), nil
	})
}

func (s *Server) getDiff(r *http.Request) (any, error) {
	dest, err := refParam(r, "dest")
	if err != nil {
		return nil, err
	}
	return s.diff(func() (app.DiffView, error) { return s.f.Diff(dest) })
}

func (s *Server) getBackupDiff(r *http.Request) (any, error) {
	dest, err := refParam(r, "dest")
	if err != nil {
		return nil, err
	}
	gen, err := refParam(r, "gen")
	if err != nil {
		return nil, err
	}
	return s.diff(func() (app.DiffView, error) { return s.f.BackupDiff(dest, gen) })
}

// getUpstreamDiff answers a source's whole snapshot diff, or with file
// the one entry for that file: UpstreamDiff has no file parameter, so
// the server picks the entry. A file the diff does not list is
// unchanged, and the answer has no files.
func (s *Server) getUpstreamDiff(r *http.Request) (any, error) {
	source, err := refParam(r, "source")
	if err != nil {
		return nil, err
	}
	file, one := "", r.URL.Query().Has("file")
	if one {
		if file, err = refParam(r, "file"); err != nil {
			return nil, err
		}
	}
	return s.diff(func() (app.DiffView, error) {
		d, err := s.f.UpstreamDiff(source)
		if err != nil || !one {
			return d, err
		}
		var files []app.FileDiff
		for _, f := range d.Files {
			if filepath.ToSlash(f.Path) == filepath.ToSlash(file) {
				files = append(files, f)
			}
		}
		d.Files = files
		return d, nil
	})
}

func (s *Server) diff(read func() (app.DiffView, error)) (any, error) {
	return s.call(nil, nil, func(revision int64) (any, error) {
		d, err := read()
		if err != nil {
			return nil, err
		}
		return diffOf(revision, d), nil
	})
}

func (s *Server) getBackups(r *http.Request) (any, error) {
	dest, err := refParam(r, "dest")
	if err != nil {
		return nil, err
	}
	return s.call(nil, nil, func(revision int64) (any, error) {
		gens, err := s.f.Backups(dest)
		if err != nil {
			return nil, err
		}
		return backupsResponse(revision, gens), nil
	})
}

func (s *Server) postAdopt(r *http.Request) (any, error) {
	var req AdoptRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	dest, err := refField("dest", req.Dest)
	if err != nil {
		return nil, err
	}
	var written string
	return s.call(&req.Revision, func() (err error) {
		written, err = s.f.Adopt(dest)
		return err
	}, func(revision int64) (any, error) {
		return adoptResponse(revision, s.f, written), nil
	})
}

func (s *Server) postRestore(r *http.Request) (any, error) {
	var req RestoreRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	dest, err := refField("dest", req.Dest)
	if err != nil {
		return nil, err
	}
	gen, err := refField("generation", req.Generation)
	if err != nil {
		return nil, err
	}
	var changed bool
	return s.call(&req.Revision, func() (err error) {
		changed, err = s.f.Restore(dest, gen)
		return err
	}, func(revision int64) (any, error) {
		return restoreResponse(revision, s.f, changed), nil
	})
}

// postPlanAdd says what an add of the picked paths would do. It takes
// the browse result by ID: the page never sends a view back (gui.md, One session).
func (s *Server) postPlanAdd(r *http.Request) (any, error) {
	var req PlanAddRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	paths, err := refFields("paths", req.Paths)
	if err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	return s.call(&req.Revision, nil, func(revision int64) (any, error) {
		if s.browse == nil || s.browse.id != id {
			return nil, unknownID("browse result: browse again")
		}
		lines, err := s.f.PlanAdd(s.browse.view, req.Name, paths)
		if err != nil {
			return nil, err
		}
		return planAddResponse(revision, lines), nil
	})
}

var errApprovalOff = &apiError{
	status: http.StatusForbidden, code: CodeApprovalOff,
	message: "approval is off: dotcrate-ui approves only when it was started on a terminal, as dotcrate review does",
}

// postApprove approves the review Vet issued under the ID in the path.
// The page sends only the ID: a view never travels back (gui.md, One session). Off a
// terminal the server never approves, and the session is not touched.
func (s *Server) postApprove(r *http.Request) (any, error) {
	var req RevisionRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	if !s.opts.Approval {
		return nil, errApprovalOff
	}
	id := r.PathValue("id")
	return s.call(&req.Revision, func() error { return s.f.Approve(id) }, s.state)
}

// postUpdateReview shows one component of a staged update. The answer
// holds a review ID for /reviews/{id}/mark-reviewed; issuing it changes
// nothing the state shows, so the revision stays. A review that finds the
// update stale drops the consent the state shows, so then it rises.
func (s *Server) postUpdateReview(r *http.Request) (any, error) {
	var req UpdateReviewRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	key, err := refField("key", req.Key)
	if err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	var view app.VetView
	return s.call(&req.Revision, nil, func(revision int64) (any, error) {
		if view, err = s.f.ReviewUpdate(id, key, app.ComponentType(req.Type)); err != nil {
			if errors.Is(err, app.ErrStaleUpdate) {
				s.changed()
			}
			return nil, err
		}
		return UpdateReviewResponse{Revision: revision, Review: reviewOf(view)}, nil
	})
}

// postMarkReviewed records consent for the staged files a review showed.
// It writes nothing to disk, but apply turns the consent into ledger
// lines, so it needs a terminal as an approval does.
func (s *Server) postMarkReviewed(r *http.Request) (any, error) {
	var req RevisionRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	if !s.opts.Approval {
		return nil, errApprovalOff
	}
	id := r.PathValue("id")
	return s.call(&req.Revision, func() error { return s.f.MarkReviewed(id) }, s.state)
}

// postDiscardUpdate drops a staged update and its consent.
func (s *Server) postDiscardUpdate(r *http.Request) (any, error) {
	var req RevisionRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	return s.call(&req.Revision, func() error { return s.f.DiscardUpdate(id) }, s.state)
}
