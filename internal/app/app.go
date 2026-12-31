// Package app is the facade every interface (the TUI, the GUI's API
// server) drives: plain functions over plain structs, with no terminal or HTTP
// types. It reads the config, stages manifest edits in memory, and
// recomposes the plan and gates on every edit. It mutates only through
// the existing verbs (Run), the manifest writers (Save), Adopt (an own
// component file), Restore (a backup generation, through core), Import
// (a runtime's component into the config, through core), and Add
// (a new source, then fetch), under the same repo lock the CLI takes,
// and holds no lock between calls.
// Interfaces import this package instead of manifest, components, plan,
// check, core, or fetch.
package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

var (
	// ErrLocked: another dotcrate holds a conflicting repo or machine lock.
	// The error it wraps names the holder.
	ErrLocked = flock.ErrHeld
	// ErrUnsaved: Run refuses while manifest edits are staged, so core
	// never applies a plan that disagrees with the files on disk.
	ErrUnsaved = errors.New("staged manifest edits are unsaved: save or discard them first")
	// ErrChangedOnDisk: Save refuses because a manifest changed on disk
	// since the session read it.
	ErrChangedOnDisk = errors.New("manifest changed on disk since it was loaded: discard staged edits and retry")

	// ErrNotAdoptable: Adopt refuses a destination that is not a drifted
	// copy of an own component.
	ErrNotAdoptable = errors.New("not adoptable")
)

// ComponentType names a component type by its install.yml key.
type ComponentType string

const (
	Skills ComponentType = "skills"
	Agents ComponentType = "agents"
	Hooks  ComponentType = "hooks"
)

func (t ComponentType) internal() (components.Type, bool) {
	for _, ct := range components.Types {
		if ct.Dir() == string(t) {
			return ct, true
		}
	}
	return "", false
}

func typeOf(t components.Type) ComponentType { return ComponentType(t.Dir()) }

// RuntimeState is a component's state on one runtime.
type RuntimeState string

const (
	Included    RuntimeState = "included"     // the runtime's include list selects it
	Excluded    RuntimeState = "excluded"     // the list exists but leaves it out (exclude, or omitted from a literal list)
	NotSelected RuntimeState = "not-selected" // the runtime has no list for the type
	Unsupported RuntimeState = "unsupported"  // the runtime's adapter has no destination for the type
)

// ComponentView is one discovered component. Preview is the file to
// show for it: a skill's SKILL.md, an agent definition's own file.
//
// ID is the component's identity, "<type>/<origin>/<name>": unique where
// origin/name is not (a skill and an agent definition may share it),
// and unchanged by an override. Description is the frontmatter's, on one
// line, and empty when the preview file has none, cannot be read or is a
// link. The approval fields describe the files
// in the config now: Vendored components need an approval, and Approval
// says whether dotcrate.vetted holds their Digest (ApprovalOwn for own
// components). Selected says some runtime includes it. Update is
// ComponentUpdateAvailable or UpdateReviewed when a staged update (CheckUpdates)
// changes it, empty otherwise.
type ComponentView struct {
	ID          string
	Type        ComponentType
	Origin      string
	Name        string // as shipped
	Installed   string // after overrides
	Description string
	Preview     string
	Runtimes    map[string]RuntimeState
	Vendored    bool
	Source      string        // the directory under upstream/ its files resolve into; empty for own
	Pins        []string      // the commits dotcrate.lock holds for the sources.yml entries that provide its files; one, unless several entries fill the component
	Approval    ApprovalState // ApprovalOwn, ApprovalApproved, ApprovalNeedsReview or ApprovalRefused
	Refused     string        // why it can never be approved
	Digest      string
	Selected    bool
	Update      ComponentUpdateState
}

// RuntimeView is one runtime dotcrate can target and its staged selection.
type RuntimeView struct {
	Name      string
	Installed bool // its marker exists under HOME
	Types     []ComponentType
	Lists     map[ComponentType]ListView
}

// ListView is one include list: Mode "all" (minus Exclude), "list"
// (Names, in plan order), or "none" (no key). Preset names the preset
// the list comes from; it is empty for the runtime's own list.
type ListView struct {
	Mode    string
	Names   []string
	Exclude []string
	Preset  string
}

// PresetView is one preset of install.yml. Runtimes uses it, and Selects
// is the installed names its list picks, in plan order. Problem says why
// the list picks nothing valid (a name that no longer exists); for a
// preset no runtime uses, nothing else reports that.
type PresetView struct {
	Name     string
	List     ListView
	Runtimes []string
	Selects  []string
	Problem  string
}

// RecordView is one plan record: its canonical line plus attribution.
type RecordView struct {
	Line                         string
	Kind, Owner                  string
	Source, Destination          string
	ComponentID                  string // "<type>/<origin>/<name>", empty when no component decided the record
	Origin, Component, Installed string // empty for records no component decided
	Renderer                     string // render records only
}

// FindingView is one gate result. Unselected marks a content finding in
// a component no runtime selects: install skips that component, so the
// finding blocks no install (ADR 0014); dotcrate check still reports it.
type FindingView struct {
	Gate, Level, Path, Message string
	Unselected                 bool
}

// VerdictView is one status verdict with the attribution of the record
// that planned the destination.
//
// No record plans a STALE destination, so it has no Owner, Origin or
// Component. The path alone says whose it was: Runtime reads it, and a
// component's file has the Type and the Installed name it had there. A
// path no runtime reads has none of these: an older version, or another
// home directory, put a file there.
// ComponentID is then the component that has this name now, and empty
// when the config has none or several.
type VerdictView struct {
	Code, Owner, Destination     string
	Runtime                      string      // the runtime that reads the destination, empty when none does, as for DotCrate's own skill index
	Key, Reason                  string      // owned path of a settings file; why it is INVALID
	Link                         string      // the linked directory that makes it INVALID, when one does
	Action                       core.Action // what install does with a STALE one, else empty
	ComponentID                  string      // "<type>/<origin>/<name>", empty for a destination no component decides
	Type                         ComponentType
	Origin, Component, Installed string
	Edited                       bool // a DRIFTED file or key that somebody edited where it is installed
	Moved                        bool // a DRIFTED file or key for which the config has another content since the last install
	Removed                      bool // a MISSING key that install wrote: somebody took it out
	Rendered                     bool // a planned key that registers hook components, and is in no settings file of the config
	Adoptable                    bool // an Edited one whose edit Adopt can take back into the config
}

// String is the verdict as dotcrate status prints it, core.Verdict's format:
// code|owner|destination, then #key and |reason when set.
func (v VerdictView) String() string {
	return core.Verdict{Code: v.Code, Owner: v.Owner, Destination: v.Destination, Key: v.Key, Reason: v.Reason}.String()
}

// OverrideView is one install.yml override: origin/name → installed name.
type OverrideView struct {
	Key, Installed string
}

// SourceView is one sources.yml content entry. StagedRef is the unsaved
// ref, empty when none is staged; Pin is the SHA dotcrate.lock pins.
type SourceView struct {
	Name, ContentPath, URL, Ref, StagedRef, Pin, NewRootPath string
	IncludePaths                                             []string
	Unpinned                                                 bool // dotcrate.lock has no entry for it; what is no git repository has one without a Pin
}

// ChangeView is one change-report line from fetch or lock.
type ChangeView struct {
	Kind, Path, Old, New string
}

// Outcome is what an edit returns: the recomposed plan and gates.
type Outcome struct {
	Records  []RecordView
	Findings []FindingView
	PlanErr  string // why the staged config does not compose, if it does not
}

// cleanState holds the derived views of the last loaded clean manifests
// so Revert can undo an uncommitted draft in memory without acquiring a
// lock or reading disk.
type cleanState struct {
	resolved []components.Component
	content  []check.Finding
	records  []plan.Record
	planErr  error
	findings []check.Finding
	verdicts []core.Verdict
	sources  []manifest.Source
	pins     map[string]string
	digest   string
}

// Session is one open config: the bytes of its manifests as read, the
// staged draft, and everything derived from the draft. Its methods are
// not safe for concurrent use.
type Session struct {
	repo, home string

	origInstall, origSources []byte // as read; nil when the file is absent
	saved                    manifest.Install
	draft                    manifest.Install
	without                  []string          // the sources that Before leaves out
	refs                     map[string]string // staged refs by source

	resolved []components.Component
	content  []check.Finding // content gates: read on reload and Refresh, reused by edits
	records  []plan.Record
	planErr  error
	findings []check.Finding
	verdicts []core.Verdict
	sources  []manifest.Source
	pins     map[string]string
	clean    cleanState

	reviews map[string]review // what Vet showed, by the ID Approve takes

	// descriptions is each component's description by component ID, read
	// under the lock on every rescan.
	descriptions map[string]string

	// vetted is each vendored component's gate view by component ID and
	// ledger the approvals, both read under the lock on every rescan and
	// after an approval, so a view never hashes files without the lock.
	vetted    map[string]vet.Item
	ledger    vet.Ledger
	ledgerErr error
	// history is the source history at the last rescan. Only postponements
	// read it (history.go); a history that cannot be read has none.
	history history.Log

	// Staged updates survive reload, Revert and every manifest edit:
	// they are bound to their source's fingerprint, not to the session's
	// draft (updates.go).
	updates    map[string]*update   // by source
	updReviews map[string]updReview // what ReviewUpdate showed, by the ID MarkReviewed takes
	updFPs     map[string]string    // each source with an update: its fingerprint at the last rescan

	planDigest string

	tags *tagsRead // tags.yml as Tags last showed it; nil until read after a rescan (tags.go)
}

// Load opens the config at repoRoot for the user whose home is home. It
// holds the repo lock shared while it reads.
func Load(repoRoot, home string) (*Session, error) {
	s := &Session{repo: repoRoot, home: home}
	err := s.withLock(flock.AcquireShared, s.reload)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// ConfigDir is the config directory the session reads.
func (s *Session) ConfigDir() string { return s.repo }

// BackupDir is where install and uninstall keep what they replace or
// remove, under this home's state directory.
func (s *Session) BackupDir() string { return core.BackupRoot(s.home) }

// Home is the home directory destinations live under.
func (s *Session) Home() string { return s.home }

func (s *Session) withLock(acquire func(string) (func(), error), fn func() error) error {
	release, err := acquire(core.RepoLockPath(s.home, s.repo))
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

func readOptional(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// reload re-reads both manifests, drops staged edits, and recomposes.
// Callers hold the repo lock.
func (s *Session) reload() error {
	inst, err := readOptional(filepath.Join(s.repo, "install.yml"))
	if err != nil {
		return err
	}
	srcs, err := readOptional(filepath.Join(s.repo, "sources.yml"))
	if err != nil {
		return err
	}
	saved, err := manifest.ParseInstall(inst)
	if err != nil {
		return err
	}
	s.origInstall, s.origSources, s.saved = inst, srcs, saved
	s.draft, s.refs = cloneInstall(saved), nil
	return s.rescan()
}

// rescan re-runs the content gates over the component files, then
// recomposes. Callers hold the repo lock.
func (s *Session) rescan() error {
	content, err := check.Content(s.repo)
	if err != nil {
		return err
	}
	s.content = content
	s.tags = nil
	if err := s.readVetted(); err != nil {
		return err
	}
	if err := s.recompute(); err != nil {
		return err
	}
	return s.readDescriptions()
}

// readDescriptions reads what each component says it is for. A file it
// cannot read leaves the description empty: the content gates report that
// file. Callers hold the repo lock.
func (s *Session) readDescriptions() error {
	config, err := openConfig(s.repo)
	if err != nil {
		return err
	}
	defer config.close()
	s.descriptions = map[string]string{}
	for _, c := range s.resolved {
		t, err := config.open(c)
		if err != nil {
			continue
		}
		if d, _, ok := t.description(defaultSearchLimits.head); ok {
			s.descriptions[componentID(c)] = d.Text
		}
		_ = t.root.Close()
	}
	return nil
}

// cfg is the plan config over a copy of the draft.
func (s *Session) cfg() plan.Config {
	draft := cloneInstall(s.draft)
	return plan.Config{RepoRoot: s.repo, Install: &draft, Without: s.without}
}

// recompute derives components, plan, findings, and verdicts from the
// draft, reusing the content gates' findings (only the manifests can
// have changed). Callers hold the repo lock. A config that does not
// compose is not an error here: it is reported through PlanError and
// the gates.
func (s *Session) recompute() error {
	cfg := s.cfg()
	discovered, err := cfg.Discover()
	if err != nil {
		return err
	}
	resolved, rerr := components.Resolve(discovered, s.draft.Overrides)
	if rerr != nil {
		resolved, _ = components.Resolve(discovered, nil) // still list them, under shipped names
	}
	config, err := check.Config(cfg, s.home)
	if err != nil {
		return err
	}
	findings := append(slices.Clone(s.content), config...)
	records, planErr := plan.Compose(cfg, s.home)
	if planErr == nil {
		planErr = core.Validate(cfg, s.home, records)
	}
	var verdicts []core.Verdict
	if planErr == nil {
		verdicts, err = core.Status(cfg, s.home, records)
		if errors.As(err, new(*core.RecordError)) { // a component that cannot be rendered
			planErr = err
		} else if err != nil {
			return err
		}
	}
	if planErr != nil {
		records, verdicts = nil, nil
	}
	var sources []manifest.Source
	if s.origSources != nil {
		if sources, err = manifest.ParseSources(s.origSources); err != nil {
			return err
		}
	}
	pins, err := manifest.LoadLockPins(s.repo)
	if err != nil {
		return err
	}
	if err := manifest.MarkUnpinned(s.repo, sources); err != nil {
		return err
	}
	digest := ""
	if planErr == nil {
		digest = planDigest(cfg, records, verdicts)
	}
	s.planDigest = digest
	s.resolved, s.records, s.planErr, s.findings, s.verdicts = resolved, records, planErr, findings, verdicts
	s.sources, s.pins = sources, pins
	if len(s.Dirty()) == 0 {
		s.clean = cleanState{
			resolved: resolved, content: s.content, records: records,
			planErr: planErr, findings: findings, verdicts: verdicts,
			sources: sources, pins: pins, digest: digest,
		}
	}
	return nil
}

// Refresh re-reads the repository and recomposes. A clean session also
// re-reads the manifests; a dirty one keeps its draft and the bytes it
// was staged against, so Save still detects edits made meanwhile.
func (s *Session) Refresh() error {
	return s.withLock(flock.AcquireShared, func() error {
		if len(s.Dirty()) == 0 {
			return s.reload()
		}
		return s.rescan()
	})
}

// Discard drops staged edits and re-reads the manifests.
func (s *Session) Discard() error { return s.withLock(flock.AcquireShared, s.reload) }

// Revert drops staged edits and restores the derived views to the last
// loaded clean manifests in memory, without taking a lock or reading disk.
func (s *Session) Revert() {
	s.draft = cloneInstall(s.saved)
	s.refs = nil
	s.resolved = s.clean.resolved
	s.content = s.clean.content
	s.records = s.clean.records
	s.planErr = s.clean.planErr
	s.findings = s.clean.findings
	s.verdicts = s.clean.verdicts
	s.sources = s.clean.sources
	s.pins = s.clean.pins
	s.planDigest = s.clean.digest
}

// Components lists every discovered component, in discovery order.
func (s *Session) Components() []ComponentView {
	rts := adapters.Runtimes()
	out := make([]ComponentView, 0, len(s.resolved))
	for _, c := range s.resolved {
		v := ComponentView{
			ID:   componentID(c),
			Type: typeOf(c.Type), Origin: c.Origin, Name: c.Name, Installed: c.Installed,
			Description: s.descriptions[componentID(c)],
			Preview:     c.Path, Runtimes: map[string]RuntimeState{},
		}
		switch c.Type {
		case components.Skill:
			v.Preview = filepath.Join(c.Path, "SKILL.md")
		case components.Hook:
			v.Preview = filepath.Join(c.Path, "HOOK.md")
		}
		for _, rt := range rts {
			v.Runtimes[rt.Name] = s.state(rt, c)
			v.Selected = v.Selected || v.Runtimes[rt.Name] == Included
		}
		s.approvalOf(&v)
		out = append(out, v)
	}
	return out
}

func (s *Session) state(rt adapters.Runtime, c components.Component) RuntimeState {
	return stateIn(s.draft, rt, c)
}

// stateIn is c's state on rt under the include lists of inst.
func stateIn(inst manifest.Install, rt adapters.Runtime, c components.Component) RuntimeState {
	if !rt.Supports(c.Type) {
		return Unsupported
	}
	l := includeList(inst.Runtimes[rt.Name], c.Type)
	switch {
	case !l.Selected() && l.Names == nil:
		return NotSelected
	case l.All && !slices.Contains(l.Exclude, c.Installed):
		return Included
	case !l.All && slices.Contains(l.Names, c.Installed):
		return Included
	}
	return Excluded
}

// Runtimes lists every runtime dotcrate can target, sorted by name, with its
// staged include lists.
func (s *Session) Runtimes() []RuntimeView {
	var out []RuntimeView
	for _, rt := range adapters.Runtimes() {
		v := RuntimeView{Name: rt.Name, Installed: rt.Installed(s.home), Lists: map[ComponentType]ListView{}}
		for _, t := range components.Types {
			if rt.Supports(t) {
				v.Types = append(v.Types, typeOf(t))
			}
			v.Lists[typeOf(t)] = listView(includeList(s.draft.Runtimes[rt.Name], t))
		}
		out = append(out, v)
	}
	return out
}

func listView(l manifest.IncludeList) ListView {
	v := ListView{Mode: "none", Preset: l.Preset}
	switch {
	case l.All:
		v.Mode, v.Exclude = "all", slices.Clone(l.Exclude)
	case l.Names != nil:
		v.Mode, v.Names = "list", slices.Clone(l.Names)
	}
	return v
}

// Presets lists the staged presets, sorted by name.
func (s *Session) Presets() []PresetView {
	var out []PresetView
	for _, name := range slices.Sorted(maps.Keys(s.draft.Presets)) {
		l := s.draft.Presets[name]
		v := PresetView{Name: name, List: listView(l), Runtimes: s.draft.PresetRuntimes(name)}
		selected, err := components.Select(s.resolved, components.Skill, l)
		if err != nil {
			v.Problem = err.Error()
		}
		for _, c := range selected {
			v.Selects = append(v.Selects, c.Installed)
		}
		out = append(out, v)
	}
	return out
}

func attributionID(from plan.Attribution) string {
	if from.Type == "" || from.Component == "" {
		return ""
	}
	return from.Type + "/" + from.Origin + "/" + from.Component
}

// Records is the plan the staged config composes; empty when it does
// not compose (see PlanError).
func (s *Session) Records() []RecordView {
	out := make([]RecordView, len(s.records))
	for i, r := range s.records {
		out[i] = RecordView{
			Line: r.Line(), Kind: r.Kind, Owner: r.Owner, Source: r.Source, Destination: r.Destination,
			ComponentID: attributionID(r.From),
			Origin:      r.From.Origin, Component: r.From.Component, Installed: r.From.Installed,
			Renderer: r.Renderer,
		}
	}
	return out
}

// PlanError says why the staged config does not compose or validate,
// or is empty.
func (s *Session) PlanError() string {
	if s.planErr == nil {
		return ""
	}
	return s.planErr.Error()
}

// Findings are the gates' results over the staged config.
func (s *Session) Findings() []FindingView {
	out := findingViews(s.findings)
	var unselected []string
	for _, c := range s.resolved {
		if !s.selected(c) {
			unselected = append(unselected, c.Path)
		}
	}
	for i, f := range out {
		if !contentGate(f.Gate) {
			continue
		}
		out[i].Unselected = slices.ContainsFunc(unselected, func(dir string) bool {
			return f.Path == dir || strings.HasPrefix(f.Path, dir+string(filepath.Separator))
		})
	}
	return out
}

// selected reports whether install.yml selects c for some runtime.
func (s *Session) selected(c components.Component) bool {
	return slices.ContainsFunc(adapters.Runtimes(), func(rt adapters.Runtime) bool { return s.state(rt, c) == Included })
}

// contentGate reports whether gate reads component files, the gates
// install runs only over selected components (check.ForInstall).
func contentGate(gate string) bool {
	switch gate {
	case check.GateJunk, check.GateStructural, check.GateStatic, check.GateInjection:
		return true
	}
	return false
}

func findingViews(fs []check.Finding) []FindingView {
	out := make([]FindingView, len(fs))
	for i, f := range fs {
		out[i] = FindingView{Gate: f.Gate, Level: f.Level, Path: f.Path, Message: f.Message}
	}
	return out
}

// Status is one verdict per planned destination plus STALE ones, for
// the staged plan: what install would change once the draft is saved.
func (s *Session) Status() []VerdictView {
	by := map[string]plan.Record{}
	for _, r := range s.records {
		by[filepath.Clean(r.Destination)] = r
	}
	out := make([]VerdictView, len(s.verdicts))
	for i, v := range s.verdicts {
		rec := by[v.Destination]
		from := rec.From
		out[i] = VerdictView{
			Code: v.Code, Owner: v.Owner, Destination: v.Destination, Key: v.Key, Reason: v.Reason, Link: v.Link, Action: v.Action,
			ComponentID: attributionID(from), Type: ComponentType(from.Type),
			Origin: from.Origin, Component: from.Component, Installed: from.Installed,
			Edited: v.Edited, Moved: v.Moved, Removed: v.Removed, Rendered: v.Rendered, Adoptable: v.Edited && !v.Moved && adoptable(rec),
		}
		switch v.Owner {
		case "":
			s.attributeStale(&out[i])
		case "shared": // the skill index, which no runtime owns
		default:
			out[i].Runtime = v.Owner
		}
	}
	return out
}

// attributeStale says whose a destination without a record was, from the
// path: every runtime has directories of its own.
func (s *Session) attributeStale(v *VerdictView) {
	at, ok := adapters.PlaceOf(s.home, v.Destination)
	if !ok {
		return
	}
	v.Runtime = at.Runtime
	if at.Name == "" {
		return
	}
	v.Type, v.Installed = typeOf(at.Type), at.Name
	for _, c := range s.resolved {
		if c.Type != at.Type || c.Installed != at.Name {
			continue
		}
		if v.ComponentID != "" {
			v.ComponentID = ""
			return
		}
		v.ComponentID = componentID(c)
	}
}

// Overrides lists the staged overrides, sorted by key.
func (s *Session) Overrides() []OverrideView {
	var out []OverrideView
	for _, k := range slices.Sorted(maps.Keys(s.draft.Overrides)) {
		out = append(out, OverrideView{Key: k, Installed: s.draft.Overrides[k]})
	}
	return out
}

// Sources lists sources.yml's upstream entries in file order.
func (s *Session) Sources() []SourceView {
	out := make([]SourceView, len(s.sources))
	for i, src := range s.sources {
		out[i] = SourceView{
			Name: src.Name, ContentPath: src.ContentPath, URL: src.URL, Ref: src.Ref,
			StagedRef: s.refs[src.Name], Pin: s.pins[path.Join("upstream", src.ContentPath)], Unpinned: src.Unpinned,
			NewRootPath: src.NewRootPath, IncludePaths: slices.Clone(src.IncludePaths),
		}
	}
	return out
}

// Dirty names the manifests with staged edits.
func (s *Session) Dirty() []string {
	var out []string
	if next, err := manifest.SaveInstall(s.origInstall, s.draft); err != nil || !bytes.Equal(next, s.origInstall) {
		out = append(out, "install.yml")
	}
	if len(s.refs) > 0 {
		out = append(out, "sources.yml")
	}
	return out
}

// Pending diffs each dirty manifest on disk against what Save writes.
func (s *Session) Pending() ([]FileDiff, error) {
	next, err := s.nextBytes()
	if err != nil {
		return nil, err
	}
	var out []FileDiff
	for _, f := range []struct {
		name       string
		orig, next []byte
	}{{"install.yml", s.origInstall, next[0]}, {"sources.yml", s.origSources, next[1]}} {
		if !bytes.Equal(f.orig, f.next) {
			out = append(out, diffFile(f.name, f.orig, f.next, f.orig != nil, true))
		}
	}
	return out, nil
}

// nextBytes is what Save writes for install.yml and sources.yml.
func (s *Session) nextBytes() ([2][]byte, error) {
	inst, err := manifest.SaveInstall(s.origInstall, s.draft)
	if err != nil {
		return [2][]byte{}, err
	}
	srcs := s.origSources
	if len(s.refs) > 0 {
		if srcs, err = manifest.SetSourceRefs(s.origSources, s.refs); err != nil {
			return [2][]byte{}, err
		}
	}
	return [2][]byte{inst, srcs}, nil
}

// atomicWrite is writeAtomic; tests replace it to inject a partial Save failure.
var atomicWrite = writeAtomic

// Save writes the staged manifests, holding the repo lock exclusively.
// It refuses with ErrChangedOnDisk when either file changed since the
// session read it, and writes each file through a temp file and rename.
func (s *Session) Save() error {
	if len(s.Dirty()) == 0 {
		return nil
	}
	return s.withLock(flock.Acquire, func() error {
		for _, f := range []struct {
			name string
			orig []byte
		}{{"install.yml", s.origInstall}, {"sources.yml", s.origSources}} {
			cur, err := readOptional(filepath.Join(s.repo, f.name))
			if err != nil {
				return err
			}
			if !bytes.Equal(cur, f.orig) || (cur == nil) != (f.orig == nil) {
				return fmt.Errorf("%s: %w", f.name, ErrChangedOnDisk)
			}
		}
		next, err := s.nextBytes()
		if err != nil {
			return err
		}
		if !bytes.Equal(next[0], s.origInstall) {
			if err := atomicWrite(filepath.Join(s.repo, "install.yml"), next[0]); err != nil {
				return err
			}
			// If sources.yml then fails to write, install.yml is already on
			// disk: advance origInstall, saved, and clean so a retry does not
			// report ErrChangedOnDisk and Revert keeps the saved install state.
			s.origInstall = next[0]
			s.saved = cloneInstall(s.draft)
			s.clean = cleanState{
				resolved: s.resolved, content: s.content, records: s.records,
				planErr: s.planErr, findings: s.findings, verdicts: s.verdicts,
				sources: s.sources, pins: s.pins, digest: s.planDigest,
			}
		}
		if !bytes.Equal(next[1], s.origSources) {
			if err := atomicWrite(filepath.Join(s.repo, "sources.yml"), next[1]); err != nil {
				return err
			}
		}
		return s.reload()
	})
}

// writeAtomic replaces path's content through a temp file and rename.
// A symlinked manifest (a dotfiles setup) is written at its target, so
// the link survives, and an existing file keeps its mode.
func writeAtomic(path string, data []byte) error {
	mode := fs.FileMode(0o644)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode = fi.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

func cloneInstall(in manifest.Install) manifest.Install {
	out := manifest.Install{Overrides: maps.Clone(in.Overrides), Runtimes: map[string]manifest.Runtime{}, Presets: manifest.Presets{}, Awaits: in.Awaits}
	for k, rt := range in.Runtimes {
		out.Runtimes[k] = rt.Clone()
	}
	for k, l := range in.Presets {
		out.Presets[k] = l.Clone()
	}
	if out.Overrides == nil {
		out.Overrides = map[string]string{}
	}
	return out
}

// includeList and setIncludeList reach a runtime's list for t by its
// install.yml key; t comes from discovery or target, so it always has
// one.
func includeList(rt manifest.Runtime, t components.Type) manifest.IncludeList {
	l, ok := rt.List(t.Dir())
	if !ok {
		panic("no install.yml key for component type " + string(t))
	}
	return l
}

func setIncludeList(rt *manifest.Runtime, t components.Type, l manifest.IncludeList) {
	if !rt.SetList(t.Dir(), l) {
		panic("no install.yml key for component type " + string(t))
	}
}
