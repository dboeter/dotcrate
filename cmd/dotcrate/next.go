package main

import (
	"slices"

	"github.com/dboeter/dotcrate/internal/app"
)

// nextAfter names the command to run after a verb, read fresh from the
// config, or nothing when nothing needs the user. A config that does not
// load gets none: the verb's own error says why.
func nextAfter(inv invocation, repo, home string) []hint {
	s, err := app.Load(repo, home)
	if err != nil {
		return nil
	}
	needs := s.Needs()
	if installsNothing(s) { // it only lacks DotCrate's own list of the skills
		needs = slices.DeleteFunc(slices.Clone(needs), func(n app.Need) bool { return n.Kind == app.NeedDrift })
	}
	if h := nextFor(inv.verb, inv.part, needs); h.command != "" {
		return []hint{h}
	}
	return nil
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
// need has no command (the verb already failed on it), is the verb just
// run, or is check after a verb that showed the errors. part: the verb did
// not do all it can (one source of several, a dry run), so it can still be
// followed by itself.
func nextFor(verb string, part bool, needs []app.Need) hint {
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
	if n.Command == "" || n.Command == "dotcrate "+verb && !part {
		return hint{}
	}
	switch {
	case n.Kind == app.NeedDrift && n.Command == "dotcrate import":
		return hint{n.Command, whoseLinks}
	case saysWhy[verb]:
		return hint{n.Command, reason(n)}
	}
	return hint{n.Command, ""}
}

// whoseLinks: install does not write through a link, and only the list of
// dotcrate import tells whose it is.
const whoseLinks = "says whose the links are"

func reason(n app.Need) string {
	switch n.Kind {
	case app.NeedCheck:
		return plural(n.Count, "error") + " " + agree(n.Count, "stops", "stop") + " the install"
	case app.NeedReview:
		return plural(n.Count, "component") + " " + agree(n.Count, "waits", "wait") + " for your approval"
	case app.NeedDrift:
		return plural(n.Count, "installed file") + " " + agree(n.Count, "differs", "differ") + " from the config"
	case app.NeedUnpinned:
		return plural(n.Count, "source") + " " + agree(n.Count, "is", "are") + " not pinned"
	}
	return n.Text
}
