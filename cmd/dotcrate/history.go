package main

import (
	"io"
	"os"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// historyCommand is dotcrate history [<source>]: the recorded changes of
// one source, or of every one, newest first. The facade takes the lock.
func historyCommand(source string) command {
	return func(cfg plan.Config, home string) error {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return err
		}
		views, err := s.History(source)
		if err != nil {
			return err
		}
		return printHistory(os.Stdout, os.Stderr, views)
	}
}

// printHistory writes one block per recorded run: the source, time, what
// ran and how it ended, the pins, each changed component and the reason.
func printHistory(out, warn io.Writer, views []app.HistoryView) error {
	w, e := &errWriter{w: out}, &errWriter{w: warn}
	if len(views) > 0 {
		if p := views[0].Problem; p != "" {
			e.printf("warning: the source history cannot be read: %s\n", p)
		}
		if n := views[0].Unreadable; n > 0 {
			e.printf("warning: %s of the source history cannot be read and not shown\n", textfmt.Plural(n, "line"))
		}
	}
	for _, v := range views {
		if v.Untracked {
			e.printf("note: %s is not at the pin its last record left; something outside this history moved it (a git pull, or another tool)\n", textfmt.EscapeLine(v.Source))
		}
		for _, h := range v.Entries {
			what := h.Kind + " " + h.Outcome + "  " + pinMove(h)
			if h.Kind == "postpone" {
				what = "postponed, not applied  " + pinList(h.From) + " -> " + pinList(h.Proposed)
			}
			w.printf("%s  %s  %s\n", h.At.UTC().Format("2006-01-02 15:04Z"), textfmt.EscapeLine(v.Source), what)
			for _, c := range h.Components {
				approved := ""
				if c.Approved {
					approved = " (approved)"
				}
				w.printf("  %s %s%s\n", c.Change, textfmt.EscapeLine(c.ID), approved)
			}
			if h.RefFrom != "" {
				w.printf("  ref %s -> %s\n", textfmt.EscapeLine(h.RefFrom), textfmt.EscapeLine(h.Ref))
			}
			if h.Note != "" {
				w.printf("  reason: %s\n", textfmt.EscapeLine(h.Note))
			}
			if h.Error != "" {
				w.printf("  error: %s\n", strings.ReplaceAll(strings.TrimSpace(h.Error), "\n", "\n    "))
			}
		}
	}
	if w.err != nil {
		return w.err
	}
	return e.err
}

// pinMove is the commits a run moved a source between, in full: they are
// what someone pastes into git.
func pinMove(h app.HistoryEntry) string {
	from, to := pinList(h.From), pinList(h.To)
	if from == to {
		return "pin unchanged (" + to + ")"
	}
	return from + " -> " + to
}

// pinList is one commit when every content path has the same, else each
// path with its own.
func pinList(pins []app.PinView) string {
	if len(pins) == 0 {
		return "unpinned"
	}
	if !slices.ContainsFunc(pins, func(p app.PinView) bool { return p.SHA != pins[0].SHA }) {
		return textfmt.EscapeLine(pins[0].SHA)
	}
	parts := make([]string, len(pins))
	for i, p := range pins {
		parts[i] = textfmt.EscapeLine(p.Path + "@" + p.SHA)
	}
	return strings.Join(parts, ",")
}
