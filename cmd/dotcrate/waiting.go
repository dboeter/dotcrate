package main

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
)

// Before a source is fetched, nobody knows what it brings. So a command names
// the source, and for the rest goes by the config without it
// (plan.Config.Before): then it says nothing that the fetch can change.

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

// known is the config of s without the sources that are not fetched, and those.
func known(s *app.Session) (app.ConfigView, []string) {
	waits := notFetched(s)
	v, err := s.Before(waits)
	if err != nil { // a command that runs now holds the lock
		v, _ = s.Before(nil)
		return v, nil
	}
	return v, waits
}

// fetchesFirst names those of waits that the next install fetches. It is empty
// when an error has to be solved before that, such as a source without a pin.
func fetchesFirst(v app.ConfigView, waits []string) []string {
	if slices.ContainsFunc(v.Needs, func(n app.Need) bool { return n.Kind == app.NeedPlan || n.Kind == app.NeedCheck }) {
		return nil
	}
	return waits
}

// refuses reports whether install stops for one of needs, also when it has
// fetched all that it lacks.
func refuses(needs []app.Need) bool {
	return slices.ContainsFunc(needs, func(n app.Need) bool { return n.Kind != app.NeedDrift || n.Command != "dotcrate install" })
}

// toApprove counts what waits for a review now.
func toApprove(v app.ConfigView) int {
	n := 0
	for _, c := range v.Components {
		if c.Selected && c.Approval == app.ApprovalNeedsReview {
			n++
		}
	}
	return n
}

// awaited is a line for each of sources that found has no error about.
func awaited(repo string, sources []string, found []app.FindingView) []item {
	var out []item
	for _, name := range sources {
		if slices.ContainsFunc(found, func(v app.FindingView) bool { return v.Gate == check.GateLock && v.Path == name }) {
			continue
		}
		why := "changed since the last fetch"
		if fi, err := os.Stat(filepath.Join(repo, "upstream", name)); err != nil || !fi.IsDir() {
			why = "not fetched yet"
		}
		out = append(out, item{kind: kindSource, name: name, what: plain(name), mark: attention, why: dim(why), odd: true})
	}
	return out
}

// beforeFetch is f, a file or a key of it, as far as it is known what install
// does with it. When install fetches first, that is false for what only the
// fetch decides: a component that the config seems to have dropped, since all
// that a source brought looks like that without it, and a key that registers
// hooks, since those of a source can be in it too. That somebody changed it
// there is known.
func beforeFetch(fetches bool, it item, f file) (file, bool) {
	dropped := slices.Contains([]fate{fateDropped, fateGone, fateKept, fateOther, fateReplaced}, f.fate) &&
		slices.Contains([]string{kindSkill, kindAgent, kindHook}, it.kind)
	if !fetches || f.fate == fateFine || it.removed || !dropped && !it.registers {
		return f, true
	}
	open := file{path: f.path, name: f.name, fate: fateOpen}
	switch f.fate {
	case fateEdited, fateKept, fateReplaced:
	case fateOther:
		open.says = "something else is in its place"
	case fateForeign:
		open.says = "another value is there, install can replace it"
	default:
		return f, false
	}
	return open, true
}
