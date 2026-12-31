package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
)

// Before a source is fetched, nobody knows what it brings. So a command names
// the source and says nothing that the fetch can change. The rest stays in
// sight: an error that no fetch solves, and what somebody did at a runtime.

// notFetched names the sources that are not here as sources.yml has them: one
// that is not there, as on a second computer, or one that changed in
// sources.yml or on the disk since the last fetch.
func notFetched(s *app.Session) []string {
	release, err := flock.AcquireShared(core.RepoLockPath(s.Home(), s.ConfigDir()))
	if err != nil { // the command that runs now can be the one that fetches
		return nil
	}
	defer release()
	stale, err := fetch.Stale(s.ConfigDir(), core.SnapshotDir(s.Home(), s.ConfigDir()))
	if err != nil { // the checks say why
		return nil
	}
	return stale
}

// fetchesFirst names the sources that the next install fetches, before it
// checks anything. It is empty when an error has to be solved before that: one
// that the fetch does not solve, such as a source without a pin.
func fetchesFirst(s *app.Session) []string {
	sources := slices.DeleteFunc(notFetched(s), func(name string) bool {
		return !slices.ContainsFunc(s.Sources(), func(src app.SourceView) bool { return src.Name == name && src.Pin != "" })
	})
	if len(sources) == 0 {
		return nil
	}
	f, err := finderFor(plan.Config{RepoRoot: s.ConfigDir()}, s.Home())
	if err != nil {
		return nil
	}
	solves := f.solvedBy(sources)
	if slices.ContainsFunc(f.once(s.Findings()), func(v app.FindingView) bool {
		return v.Level == check.LevelError && !v.Unselected && !solves(v)
	}) {
		return nil
	}
	return sources
}

// solvedBy tells of an error of the checks whether a fetch of sources can solve
// it: it is about a component of theirs, or about one that they can have.
func (f finder) solvedBy(sources []string) func(app.FindingView) bool {
	if len(sources) == 0 {
		return func(app.FindingView) bool { return false }
	}
	noPlan := f.solvable(sources)
	return func(v app.FindingView) bool {
		switch {
		case v.Gate == check.GateLock:
			return slices.Contains(sources, v.Path)
		case noPlan != "" && strings.HasSuffix(v.Message, noPlan):
			return true
		case v.Gate == check.GateCollision:
			return slices.ContainsFunc(f.comps, func(c components.Component) bool {
				return slices.Contains(sources, c.Origin) && installedName(c) == v.Path && strings.Contains(v.Message, c.Key())
			})
		}
		return slices.ContainsFunc(sources, func(name string) bool {
			return strings.HasPrefix(v.Path, filepath.Join(f.cfg.RepoRoot, "upstream", name)+string(filepath.Separator))
		})
	}
}

// solvable says why there is no plan, when a fetch of sources can solve that.
func (f finder) solvable(sources []string) string {
	_, err := validPlan(f.cfg, f.home)
	missing, theirs := components.UnknownError{}, components.OriginError{}
	switch {
	case errors.As(err, &missing):
		return missing.Error()
	case errors.As(err, &theirs) && slices.Contains(sources, theirs.Origin):
		return theirs.Error()
	}
	return ""
}

// toApprove counts what waits for a review now: the selected components that
// nobody approved, without those of the sources that are away.
func toApprove(s *app.Session, away []string) int {
	n := 0
	for _, c := range s.Components() {
		if c.Selected && c.Approval == app.ApprovalNeedsReview && !slices.Contains(away, c.Source) {
			n++
		}
	}
	return n
}

// waiting holds the sources that are not fetched yet.
type waiting struct {
	sources []string
	noPlan  bool // so everything seems to be dropped
}

// see is f, a file or a key of it that comes from origin, as far as it is known
// before the fetch what install does with it. It is false when only the fetch
// decides that: for what the sources bring, for a key that registers their
// hooks, and for a component that the config seems to have dropped, since all
// that a missing source brought looks like that. That somebody changed it there
// is known.
func (w waiting) see(origin string, it item, f file) (file, bool) {
	if len(w.sources) == 0 || f.fate == fateFine || it.removed {
		return f, true
	}
	theirs := it.registers || slices.Contains(w.sources, origin)
	if slices.Contains([]fate{fateDropped, fateGone, fateKept, fateOther, fateReplaced}, f.fate) {
		theirs = theirs || w.noPlan || slices.Contains([]string{kindSkill, kindAgent, kindHook}, it.kind)
	}
	if !theirs {
		return f, true
	}
	open := file{path: f.path, name: f.name, fate: fateOpen}
	switch f.fate {
	case fateEdited, fateKept, fateReplaced:
	case fateOther:
		open.says = "something else is in its place"
	case fateForeign:
		open.says = "another file is there, install can replace it"
		if it.kind == kindSetting {
			open.says = "another value is there, install can replace it"
		}
	default:
		return f, false
	}
	return open, true
}

// edits lists what somebody changed at the runtimes since the last install, for
// when there is no plan to compare with.
func (w waiting) edits(cfg plan.Config, home string) []item {
	f, err := foresee(cfg, home, nil)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(changes{home: home, waits: w}.items(f), func(it item) bool { return it.fate != fateOpen })
}
