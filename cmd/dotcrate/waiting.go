package main

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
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
// fetched all that it lacks. A source without any pin is an error of the checks,
// and fetchHint knows one that has a pin for a part of it.
func refuses(needs []app.Need) bool {
	return slices.ContainsFunc(needs, func(n app.Need) bool {
		return n.Kind != app.NeedUnpinned && (n.Kind != app.NeedDrift || n.Command != "dotcrate install")
	})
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

// coming is what a fetch can still bring each runtime, by its lists in
// install.yml. It is empty when install fetches nothing first.
type coming map[string]manifest.Runtime

func stillToCome(cfg plan.Config) coming {
	inst, err := cfg.LoadInstall()
	if err != nil || len(cfg.Without) == 0 {
		return nil
	}
	return inst.Runtimes
}

// has reports whether it can be a component that the fetch brings.
func (c coming) has(it item) bool {
	l, _ := c[it.where].List(it.kind)
	return l.Awaited(it.name)
}

// hooks reports whether the fetch can bring runtime a hook.
func (c coming) hooks(runtime string) bool {
	l, _ := c[runtime].List(kindHook)
	return l.AwaitsAny()
}

// keys reports whether such a hook has a key for the settings file at path.
func (c coming) keys(home, path string) bool {
	at, _ := adapters.PlaceOf(home, path)
	return at.Hooks && c.hooks(at.Runtime)
}

// before is f, a file or a key of it, as far as it is known what install does
// with it. That is false for what only the fetch decides: a component that can
// come, since all that a source brought looks dropped without it, and a key that
// registers hooks, since one that comes can be in it too. That somebody changed
// it there is known.
func (c coming) before(it item, f file) (file, bool) {
	dropped := slices.Contains([]fate{fateDropped, fateGone, fateKept, fateOther, fateReplaced}, f.fate)
	waits := dropped && c.has(it) || it.registers && !it.removed && c.hooks(it.where)
	if !waits || f.fate == fateFine {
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
