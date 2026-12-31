package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// The source history says what each source change on this machine did and
// why (internal/history, ADR 0020). It explains; it decides nothing. The
// approval ledger alone says what is approved, and the lock file alone
// says what is pinned.

// HistoryView is the recorded changes of one source, newest first.
// Untracked says the source's pins are not the ones the newest record
// left: a git pull, an older tool or a hand edit moved them, or the
// history was lost. Unreadable counts lines of the history file, of any
// source, that this build cannot read. Problem says why the whole file
// cannot be read; the views are then empty.
type HistoryView struct {
	Source     string
	Entries    []HistoryEntry
	Revisions  []RevisionView // what the source can return to, most recently used first
	Untracked  bool
	Unreadable int
	Problem    string
}

// HistoryEntry is one run on one source, or a postponement (kind
// "postpone", no outcome and no To). From and To are the pins before
// and after it; Proposed is the pins it was asked for, when it was asked
// for exact commits. Note is the operator's reason.
type HistoryEntry struct {
	ID                 string
	At                 time.Time
	Kind, Outcome      string // history.Kind and history.Outcome
	Ref                string
	RefFrom            string // the ref before, when the run changed it
	From, To, Proposed []PinView
	Components         []HistoryComponent
	Note, Error        string
}

// RevisionView is a set of pins the records show the source had. ID is
// what StageRevision takes. Since is when a recorded run moved the source
// there and Until when one moved it away, zero when no record says. Note
// is the reason given for moving there. Current says the source is there
// now.
type RevisionView struct {
	ID           string
	Pins         []PinView
	Since, Until time.Time
	Note         string
	Current      bool
}

// HistoryComponent is one component a run changed. Approved says that run
// also recorded its approval; whether it is approved now is
// ComponentView.Approval's to say.
type HistoryComponent struct {
	ID       string // ComponentView.ID
	Change   UpdateChange
	Approved bool
}

// NoSourceError is a name that neither sources.yml nor the history has.
type NoSourceError string

func (e NoSourceError) Error() string {
	return fmt.Sprintf("sources.yml declares no source %q, and no change of one is recorded", textfmt.EscapeLine(string(e)))
}

// History reads the recorded changes of each source in sources.yml, or
// with a name of that source alone, also when sources.yml no longer
// declares it. A missing history is empty and a damaged one says so;
// neither is an error.
func (s *Session) History(source string) ([]HistoryView, error) {
	var log history.Log
	problem := ""
	var pins map[string]map[string]string
	err := s.withLock(flock.AcquireShared, func() error {
		var err error
		if log, err = history.Load(core.HistoryPath(s.home, s.repo)); err != nil {
			problem = err.Error()
		}
		pins, err = s.diskPins()
		return err
	})
	if err != nil {
		return nil, err
	}
	names := []string{source}
	if source == "" {
		names = slices.Sorted(maps.Keys(pins))
	}
	out := []HistoryView{}
	for _, name := range names {
		v := HistoryView{Source: name, Entries: []HistoryEntry{}, Revisions: []RevisionView{}, Unreadable: log.Unreadable, Problem: problem}
		var last map[string]string
		for _, r := range log.Records {
			if r.Source != name {
				continue
			}
			if last = r.To; r.Kind == history.Postpone {
				last = r.From
			}
			e := HistoryEntry{
				ID: r.ID, At: r.At, Kind: string(r.Kind), Outcome: string(r.Outcome), Ref: r.Ref, RefFrom: r.RefFrom,
				From: pinViews(r.From), To: pinViews(r.To), Proposed: pinViews(r.Proposed),
				Components: []HistoryComponent{}, Note: r.Note, Error: r.Error,
			}
			for _, c := range r.Components {
				e.Components = append(e.Components, HistoryComponent{ID: c.ID, Change: UpdateChange(c.Change), Approved: c.Approved})
			}
			v.Entries = append(v.Entries, e)
		}
		slices.Reverse(v.Entries)
		for _, r := range log.Revisions(name) {
			v.Revisions = append(v.Revisions, RevisionView{
				ID: r.ID, Pins: pinViews(r.Pins), Since: r.Since, Until: r.Until, Note: r.Note,
				Current: maps.Equal(r.Pins, pins[name]),
			})
		}
		if _, ok := pins[name]; !ok && len(v.Entries) == 0 {
			return nil, NoSourceError(name)
		}
		v.Untracked = len(v.Entries) > 0 && !maps.Equal(last, pins[name])
		out = append(out, v)
	}
	return out, nil
}

// diskPins is each declared source's pins by content path, as the files
// on disk have them now. Callers hold the repo lock.
func (s *Session) diskPins() (map[string]map[string]string, error) {
	sources, err := manifest.LoadSources(s.repo)
	if err != nil {
		return nil, err
	}
	lock, err := manifest.LoadLockPins(s.repo)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, src := range sources {
		if out[src.Name] == nil {
			out[src.Name] = map[string]string{}
		}
		if sha := lock["upstream/"+src.ContentPath]; sha != "" {
			out[src.Name][src.ContentPath] = sha
		}
	}
	return out, nil
}

func pinViews(pins map[string]string) []PinView {
	out := []PinView{}
	for _, p := range slices.Sorted(maps.Keys(pins)) {
		out = append(out, PinView{Path: p, SHA: pins[p]})
	}
	return out
}

// record starts the history record of a run on the named sources (none:
// every one). Callers hold the repo lock exclusively and pass the
// recorder to finish.
func (s *Session) record(kind history.Kind, note string, sources ...string) *history.Recorder {
	return history.Start(s.repo, core.HistoryPath(s.home, s.repo), kind, note, sources...)
}

// finish records how the run ended and returns its error unchanged. A
// record that cannot be written does not undo or fail the run: the
// change happened, and the report says it is not in the history.
func finish(rec *history.Recorder, rep *Report, runErr error) error {
	if _, err := rec.Finish(runErr); err != nil {
		rep.Unrecorded = textfmt.EscapeError(err)
		rep.Lines = append(rep.Lines, "not recorded in the source history: "+rep.Unrecorded)
	}
	return runErr
}

// readHistory caches the history for Postponements and Updates. One that
// cannot be read is no reason to refuse anything: its postponements are
// gone, and History says why. Callers hold the repo lock.
func (s *Session) readHistory() {
	s.history, _ = history.Load(core.HistoryPath(s.home, s.repo))
}

// PostponementView is a proposed revision of a source that the operator
// put off. It outlives the session; the staged files do not, so review
// resumes with a new check (ResumeUpdate).
type PostponementView struct {
	ID     string // what StageRevision takes for exactly this revision
	Source string
	At     time.Time
	Ref    string
	Pins   []PinView
	Note   string
}

// Postponements lists, per declared source, the revision it waits on: the
// newest one put off while the source was at the pins it has now.
func (s *Session) Postponements() []PostponementView {
	out := []PostponementView{}
	seen := map[string]bool{}
	for _, src := range s.sources {
		if seen[src.Name] {
			continue
		}
		seen[src.Name] = true
		if r := s.history.Waiting(src.Name, s.sourcePins(src.Name)); r != nil {
			out = append(out, PostponementView{ID: r.ProposedID(), Source: r.Source, At: r.At, Ref: r.Ref, Pins: pinViews(r.Proposed), Note: r.Note})
		}
	}
	return out
}

// sourcePins is source's pins by content path as the session last read them.
func (s *Session) sourcePins(source string) map[string]string {
	out := map[string]string{}
	for _, src := range s.sources {
		if sha := s.pins["upstream/"+src.ContentPath]; src.Name == source && sha != "" {
			out[src.ContentPath] = sha
		}
	}
	return out
}

// postponed reports whether u proposes a revision that was put off and
// that nobody has taken up again in this session.
func (s *Session) postponed(u *update) bool {
	return u.result == UpdateAvailable && !u.resumed && s.history.Postponed(u.source, u.staged.Pins) != nil
}

// PostponeUpdate puts off a staged update: it records the proposed pins
// and the operator's reason in the source history and drops the staged
// files with the consent recorded for them. No pin, approval or runtime
// file changes. A later check that finds the same revision reports it as
// postponed; one that finds another reports that as any update. It
// refuses an update that proposes the pins the source has (only files
// differ: there is no revision to put off), and when the history cannot
// be written the update stays as it was.
func (s *Session) PostponeUpdate(id, note string) error {
	note, err := history.CleanNote(note)
	if err != nil {
		return err
	}
	u := s.updateByID(id)
	if u == nil || u.result != UpdateAvailable {
		return ErrUnknownUpdate
	}
	if u.returning {
		return fmt.Errorf("%s is staged at an earlier revision, which is no update to postpone: discard it instead", textfmt.EscapeLine(u.source))
	}
	if maps.Equal(u.staged.Current, u.staged.Pins) {
		return fmt.Errorf("the update of %s proposes the pin it has, so there is no revision to postpone: discard it instead", textfmt.EscapeLine(u.source))
	}
	rec := history.Record{
		Kind: history.Postpone, Source: u.source, Ref: u.ref, Note: note,
		From: u.staged.Current, Proposed: u.staged.Pins,
	}
	for _, uc := range u.comps {
		rec.Components = append(rec.Components, history.Component{ID: componentID(uc.c), Change: string(uc.change)})
	}
	err = s.withLock(flock.Acquire, func() error {
		if err := s.checkSourceFresh(u); err != nil {
			return err
		}
		if err := history.Append(core.HistoryPath(s.home, s.repo), rec); err != nil {
			return fmt.Errorf("record the postponement: %w", err)
		}
		s.readHistory()
		return nil
	})
	if err != nil {
		return err
	}
	s.dropUpdate(u)
	return nil
}

// ResumeUpdate takes up a postponed source again: it checks the source as
// CheckUpdates does, so what is reviewed is what the ref names now, and
// the result counts as an ordinary update for the rest of the session.
// The postponement stays on record until the source gets to that
// revision. It approves nothing.
func (s *Session) ResumeUpdate(ctx context.Context, source string, progress func(line string)) ([]UpdateView, error) {
	views, err := s.CheckUpdates(ctx, []string{source}, progress)
	if err != nil {
		return views, err
	}
	if u := s.updates[source]; u != nil && u.err == "" {
		u.resumed = true
		views = []UpdateView{s.updateView(u)}
	}
	return views, nil
}

// ErrUnknownRevision: the source's history names no revision by this ID.
var ErrUnknownRevision = errors.New("the source history names no such revision: open the history again")

// StageRevision stages the exact commits of a revision the source history
// names (RevisionView.ID, or PostponementView.ID for one that was put
// off), where CheckUpdates stages what the ref names now. The result is an
// ordinary staged update: ReviewUpdate, MarkReviewed and ApplyUpdate run
// the same checks, the ledger alone decides what is already approved, and
// nothing in the config changes before ApplyUpdate. The history says only
// which commit to fetch. It replaces the source's staged update, when it
// succeeds. A commit the remote no longer has is an UpdateFailed result.
// The ref in sources.yml stays, so the next check offers what it names.
func (s *Session) StageRevision(ctx context.Context, source, id string, progress func(line string)) (UpdateView, error) {
	if len(s.Dirty()) > 0 {
		return UpdateView{}, ErrUnsaved
	}
	var srcs, lock []byte
	var fp string
	var pins map[string]string
	had := false
	err := s.withLock(flock.AcquireShared, func() error {
		var err error
		if srcs, err = readOptional(filepath.Join(s.repo, "sources.yml")); err != nil {
			return err
		}
		if lock, err = readOptional(manifest.LockPath(s.repo)); err != nil {
			return err
		}
		if fp, err = fetch.SourceFingerprint(s.repo, source); err != nil {
			return err
		}
		log, err := history.Load(core.HistoryPath(s.home, s.repo))
		if err != nil {
			return err
		}
		recorded, was, ok := log.Find(source, id)
		if !ok {
			return ErrUnknownRevision
		}
		had = was
		pins, err = pinsForPaths(srcs, source, recorded)
		return err
	})
	if err != nil {
		return UpdateView{}, err
	}
	if progress != nil {
		progress(source)
	}
	u, err := s.checkOne(ctx, srcs, lock, source, fp, pins)
	if err != nil {
		return UpdateView{}, err
	}
	// asked for by name, so a postponement does not hide it
	u.returning, u.resumed = had, true
	return s.updateView(s.keepChecked(u, "the revision could not be fetched: ")), nil
}

// pinsForPaths gives each content path source has in sources.yml now its
// commit in recorded. Paths come and go with edits of sources.yml; a new
// one takes the recorded commit when there was only one, since a source's
// paths share a commit then.
func pinsForPaths(sourcesYML []byte, source string, recorded map[string]string) (map[string]string, error) {
	sources, err := manifest.ParseSources(sourcesYML)
	if err != nil {
		return nil, err
	}
	commits := slices.Compact(slices.Sorted(maps.Values(recorded)))
	out := map[string]string{}
	for _, src := range sources {
		if src.Name != source {
			continue
		}
		sha := recorded[src.ContentPath]
		if sha == "" && len(commits) == 1 {
			sha = commits[0]
		}
		if sha == "" {
			return nil, fmt.Errorf("the recorded revision has no commit for upstream/%s, which sources.yml declares now", textfmt.EscapeLine(src.ContentPath))
		}
		out[src.ContentPath] = sha
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("sources.yml declares no source %q", textfmt.EscapeLine(source))
	}
	return out, nil
}
