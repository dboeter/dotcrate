package main

import (
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
)

// runtimesCommand is dotcrate status --runtimes: whether each runtime reads
// what dotcrate installs for it. It is a report of its own, so nothing in
// it counts as drift or fails --strict, and it exits 0 whatever it finds.
func runtimesCommand(verbose bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		diags, err := s.Diagnose()
		if err != nil {
			return screen{}, refusePlan(cfg, home, "Nothing checked, ", err, verbose)
		}
		if len(diags) == 0 {
			f, err := finderFor(cfg, home)
			return f.nothingYet(fetchesFirst(known(s))), err
		}
		return runtimesScreen(home, diags, verbose), nil
	}
}

func runtimesScreen(home string, diags []app.DiagnosticView, verbose bool) screen {
	var s screen
	var rows []row
	var why [][]text
	n := map[string]int{}
	untested := false
	for _, d := range diags {
		n[d.State]++
		noTest := d.State == adapters.DiagUntested && d.Path == ""
		untested = untested || noTest
		m, words := found(d)
		cell := mark(m) + " " + plain(words)
		if last := len(rows) - 1; last >= 0 && rows[last].what == plain(d.Runtime) {
			rows[last].where += "   " + cell
		} else {
			rows = append(rows, row{what: plain(d.Runtime), where: cell})
		}
		if !noTest && (verbose || m == attention) {
			why = append(why, evidence(home, m, d))
		}
	}
	ignored, failed := n[adapters.DiagIgnored], n[adapters.DiagFailed]
	var bad []string
	if ignored > 0 {
		bad = append(bad, plural(ignored, "installed file")+" "+agree(ignored, "is", "are")+" ignored")
	}
	if failed > 0 {
		bad = append(bad, plural(failed, "file")+" could not be checked")
	}
	s.head = answer(fine, "No ignored files found")
	if len(bad) > 0 {
		s.head = answer(attention, strings.Join(bad, ", "))
	}
	s.add(table(rows, false)...)
	for _, w := range why {
		s.add(w...)
	}
	if untested {
		s.add(dim("  ? = DotCrate has no test for it yet"))
	}
	return s
}

// found is the mark of what a runtime was asked about, and what that is.
func found(d app.DiagnosticView) (m, words string) {
	words = d.Contents
	if d.Path != "" {
		words = filepath.Base(d.Path)
	}
	switch d.State {
	case adapters.DiagRead:
		return fine, words
	case adapters.DiagIgnored, adapters.DiagFailed:
		return attention, words
	case adapters.DiagUnavailable:
		return unknown, words + " (the program is not on PATH)"
	case adapters.DiagUntested:
		if d.Path != "" {
			return unknown, words + " (missing or empty)"
		}
	}
	return unknown, words
}

// evidence is why the answer is what it is, and what to do about it.
func evidence(home, m string, d app.DiagnosticView) []text {
	about := d.Runtime
	if d.Path != "" {
		about = tilde(home, d.Path)
	}
	out := []text{"  " + mark(m) + " " + plain(about)}
	for _, l := range []string{d.Evidence, d.Next} {
		if l != "" {
			out = append(out, "    "+plain(shortened(home, l)))
		}
	}
	return out
}
