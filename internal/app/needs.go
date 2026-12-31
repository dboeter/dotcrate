package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// Need kinds, most urgent first: the order Needs returns them in.
const (
	NeedUnsaved  = "unsaved"  // staged edits wait for a save
	NeedPlan     = "plan"     // the staged config does not compose
	NeedCheck    = "check"    // check errors block install
	NeedReview   = "review"   // vendored components wait for approval
	NeedDrift    = "drift"    // installed files differ from the plan
	NeedUnpinned = "unpinned" // sources the lock does not pin
)

// Need is one thing the operator has to do next. Text is one sentence
// without a final period that names no command or key, so each
// interface adds its own; Command is the CLI command that does it, or
// empty when no command does (a save, a manifest fix, something in the way
// of an install).
type Need struct {
	Kind    string
	Count   int
	Text    string
	Command string
}

// Needs lists what the operator has to do next, most urgent first, for
// the staged config. Every interface reads this one list: the TUI's
// Overview, the GUI's next step (State.Needs), the CLI's next-step line.
func (s *Session) Needs() []Need {
	return NeedsOf(s.Dirty(), s.PlanError(), s.Findings(), s.Status(), s.Sources())
}

// NeedsOf is Needs over views an interface already holds, so it can
// recompute the list without another facade call.
func NeedsOf(dirty []string, planErr string, findings []FindingView, verdicts []VerdictView, sources []SourceView) []Need {
	var out []Need
	if len(dirty) > 0 {
		out = append(out, Need{NeedUnsaved, len(dirty), "Staged edits in " + strings.Join(dirty, ", ") + " are not saved", ""})
	}
	if planErr != "" {
		out = append(out, Need{NeedPlan, 1, "The staged config does not compose", ""})
	}
	errs, waiting := 0, 0
	for _, f := range findings {
		switch {
		case f.Level == check.LevelError && !f.Unselected:
			errs++
		case f.Gate == check.GateVetted:
			waiting++
		}
	}
	if errs > 0 {
		out = append(out, Need{NeedCheck, errs, textfmt.Plural(errs, "check error") + " " + agree(errs, "blocks", "block") + " install", "dotcrate check"})
	}
	if waiting > 0 {
		out = append(out, Need{NeedReview, waiting, textfmt.Plural(waiting, "vendored component") + " " + agree(waiting, "awaits", "await") + " approval", "dotcrate review"})
	}
	if n, parts := drift(verdicts); n > 0 {
		need := Need{NeedDrift, n, fmt.Sprintf("%s %s from the plan: %s", textfmt.Plural(n, "installed file"), agree(n, "differs", "differ"), strings.Join(parts, ", ")), "dotcrate install"}
		if links := linksInTheWay(verdicts); links > 0 {
			// install would refuse; the listing says whose the links are
			need.Text += "; " + textfmt.Plural(links, "link") + " in the way"
			need.Command = "dotcrate import"
		} else if slices.ContainsFunc(verdicts, func(v VerdictView) bool { return v.Code == "INVALID" || v.Action == core.ActionRefuse }) {
			need.Command = "" // install would refuse; the user repairs it by hand
		}
		out = append(out, need)
	}
	unpinned := 0
	for _, src := range sources {
		if src.Pin == "" {
			unpinned++
		}
	}
	if unpinned > 0 {
		out = append(out, Need{NeedUnpinned, unpinned, textfmt.Plural(unpinned, "source") + " " + agree(unpinned, "is", "are") + " not pinned", "dotcrate update"})
	}
	return out
}

// drift counts the verdicts that are not OK and names them per code.
func drift(verdicts []VerdictView) (int, []string) {
	c, n := map[string]int{}, 0
	for _, v := range verdicts {
		if v.Code != "OK" {
			c[v.Code]++
			n++
		}
	}
	var parts []string
	for _, code := range []string{"MISSING", "DRIFTED", "INVALID", "STALE"} {
		if c[code] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c[code], strings.ToLower(code)))
		}
	}
	return n, parts
}

// linksInTheWay counts the linked directories that install refuses to write
// through.
func linksInTheWay(verdicts []VerdictView) int {
	links := map[string]bool{}
	for _, v := range verdicts {
		if v.Link != "" {
			links[v.Link] = true
		}
	}
	return len(links)
}

// agree picks the singular or plural form for n.
func agree(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
