package main

import (
	"errors"
	"slices"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
)

// nextAfter names the command to run after a verb, read fresh from the
// config, or nothing when nothing needs the user. The verb itself can have
// gone well with a config that does not load.
func nextAfter(inv invocation, repo, home string) []hint {
	s, err := app.Load(repo, home)
	switch {
	case errors.Is(err, flock.ErrHeld): // by a command that runs now
		return nil
	case err != nil: // the config or the record of the last install: status needs both
		return []hint{{"dotcrate status", whatStops}}
	}
	needs := s.Needs()
	if installsNothing(s) { // it only lacks DotCrate's own list of the skills
		needs = slices.DeleteFunc(slices.Clone(needs), func(n app.Need) bool { return n.Kind == app.NeedDrift })
	}
	if first := fetchesFirst(s); len(first) > 0 && inv.verb != "install" {
		return []hint{fetchHint(first)}
	}
	if h := nextFor(inv.verb, inv.part, needs); h.command != "" {
		return []hint{h}
	}
	return nil
}

// fetchHint is the next step when the config is ahead of what is here.
func fetchHint(sources []string) hint {
	return hint{"dotcrate install", "fetches " + some(sources, "source") + " first"}
}

// toFetch names the sources that the next install fetches before it checks
// anything: one that is not there, as on a second computer, or one that
// changed in sources.yml or on the disk since the last fetch.
func toFetch(s *app.Session) []string {
	release, err := flock.AcquireShared(core.RepoLockPath(s.Home(), s.ConfigDir()))
	if err != nil { // the command that runs now can be the one that fetches
		return nil
	}
	defer release()
	stale, err := fetch.Stale(s.ConfigDir(), core.SnapshotDir(s.Home(), s.ConfigDir()))
	if err != nil { // the checks say why
		return nil
	}
	return slices.DeleteFunc(stale, func(name string) bool { // install does not fetch one without a pin
		return !slices.ContainsFunc(s.Sources(), func(src app.SourceView) bool { return src.Name == name && src.Pin != "" })
	})
}

// fetchesFirst is toFetch when only that is next, although the checks can have
// found errors: which names the config has is clear once every source is there.
func fetchesFirst(s *app.Session) []string {
	missing := toFetch(s)
	if slices.ContainsFunc(s.Findings(), func(v app.FindingView) bool {
		switch v.Gate {
		case check.GatePlan, check.GateCollision, check.GateOverride:
			return false
		case check.GateLock:
			return !slices.Contains(missing, v.Path)
		}
		return v.Level == check.LevelError && !v.Unselected
	}) {
		return nil
	}
	return missing
}

// installsNothing reports whether the config installs nothing, and nothing
// of an earlier install is left to remove.
func installsNothing(s *app.Session) bool {
	return !slices.ContainsFunc(s.Status(), func(v app.VerdictView) bool { return v.Owner != "shared" })
}

// saysErrors names the verbs whose own output holds the errors of the
// checks, or names the fix.
var saysErrors = map[string]bool{"check": true, "install": true, "add": true, "status": true}

// saysWhy names the verbs whose output does not show what is left to do, so
// that the next step needs its reason.
var saysWhy = map[string]bool{"check": true, "history": true}

// nextFor names the most urgent need's command. It stays silent when that
// need has no command and the verb said already what is wrong, when it is
// the verb just run, or is check after a verb that showed the errors. part:
// the verb did not do all it can (one source of several, a dry run), so it
// can still be followed by itself.
func nextFor(verb string, part bool, needs []app.Need) hint {
	// why there is no plan is an error to the checks too
	needs = slices.DeleteFunc(slices.Clone(needs), func(n app.Need) bool { return n.Kind == app.NeedPlan })
	if len(needs) == 0 {
		return hint{}
	}
	n := needs[0]
	if n.Kind == app.NeedCheck && saysErrors[verb] {
		// a source without a pin is an error too, with a command that solves it
		for _, m := range needs {
			if m.Kind == app.NeedUnpinned {
				return hint{m.Command, ""}
			}
		}
		return hint{}
	}
	if n.Kind == app.NeedDrift && n.Command == "" && verb != "status" && verb != "install" {
		return hint{"dotcrate status", inTheWayOfInstall}
	}
	if n.Command == "" || n.Command == "dotcrate "+verb && !part {
		return hint{}
	}
	switch {
	case n.Kind == app.NeedCheck:
		return hint{n.Command, whatStops}
	case n.Kind == app.NeedDrift && n.Command == "dotcrate import":
		return hint{n.Command, whoseLinks}
	case saysWhy[verb]:
		return hint{n.Command, reason(n)}
	}
	return hint{n.Command, ""}
}

// whatStops: the config has an error that the verb did not show.
const whatStops = "says what stops the install"

// whoseLinks: install does not write through a link, and only the list of
// dotcrate import tells whose it is.
const whoseLinks = "says whose the links are"

// inTheWayOfInstall: the user repairs it by hand, and status says what it is.
const inTheWayOfInstall = "says what is in the way of dotcrate install"

func reason(n app.Need) string {
	switch n.Kind {
	case app.NeedCheck:
		return "an error in the config stops the install"
	case app.NeedReview:
		return plural(n.Count, "component") + " " + agree(n.Count, "waits", "wait") + " for your approval"
	case app.NeedDrift:
		return "what is installed differs from the config"
	case app.NeedUnpinned:
		return plural(n.Count, "source") + " " + agree(n.Count, "is", "are") + " not pinned"
	}
	return n.Text
}
