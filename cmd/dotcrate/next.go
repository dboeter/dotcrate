package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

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
		noPlan := slices.ContainsFunc(needs, func(n app.Need) bool { return n.Kind == app.NeedPlan })
		n := toApprove(s, first)
		if n == 0 || noPlan { // a review of everything needs a plan
			return []hint{fetchHint(first)}
		}
		// install refuses those, also once it has fetched
		needs = []app.Need{{Kind: app.NeedReview, Count: n, Command: "dotcrate review"}}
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

// notFetched names the sources that are not here as sources.yml has them: one
// that is not there, as on a second computer, or one that changed in
// sources.yml or on the disk since the last fetch. What they have is unknown.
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

// toFetch is the part of notFetched that the next install fetches, before it
// checks anything. It does not fetch one without a pin.
func toFetch(s *app.Session) []string {
	return slices.DeleteFunc(notFetched(s), func(name string) bool {
		return !slices.ContainsFunc(s.Sources(), func(src app.SourceView) bool { return src.Name == name && src.Pin != "" })
	})
}

// fetchesFirst is toFetch when only that is next, although the checks can have
// found errors: what a source has, and which names the config has, is clear
// once install has fetched.
func fetchesFirst(s *app.Session) []string {
	sources := toFetch(s)
	if slices.ContainsFunc(s.Findings(), func(v app.FindingView) bool {
		switch v.Gate {
		case check.GatePlan, check.GateCollision, check.GateOverride:
			return false
		case check.GateLock:
			return !slices.Contains(sources, v.Path)
		}
		return v.Level == check.LevelError && !v.Unselected && !inSources(sources, s.ConfigDir(), v.Path)
	}) {
		return nil
	}
	return sources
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

// inSources reports whether path is in what one of sources has in upstream/.
func inSources(sources []string, repo, path string) bool {
	return slices.ContainsFunc(sources, func(name string) bool {
		return strings.HasPrefix(path, filepath.Join(repo, "upstream", name)+string(filepath.Separator))
	})
}

// unsettled reports whether only the fetch of sources tells what becomes of a
// file of it, which comes from origin. That is so for what they bring, for a
// key that registers their hooks, and for a component that the config seems to
// have dropped: when a source is gone, that is all that it brought. An install
// that replaces work of the user does so in any case.
func unsettled(sources []string, origin string, it item, f fate) bool {
	if len(sources) == 0 || f == fateFine || f == fateEdited || f == fateForeign {
		return false
	}
	dropped := slices.Contains([]fate{fateDropped, fateKept, fateOther, fateReplaced, fateGone}, f)
	return it.registers || slices.Contains(sources, origin) || dropped && slices.Contains([]string{kindSkill, kindAgent, kindHook}, it.kind)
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
