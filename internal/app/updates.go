package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/vet"
)

// A staged update is one source's proposed revision, fetched outside the
// config so it can be reviewed before the pin moves
// (docs/architecture/facade.md, Staged updates). CheckUpdates stages,
// ReviewUpdate and MarkReviewed record consent in the session only, and
// ApplyUpdate moves the pin to exactly the staged commits and records
// the consented approvals. Nothing but ApplyUpdate writes to the config.

var (
	// ErrUnknownUpdate: no staged update has this ID in this session (it
	// was discarded, replaced by a new check, or applied).
	ErrUnknownUpdate = errors.New("no such update: check for updates again")
	// ErrStaleUpdate: the source's entries, pins or files, or the staged
	// files, changed since the check, so what was reviewed is not what
	// would be applied.
	ErrStaleUpdate = errors.New("the source or the staged update changed since the check: check for updates again")
	// ErrUpdateBlocked: ApplyUpdate refuses while a selected component it
	// changes has no approval or consent, cannot be approved, fails a
	// content check, a literal include list names a component it
	// removes, or it would bring in an installed-name collision.
	ErrUpdateBlocked = errors.New("the update cannot be applied yet")
)

// UpdateResult is the outcome of checking one source (UpdateView.Result).
type UpdateResult string

const (
	UpdateAvailable UpdateResult = "available" // a staged update waits for review and apply
	UpdateUnchanged UpdateResult = "unchanged" // the ref resolves to the pinned commit and files
	UpdateFailed    UpdateResult = "failed"    // the check failed; Error says why
)

// ComponentUpdateState is ComponentView.Update for a component with a
// staged update.
type ComponentUpdateState string

const (
	ComponentUpdateAvailable ComponentUpdateState = "available"
	UpdateReviewed           ComponentUpdateState = "reviewed"
)

// UpdateApproval is the approval state of a component in a staged update
// (UpdateComponentView.Approval).
type UpdateApproval string

const (
	UpdateApproved    UpdateApproval = "approved"     // the ledger already holds the proposed digest
	UpdateConsented   UpdateApproval = "reviewed"     // MarkReviewed recorded consent for the proposed digest
	UpdateNeedsReview UpdateApproval = "needs-review" // selected, and neither: blocks ApplyUpdate
	UpdateRefused     UpdateApproval = "refused"      // the proposed files can never be approved
	UpdateNotNeeded   UpdateApproval = "not-needed"   // not selected, or removed
)

// UpdateChange is the change a staged update makes to a component.
type UpdateChange string

const (
	ChangeAdded   UpdateChange = "added"
	ChangeChanged UpdateChange = "changed"
	ChangeRemoved UpdateChange = "removed"
)

// PinView is one content path's commit.
type PinView struct {
	Path string // relative to upstream/
	SHA  string
}

// UpdateView is one source's last check in this session. ID names a
// staged update (Result UpdateAvailable) to ReviewUpdate, MarkReviewed,
// DiscardUpdate and ApplyUpdate. Stale says the source's entries, pins
// or files, or the staged files, changed since: apply refuses, and the
// source needs a new check. PinOnly says the commit moves and no file of
// the source changes. Postponed says this very revision was put off and not
// resumed in this session. Returning says it is an earlier revision of the
// source, staged from its history (StageRevision). Components lists every component the update adds,
// changes or removes, selected or not. Blockers say why ApplyUpdate refuses now.
type UpdateView struct {
	ID           string
	Source       string
	Result       UpdateResult
	CheckedAt    time.Time
	Error        string
	Stale        bool
	Ref          string
	CurrentPins  []PinView
	ProposedPins []PinView
	PinOnly      bool
	Postponed    bool
	Returning    bool
	Components   []UpdateComponentView
	Blockers     []string
}

// UpdateComponentView is one component a staged update changes. ID is
// the identity ComponentView.ID uses. Destinations names the runtimes
// that select it under the staged config's include lists.
type UpdateComponentView struct {
	ID             string
	Key            string // origin/name
	Type           ComponentType
	Name           string
	Change         UpdateChange // ChangeAdded, ChangeChanged or ChangeRemoved
	Selected       bool
	Destinations   []string
	CurrentDigest  string
	ProposedDigest string
	Approval       UpdateApproval
	Refused        string
	Findings       []FindingView
}

// update is a staged update and the consent recorded for it.
type update struct {
	id, source, ref string
	checked         time.Time
	result          UpdateResult
	err             string
	staged          *fetch.Staged
	fp              string // fetch.SourceFingerprint when checked
	pinOnly         bool
	comps           []updComp
	next            []components.Component // the source's components in the staged tree
	consent         map[string]string      // component ID → consented proposed digest
	tampered        bool                   // the staged files changed since the check (expire)
	returning       bool                   // the proposed pins are ones the source had before (StageRevision)
	resumed         bool                   // the operator took up a postponed update again (ResumeUpdate)
	landed          bool                   // ApplyUpdate moved the pin and files: nothing is left to apply
}

// fail says why the check failed. It keeps the text alone, so a path in it is
// escaped here.
func (u *update) fail(err error) { u.result, u.err = UpdateFailed, textfmt.EscapeError(err) }

// updComp is one changed component. c is the staged component (the
// current one for a removal).
type updComp struct {
	c        components.Component
	change   UpdateChange
	cur, nxt string // digests; empty when absent or refused
	refused  string
	findings []check.Finding
}

// updReview is what ReviewUpdate showed under one ID.
type updReview struct {
	update, comp, digest string
}

// CheckUpdates stages the proposed revision of each named source (every
// declared source when none is named): it resolves the source's ref as
// `dotcrate update <source>` would, but into a temporary directory, and
// compares the result with the config. It writes nothing to the config,
// the ledger or any runtime. A source's new check replaces its previous
// update and drops the consent recorded for it. One source failing is
// its UpdateFailed result, not an error; ctx ending stops the check, and
// the sources checked before keep their results. The repo lock is held
// shared while it reads the config and compares, never while git runs.
func (s *Session) CheckUpdates(ctx context.Context, sources []string, progress func(line string)) ([]UpdateView, error) {
	if progress == nil {
		progress = func(string) {}
	}
	if len(s.Dirty()) > 0 {
		return nil, ErrUnsaved
	}
	var srcs, lock []byte
	var declared []string
	fps := map[string]string{}
	err := s.withLock(flock.AcquireShared, func() error {
		var err error
		if srcs, err = readOptional(filepath.Join(s.repo, "sources.yml")); err != nil {
			return err
		}
		if lock, err = readOptional(manifest.LockPath(s.repo)); err != nil {
			return err
		}
		parsed, err := manifest.ParseSources(srcs)
		if err != nil {
			return err
		}
		for _, src := range parsed {
			if !slices.Contains(declared, src.Name) {
				declared = append(declared, src.Name)
			}
		}
		if len(sources) == 0 {
			sources = declared
		}
		for _, name := range sources {
			if !slices.Contains(declared, name) {
				return fmt.Errorf("sources.yml declares no source %q", name)
			}
			if fps[name], err = fetch.SourceFingerprint(s.repo, name); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, errors.New("sources.yml declares no source to check")
	}
	if lock == nil {
		return nil, fetch.ErrNoLock
	}
	var out []UpdateView
	for _, name := range sources {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		progress(name)
		u, err := s.checkOne(ctx, srcs, lock, name, fps[name], nil)
		if err != nil {
			return out, err
		}
		out = append(out, s.updateView(s.keepChecked(u, "the last check failed: ")))
	}
	return out, nil
}

// keepChecked keeps u as its source's update and returns the one that
// stands. A failed check keeps a staged update and its consent, with the
// reason after prefix: the remote being down says nothing about what was
// reviewed.
func (s *Session) keepChecked(u *update, prefix string) *update {
	if old := s.updates[u.source]; u.result == UpdateFailed && old != nil && old.result == UpdateAvailable {
		old.err = prefix + u.err
		return old
	}
	s.replaceUpdate(u)
	return u
}

// checkOne stages one source, at what its ref names or at exactly pins
// when they are not nil, and compares it with the config. Only a cancel is
// an error; every other failure is the source's result.
func (s *Session) checkOne(ctx context.Context, srcs, lock []byte, name, fp string, pins map[string]string) (*update, error) {
	id, err := newReviewID()
	if err != nil {
		return nil, err
	}
	u := &update{id: id, source: name, checked: time.Now().UTC(), fp: fp, consent: map[string]string{}}
	for _, src := range s.sources {
		if src.Name == name && u.ref == "" {
			u.ref = src.Ref
		}
	}
	var st *fetch.Staged
	if pins == nil {
		st, err = fetch.Stage(ctx, s.repo, srcs, lock, name)
	} else {
		st, err = fetch.StageAt(ctx, s.repo, srcs, lock, name, pins)
	}
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("check %s: %w", name, cerr)
		}
		u.fail(err)
		return u, nil
	}
	err = s.withLock(flock.AcquireShared, func() error {
		now, err := fetch.SourceFingerprint(s.repo, name)
		if err != nil {
			return err
		}
		if now != fp {
			return errors.New("the source changed while it was checked; check again")
		}
		return s.compare(u, st)
	})
	if err != nil {
		st.Close()
		u.fail(err)
		return u, nil
	}
	if u.result != UpdateAvailable {
		st.Close()
	}
	return u, nil
}

// compare fills u from the staged tree st against the config's tree of
// the same source. Callers hold the repo lock.
func (s *Session) compare(u *update, st *fetch.Staged) error {
	cur, err := sourceItems(s.repo, u.source)
	if err != nil {
		return err
	}
	nxt, err := sourceItems(st.Dir, u.source)
	if err != nil {
		return err
	}
	curFiles, err := fetch.TreeHashes(s.repo, u.source)
	if err != nil {
		return err
	}
	nxtFiles, err := fetch.TreeHashes(st.Dir, u.source)
	if err != nil {
		return err
	}
	sameFiles := maps.Equal(curFiles, nxtFiles)
	samePins := maps.Equal(st.Pins, st.Current)
	if sameFiles && samePins {
		u.result = UpdateUnchanged
		return nil
	}
	u.result, u.staged, u.pinOnly = UpdateAvailable, st, sameFiles
	staged, err := components.Discover(st.Dir)
	if err != nil {
		return err
	}
	for _, c := range staged {
		if c.Origin == u.source {
			u.next = append(u.next, c)
		}
	}
	ids := slices.Collect(maps.Keys(cur))
	for id := range nxt {
		if _, ok := cur[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		c, inCur := cur[id]
		n, inNxt := nxt[id]
		var uc updComp
		switch {
		case !inNxt:
			uc = updComp{c: c.Component, change: ChangeRemoved, cur: c.Digest}
		case !inCur:
			uc = updComp{c: n.Component, change: ChangeAdded, nxt: n.Digest}
		default:
			if c.Err == nil && n.Err == nil && c.Digest == n.Digest {
				continue
			}
			if c.Err != nil && n.Err != nil && sameUnder(curFiles, nxtFiles, c.Rel) {
				continue
			}
			uc = updComp{c: n.Component, change: ChangeChanged, cur: c.Digest, nxt: n.Digest}
		}
		if inNxt {
			if n.Err != nil {
				uc.refused = n.Err.Error()
			} else if uc.findings, err = check.Component(plan.Config{RepoRoot: st.Dir}, n.Component); err != nil {
				return err
			}
		}
		u.comps = append(u.comps, uc)
	}
	return nil
}

// sameUnder reports whether two trees hold the same files under rel.
func sameUnder(a, b map[string]string, rel string) bool {
	in := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			if k == rel || strings.HasPrefix(k, rel+"/") {
				out[k] = v
			}
		}
		return out
	}
	return maps.Equal(in(a), in(b))
}

// sourceItems is the gate's view of every vendored component whose files
// resolve into upstream/<source>/ of the config at root, by component ID.
func sourceItems(root, source string) (map[string]vet.Item, error) {
	discovered, err := components.Discover(root)
	if err != nil {
		return nil, err
	}
	out := map[string]vet.Item{}
	for _, c := range discovered {
		if c.Origin != source {
			continue
		}
		it, vendored, err := vet.Inspect(root, c)
		if err != nil {
			return nil, err
		}
		if vendored {
			out[componentID(c)] = it
		}
	}
	return out, nil
}

// replaceUpdate keeps u as its source's update, removing the one before
// and the reviews issued for it.
func (s *Session) replaceUpdate(u *update) {
	if s.updates == nil {
		s.updates = map[string]*update{}
	}
	if s.updFPs == nil {
		s.updFPs = map[string]string{}
	}
	if old := s.updates[u.source]; old != nil {
		s.dropUpdate(old)
	}
	s.updates[u.source], s.updFPs[u.source] = u, u.fp
}

// dropReviews forgets every review ID issued for u.
func (s *Session) dropReviews(updateID string) {
	for id, r := range s.updReviews {
		if r.update == updateID {
			delete(s.updReviews, id)
		}
	}
}

// dropUpdate forgets u, its staged files and its reviews.
func (s *Session) dropUpdate(u *update) {
	u.staged.Close()
	if s.updates[u.source] == u {
		delete(s.updates, u.source)
	}
	s.dropReviews(u.id)
}

// checkSourceFresh verifies under the repo lock that u's source has not
// changed on disk since CheckUpdates staged it. When it has, consent and
// review IDs for u are cleared so stale reviews cannot be reused.
func (s *Session) checkSourceFresh(u *update) error {
	fp, err := fetch.SourceFingerprint(s.repo, u.source)
	if err != nil {
		return err
	}
	if fp != u.fp {
		if s.updFPs == nil {
			s.updFPs = map[string]string{}
		}
		s.updFPs[u.source] = fp
		clear(u.consent)
		s.dropReviews(u.id)
		return ErrStaleUpdate
	}
	return nil
}

// expire marks u stale for good because its staged files are no longer
// the ones the check fetched: whatever was reviewed, and every review
// still open, says nothing about the files there now. Only a new check
// of the source helps.
func (s *Session) expire(u *update) {
	u.tampered = true
	clear(u.consent)
	s.dropReviews(u.id)
}

// inspectStaged is the gate's view of uc's staged files. Files that are
// not the ones the check recorded, or are gone, expire u.
func (s *Session) inspectStaged(u *update, uc updComp) (vet.Item, error) {
	if u.tampered {
		return vet.Item{}, ErrStaleUpdate
	}
	it, _, err := vet.Inspect(u.staged.Dir, uc.c)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return vet.Item{}, err
	}
	if err != nil || (it.Err == nil) != (uc.refused == "") || it.Digest != uc.nxt {
		s.expire(u)
		return vet.Item{}, ErrStaleUpdate
	}
	return it, nil
}

// updateByID finds a staged update.
func (s *Session) updateByID(id string) *update {
	for _, u := range s.updates {
		if u.id == id {
			return u
		}
	}
	return nil
}

// readUpdateFingerprints refreshes each updated source's fingerprint, so
// Updates can tell a stale update without reading files. Callers hold
// the repo lock.
func (s *Session) readUpdateFingerprints() error {
	for name := range s.updates {
		fp, err := fetch.SourceFingerprint(s.repo, name)
		if err != nil {
			return err
		}
		s.updFPs[name] = fp
	}
	return nil
}

// Updates lists the last check of each source checked in this session,
// in sources.yml order.
func (s *Session) Updates() []UpdateView {
	var out []UpdateView
	seen := map[string]bool{}
	for _, src := range s.sources {
		if u := s.updates[src.Name]; u != nil && !seen[src.Name] {
			seen[src.Name] = true
			out = append(out, s.updateView(u))
		}
	}
	// a source sources.yml no longer declares: its update is stale
	for _, name := range slices.Sorted(maps.Keys(s.updates)) {
		if !seen[name] {
			out = append(out, s.updateView(s.updates[name]))
		}
	}
	return out
}

func (s *Session) stale(u *update) bool {
	return u.tampered || s.updFPs[u.source] != u.fp || !slices.ContainsFunc(s.sources, func(src manifest.Source) bool { return src.Name == u.source })
}

// updateState is ComponentView.Update for the component id. A postponed
// update asks for nothing, so it marks no component.
func (s *Session) updateState(id string) ComponentUpdateState {
	for _, u := range s.updates {
		if u.result != UpdateAvailable || s.postponed(u) {
			continue
		}
		for _, uc := range u.comps {
			if componentID(uc.c) == id && uc.change != ChangeAdded {
				if uc.nxt != "" && !s.stale(u) && (u.consent[id] == uc.nxt || s.ledger.Approved(uc.nxt)) {
					return UpdateReviewed
				}
				return ComponentUpdateAvailable
			}
		}
	}
	return ""
}

func (s *Session) updateView(u *update) UpdateView {
	v := UpdateView{
		Source: u.source, Result: u.result, CheckedAt: u.checked, Error: u.err,
		Ref: u.ref, PinOnly: u.pinOnly, Returning: u.returning, CurrentPins: []PinView{}, ProposedPins: []PinView{},
	}
	if u.result != UpdateAvailable {
		return v
	}
	v.ID, v.Stale, v.Postponed = u.id, s.stale(u), s.postponed(u)
	for _, p := range slices.Sorted(maps.Keys(u.staged.Pins)) {
		v.CurrentPins = append(v.CurrentPins, PinView{Path: p, SHA: u.staged.Current[p]})
		v.ProposedPins = append(v.ProposedPins, PinView{Path: p, SHA: u.staged.Pins[p]})
	}
	for _, uc := range u.comps {
		v.Components = append(v.Components, s.updComponentView(u, uc, s.draft, s.ledger))
	}
	v.Blockers = s.blockers(u, s.draft, s.ledger, s.resolved)
	return v
}

func (s *Session) updComponentView(u *update, uc updComp, inst manifest.Install, ledger vet.Ledger) UpdateComponentView {
	dests := s.destinations(inst, uc.c)
	v := UpdateComponentView{
		ID: componentID(uc.c), Key: uc.c.Key(), Type: typeOf(uc.c.Type), Name: uc.c.Name,
		Change: uc.change, Selected: len(dests) > 0, Destinations: dests,
		CurrentDigest: uc.cur, ProposedDigest: uc.nxt, Refused: uc.refused,
		Findings: findingViews(uc.findings),
	}
	switch {
	case uc.change == ChangeRemoved:
		v.Approval = UpdateNotNeeded
	case uc.refused != "":
		v.Approval = UpdateRefused
	case ledger.Approved(uc.nxt):
		v.Approval = UpdateApproved
	case u.consent[v.ID] == uc.nxt:
		v.Approval = UpdateConsented
	case v.Selected:
		v.Approval = UpdateNeedsReview
	default:
		v.Approval = UpdateNotNeeded
	}
	return v
}

// installedName returns c's name after applying inst's overrides.
func installedName(inst manifest.Install, c components.Component) string {
	if o, ok := inst.Overrides[c.Key()]; ok && o != "" {
		return o
	}
	return c.Name
}

// destinations names the runtimes whose include lists in inst select c,
// by its installed name after inst's overrides.
func (s *Session) destinations(inst manifest.Install, c components.Component) []string {
	c.Installed = installedName(inst, c)
	out := []string{}
	for _, rt := range adapters.Runtimes() {
		if stateIn(inst, rt, c) == Included {
			out = append(out, rt.Name)
		}
	}
	return out
}

// blockers says why ApplyUpdate refuses u under inst's selection and the
// ledger, with current the config's discovered components: a selected
// component it adds or changes that has neither an approval nor
// consent, cannot be approved, or fails a content check, a component it
// removes that an override, a literal include list, or an `all` list's
// exclude list names (the plan would no longer compose), and each
// collision the update would bring in (collisions). A selected
// component an `all` list picks up without excluding it is listed as
// removed and blocks nothing.
func (s *Session) blockers(u *update, inst manifest.Install, ledger vet.Ledger, current []components.Component) []string {
	out := collisions(u, inst, current)
	for _, uc := range u.comps {
		v := s.updComponentView(u, uc, inst, ledger)
		name := textfmt.EscapeLine(v.Key) + " (" + string(v.Type) + ")"
		if uc.change == ChangeRemoved {
			if _, ok := inst.Overrides[uc.c.Key()]; ok && !slices.ContainsFunc(u.comps, func(o updComp) bool {
				return o.change != ChangeRemoved && o.c.Key() == uc.c.Key()
			}) && !keyRemains(u, uc.c.Key(), current) {
				out = append(out, fmt.Sprintf("%s is not in the proposed revision but install.yml overrides it: remove the override first", name))
			}
			installed := installedName(inst, uc.c)
			for _, rt := range adapters.Runtimes() {
				l := includeList(inst.Runtimes[rt.Name], uc.c.Type)
				holder := rt.Name + "'s " + uc.c.Type.Dir()
				if l.Preset != "" {
					holder = "preset " + l.Preset + "'s"
				}
				var msg string
				switch {
				case !l.All && slices.Contains(l.Names, installed):
					msg = fmt.Sprintf("%s is not in the proposed revision but %s list names it: remove it from that list first", name, holder)
				case l.All && slices.Contains(l.Exclude, installed):
					msg = fmt.Sprintf("%s is not in the proposed revision but %s exclude list names it: remove it from that list first", name, holder)
				}
				if msg != "" && !slices.Contains(out, msg) { // runtimes that share a preset share one blocker
					out = append(out, msg)
				}
			}
			continue
		}
		if !v.Selected {
			continue
		}
		switch v.Approval {
		case UpdateRefused:
			out = append(out, name+" cannot be approved: "+textfmt.EscapeLine(uc.refused))
		case UpdateNeedsReview:
			out = append(out, name+" needs review")
		}
		if slices.ContainsFunc(uc.findings, func(f check.Finding) bool { return f.Level == check.LevelError }) {
			out = append(out, name+" fails a check")
		}
	}
	return out
}

// collisions runs the collision gate on the config as it would be after
// u (current with the source's components replaced by the staged ones,
// under inst's overrides) and returns each finding the config does not
// already have. The gate is selection-blind, so a name an `all` list
// would pick up, one an override takes, or one another source or own
// already installs under all count. An override whose key the update
// removes is left out of both runs: its own blocker names it.
func collisions(u *update, inst manifest.Install, current []components.Component) []string {
	var candidate []components.Component
	for _, c := range current {
		if c.Origin != u.source {
			candidate = append(candidate, c)
		}
	}
	candidate = append(candidate, u.next...)
	// the gate names providers in list order: keep Discover's order so a
	// clash the config has reads the same
	components.Sort(candidate)
	before := map[string]bool{}
	for _, f := range check.Collisions(current, knownOverrides(inst.Overrides, current)) {
		before[f.String()] = true
	}
	out := []string{}
	for _, f := range check.Collisions(candidate, knownOverrides(inst.Overrides, candidate)) {
		if !before[f.String()] {
			out = append(out, "the update of "+textfmt.EscapeLine(u.source)+" would bring in a name collision: "+textfmt.EscapeLine(f.Path)+": "+textfmt.EscapeLine(f.Message))
		}
	}
	return out
}

// knownOverrides is overrides without the keys no component in list has.
func knownOverrides(overrides map[string]string, list []components.Component) map[string]string {
	out := map[string]string{}
	for k, v := range overrides {
		if slices.ContainsFunc(list, func(c components.Component) bool { return c.Key() == k }) {
			out[k] = v
		}
	}
	return out
}

// keyRemains reports whether a component with key stays in the config
// after u: another type of it that u leaves alone, so an override keyed
// on it still matches something.
func keyRemains(u *update, key string, current []components.Component) bool {
	for _, c := range current {
		if c.Key() != key {
			continue
		}
		if !slices.ContainsFunc(u.comps, func(uc updComp) bool { return componentID(uc.c) == componentID(c) }) {
			return true
		}
	}
	return false
}

// findUpdComp finds the component of u with key and type.
func findUpdComp(u *update, key string, typ ComponentType) (updComp, bool) {
	for _, uc := range u.comps {
		if uc.c.Key() == key && typeOf(uc.c.Type) == typ {
			return uc, true
		}
	}
	return updComp{}, false
}

// ReviewUpdate shows one component of a staged update as dotcrate review
// would show the change: Files from the last approved copy (the
// config's files when the ledger approves them, else the newest
// approved snapshot, else nothing, so every file shows) to the proposed
// files, Current from the config's files when those are not the base,
// the content gates' findings on the proposed files, and the proposed
// digest. Its ID works once, for MarkReviewed only. A component whose
// staged files changed since the check is ErrStaleUpdate.
func (s *Session) ReviewUpdate(id, key string, typ ComponentType) (VetView, error) {
	u := s.updateByID(id)
	if u == nil || u.result != UpdateAvailable {
		return VetView{}, ErrUnknownUpdate
	}
	uc, ok := findUpdComp(u, key, typ)
	if !ok {
		return VetView{}, fmt.Errorf("%s (%s) is not in the update of %s: %w", textfmt.EscapeLine(key), typ, textfmt.EscapeLine(u.source), ErrUnknownUpdate)
	}
	if uc.change == ChangeRemoved {
		return VetView{}, fmt.Errorf("%s is removed by the update: there is nothing to review", textfmt.EscapeLine(key))
	}
	v := VetView{
		Key: key, Type: typ, Source: u.source, Update: u.id, Current: []FileDiff{},
		Destinations: s.destinations(s.draft, uc.c),
	}
	paths := slices.Sorted(maps.Keys(u.staged.Pins))
	if len(paths) > 0 {
		v.CurrentPin, v.ProposedPin = u.staged.Current[paths[0]], u.staged.Pins[paths[0]]
	}
	err := s.withLock(flock.AcquireShared, func() error {
		if err := s.checkSourceFresh(u); err != nil {
			return err
		}
		it, err := s.inspectStaged(u, uc)
		if err != nil {
			return err
		}
		if it.Err != nil {
			v.Refused = it.Err.Error()
			return nil
		}
		ledger, err := vet.Load(s.repo)
		if err != nil {
			return err
		}
		v.Digest, v.Approved = it.Digest, ledger.Approved(it.Digest)
		v.Findings = findingViews(uc.findings)
		var cur *vet.Item
		if uc.change == ChangeChanged {
			items, err := sourceItems(s.repo, u.source)
			if err != nil {
				return err
			}
			if c, ok := items[componentID(uc.c)]; ok && c.Err == nil {
				cur = &c
			}
		}
		var base string
		var old map[string][]byte
		switch {
		case cur != nil && ledger.Approved(cur.Digest):
			base, old = "current", cur.Files
			v.BaseLabel = "current files (approved)"
		default:
			if base, old, err = s.approvedBase(it, ledger); err != nil {
				return err
			}
			if base != "" {
				v.BaseLabel = "approved snapshot " + base
			}
			if cur != nil {
				v.Current = diffTrees(cur.Files, it.Files)
			}
		}
		v.Base, v.Files = base, diffTrees(old, it.Files)
		rid, err := newReviewID()
		if err != nil {
			return err
		}
		if s.updReviews == nil {
			s.updReviews = map[string]updReview{}
		}
		v.ID, s.updReviews[rid] = rid, updReview{update: u.id, comp: componentID(uc.c), digest: it.Digest}
		return nil
	})
	return v, err
}

// MarkReviewed records consent, in this session only, for the proposed
// files a ReviewUpdate view showed under id. ApplyUpdate writes the
// approval once the update lands those exact files. An ID works once;
// anything else is ErrUnknownReview. Files that changed since the review
// are ErrDigestChanged, and expire the whole update.
func (s *Session) MarkReviewed(id string) error {
	r, ok := s.updReviews[id]
	if !ok {
		return ErrUnknownReview
	}
	u := s.updateByID(r.update)
	if u == nil {
		delete(s.updReviews, id)
		return ErrUnknownReview
	}
	var uc updComp
	for _, c := range u.comps {
		if componentID(c.c) == r.comp {
			uc = c
		}
	}
	err := s.withLock(flock.AcquireShared, func() error {
		if err := s.checkSourceFresh(u); err != nil {
			return err
		}
		_, err := s.inspectStaged(u, uc)
		if errors.Is(err, ErrStaleUpdate) {
			return fmt.Errorf("%s: %w", textfmt.EscapeLine(uc.c.Key()), ErrDigestChanged)
		}
		return err
	})
	if err != nil {
		return err
	}
	u.consent[r.comp] = r.digest
	delete(s.updReviews, id)
	return nil
}

// DiscardUpdate drops a staged update, its consent and its files.
func (s *Session) DiscardUpdate(id string) error {
	u := s.updateByID(id)
	if u == nil {
		return ErrUnknownUpdate
	}
	s.dropUpdate(u)
	return nil
}

// appendLedger is vet.Append; tests replace it to fail a ledger write.
var appendLedger = vet.Append

// CanApplyUpdate checks, against the session's cached views, whether
// ApplyUpdate can start for id: it refuses unsaved edits, an unknown or
// stale update, and an update with blockers. ApplyUpdate checks again
// under the exclusive repo lock.
func (s *Session) CanApplyUpdate(id string) error {
	if len(s.Dirty()) > 0 {
		return ErrUnsaved
	}
	u := s.updateByID(id)
	if u == nil || u.result != UpdateAvailable {
		return ErrUnknownUpdate
	}
	if s.stale(u) {
		return ErrStaleUpdate
	}
	if b := s.blockers(u, s.draft, s.ledger, s.resolved); len(b) > 0 {
		return fmt.Errorf("%w:\n  %s", ErrUpdateBlocked, strings.Join(b, "\n  "))
	}
	return nil
}

// ApplyUpdate moves a staged update's source to exactly the commits it
// staged and records the approvals consented to, holding the repo lock
// exclusively. Under the lock it refuses with ErrStaleUpdate when the
// source's entries, pins or files, or the staged files, changed since
// the check, and with ErrUpdateBlocked while blockers remain under the
// saved install.yml and the ledger. Then it rewrites the source's pins in
// dotcrate.lock and fetches them with vendir --locked (the ref is never
// resolved again; every other source keeps its pin and tree), checks
// that each changed component landed with the reviewed digest, and
// appends one ledger line per consented digest that did. It never
// installs. On a failure the config is re-read: the report and the
// state show the actual pin, files and approvals, and content without
// an approval stays blocked. Once the pin and files moved the update is
// dropped, also when recording an approval failed: the landed files wait
// for review like any others.
//
// note is the operator's reason, or empty. The source history records it
// with what the apply did, a failure after the pin moved included
// (internal/history); an update refused before anything changed leaves
// no record there.
func (s *Session) ApplyUpdate(ctx context.Context, id, note string, progress func(line string)) (Report, error) {
	if progress == nil {
		progress = func(string) {}
	}
	rep := Report{Verb: "apply-update"}
	if len(s.Dirty()) > 0 {
		return rep, ErrUnsaved
	}
	if _, err := history.CleanNote(note); err != nil {
		return rep, err
	}
	u := s.updateByID(id)
	if u == nil || u.result != UpdateAvailable {
		return rep, ErrUnknownUpdate
	}
	rep, err := s.runSaved(flock.Acquire, rep, func(rep *Report) error {
		return s.apply(ctx, u, note, rep, progress)
	})
	if err == nil || u.landed {
		s.dropUpdate(u)
	}
	return rep, err
}

func (s *Session) apply(ctx context.Context, u *update, note string, rep *Report, progress func(string)) error {
	if err := s.checkSourceFresh(u); err != nil {
		return err
	}
	if u.tampered {
		return ErrStaleUpdate
	}
	staged, err := sourceItems(u.staged.Dir, u.source)
	if err != nil {
		return err
	}
	if err := verifyStaged(u, staged); err != nil {
		s.expire(u)
		return err
	}
	inst, err := manifest.LoadInstall(s.repo)
	if err != nil {
		return err
	}
	ledger, err := vet.Load(s.repo)
	if err != nil {
		return err
	}
	// every component of the config as it is now: another source or own
	// may have changed since the check, which the fingerprint leaves out
	current, err := components.Discover(s.repo)
	if err != nil {
		return err
	}
	if b := s.blockers(u, inst, ledger, current); len(b) > 0 {
		return fmt.Errorf("%w:\n  %s", ErrUpdateBlocked, strings.Join(b, "\n  "))
	}
	progress("update")
	kind := history.Update
	if u.returning {
		kind = history.Return
	}
	rec := s.record(kind, note, u.source)
	rec.Proposed = u.staged.Pins
	return finish(rec, rep, s.land(ctx, u, ledger, rec, rep))
}

// land moves u's pins, fetches them and writes the consented approvals.
func (s *Session) land(ctx context.Context, u *update, ledger vet.Ledger, rec *history.Recorder, rep *Report) error {
	changes, err := fetch.ApplyPins(ctx, s.repo, core.SnapshotDir(s.home, s.repo), u.source, u.staged.Pins)
	for _, c := range changes {
		rep.Changes = append(rep.Changes, ChangeView{Kind: c.Kind, Path: c.Path, Old: c.Old, New: c.New})
	}
	if err != nil {
		return err
	}
	u.landed, rec.Step = true, history.StepVerify
	landed, err := sourceItems(s.repo, u.source)
	if err != nil {
		return err
	}
	date := time.Now().UTC().Format("2006-01-02")
	mismatch := 0
	for _, uc := range u.comps {
		if uc.change == ChangeRemoved {
			continue
		}
		id := componentID(uc.c)
		name := textfmt.EscapeLine(uc.c.Key()) + " (" + uc.c.Type.Dir() + ")"
		it, ok := landed[id]
		if !ok || it.Err != nil || it.Digest != uc.nxt {
			if uc.refused == "" {
				mismatch++
				rep.Lines = append(rep.Lines, name+": the fetched files differ from the reviewed ones; not approved")
			}
			continue
		}
		if u.consent[id] != uc.nxt || ledger.Approved(uc.nxt) {
			continue
		}
		e, err := it.EntryAt(s.repo, date)
		if err != nil {
			return err
		}
		if err := appendLedger(s.repo, e); err != nil {
			rec.Step = history.StepApprove
			return fmt.Errorf("record the approval of %s: %w", name, err)
		}
		ledger[uc.nxt], rec.Approved[id] = true, true
		rep.Lines = append(rep.Lines, "approved "+name+" "+uc.nxt)
	}
	if mismatch > 0 {
		return fmt.Errorf("%d component(s) landed with files that differ from the reviewed ones; they stay unapproved", mismatch)
	}
	return nil
}

// verifyStaged checks that the staged tree still holds exactly the
// components, with the digests, the check recorded: a file changed in
// the staging directory since then would otherwise be approved unseen.
func verifyStaged(u *update, staged map[string]vet.Item) error {
	for _, uc := range u.comps {
		if uc.change == ChangeRemoved {
			if _, ok := staged[componentID(uc.c)]; ok {
				return ErrStaleUpdate
			}
			continue
		}
		it, ok := staged[componentID(uc.c)]
		if !ok || (it.Err == nil) != (uc.refused == "") || it.Digest != uc.nxt {
			return ErrStaleUpdate
		}
	}
	return nil
}

// Close removes every staged update's temporary files. The session stays
// usable; its updates are gone.
func (s *Session) Close() {
	for _, u := range s.updates {
		s.dropUpdate(u)
	}
}
