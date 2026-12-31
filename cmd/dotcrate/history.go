package main

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/plan"
)

func parseHistory(args []string, _ bool) (invocation, error) {
	f := newFlags("history")
	source, err := f.parse(args, "one source")
	return invocation{run: historyCommand(source, f.verbose)}, err
}

// historyCommand is dotcrate history [<source>]: the recorded changes of
// one source, or of every one, newest first. The facade takes the lock.
func historyCommand(source string, verbose bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		views, err := s.History(source)
		if err != nil {
			return screen{}, err
		}
		return historyScreen(source, views, time.Now(), verbose), nil
	}
}

func historyScreen(source string, views []app.HistoryView, now time.Time, verbose bool) screen {
	type entry struct {
		source string
		app.HistoryEntry
	}
	var all []entry
	for _, v := range views {
		for _, h := range v.Entries {
			all = append(all, entry{v.Source, h})
		}
	}
	slices.SortStableFunc(all, func(a, b entry) int { return b.At.Compare(a.At) })
	about := "your sources"
	if source != "" {
		about = source
	}
	s := screen{head: answer("", plural(len(all), "change")+" to "+about)}
	if len(all) == 0 {
		s.head = answer(fine, "No changes recorded yet")
	}
	w := 0
	for _, e := range all {
		w = max(w, width(plain(e.source)))
		for _, c := range e.Components {
			w = max(w, width(changedComponent(c.ID, string(c.Change))))
		}
	}
	const day = 12 // columns of "30 Dec 09:46"
	indent := text(strings.Repeat(" ", 2+day+3))
	var lines []text
	for _, e := range all {
		lines = append(lines, "  "+pad(plain(when(e.At, now)), day)+"   "+pad(plain(e.source), w+3)+pinMove(e.HistoryEntry, verbose))
		note := text("")
		if e.Note != "" {
			note = dim(`"` + cut(e.Note, 50) + `"`)
			if verbose {
				note = dim(`"` + e.Note + `"`)
			}
		}
		if len(e.Components) == 0 && note != "" {
			lines = append(lines, indent+note)
		}
		for i, c := range e.Components {
			l := changedComponent(c.ID, string(c.Change))
			if i == 0 && note != "" {
				l = pad(l, w+3) + note
			}
			lines = append(lines, indent+l)
		}
		if verbose && e.Error != "" {
			for _, l := range strings.Split(strings.TrimSpace(e.Error), "\n") {
				lines = append(lines, indent+plain(l))
			}
		}
	}
	s.add(lines...)
	s.add(historyWarnings(views)...)
	return s
}

func historyWarnings(views []app.HistoryView) []text {
	var out []text
	warn := func(words string) { out = append(out, "  "+mark(attention)+" "+plain(words)) }
	if len(views) > 0 {
		if p := views[0].Problem; p != "" {
			warn("The history cannot be read: " + p)
		}
		if n := views[0].Unreadable; n > 0 {
			warn(plural(n, "line") + " of the history cannot be read and " + agree(n, "is", "are") + " left out")
		}
	}
	for _, v := range views {
		if v.Untracked {
			warn(v.Source + " is not where its last change left it, something else moved it, such as a git pull")
		}
	}
	return out
}

// when is a time as people write it, on this computer's clock.
func when(t, now time.Time) string {
	t = t.Local()
	if t.Year() != now.Local().Year() {
		return t.Format("02 Jan 2006")
	}
	return t.Format("02 Jan 15:04")
}

// changeMark is the mark of what a run did to a file or a component of a
// source.
func changeMark(did string) text {
	return mark(map[string]string{fetch.ChangeAdded: added, fetch.ChangeChanged: changed, fetch.ChangeRemoved: gone}[did])
}

// changedComponent is a component of a source with what a run did to it.
func changedComponent(id, change string) text {
	typ, rest, _ := strings.Cut(id, "/")
	return changeMark(change) + " " + component(typ, rest[strings.LastIndex(rest, "/")+1:])
}

// pinMove says which commits a run moved a source between, and how it ended
// when it did not go well.
func pinMove(h app.HistoryEntry, verbose bool) text {
	from, to := pins(h.From, verbose), pins(h.To, verbose)
	var out string
	switch {
	case h.Kind == string(history.Postpone):
		return dim("put off: " + from + " → " + pins(h.Proposed, verbose))
	case h.Outcome == string(history.Failed):
		return red("failed") + dim(", stays at "+from)
	case from == to:
		out = "at " + to
	case len(h.From) == 0:
		out = "added at " + to
	default:
		out = from + " → " + to
	}
	switch h.Kind {
	case string(history.Return):
		out += ", back to an earlier one"
	case string(history.Fetch):
		out = "fetched again, " + out
	}
	if h.RefFrom != "" {
		out += ", " + h.RefFrom + " → " + h.Ref
	}
	if h.Outcome == string(history.Partial) {
		return dim(out+", ") + red("stopped halfway")
	}
	return dim(out)
}

// pins is one commit when every content path has the same, else each. With
// verbose the commits are whole: they are what someone pastes into git.
func pins(views []app.PinView, verbose bool) string {
	var out []string
	for _, p := range views {
		sha := short(p.SHA)
		if verbose {
			sha = p.SHA
		}
		if !slices.Contains(out, sha) {
			out = append(out, sha)
		}
	}
	if len(out) > 1 && verbose {
		out = nil
		for _, p := range views {
			out = append(out, p.Path+"@"+p.SHA)
		}
	}
	if len(out) == 0 {
		return "no version"
	}
	return strings.Join(out, ", ")
}

func pinViews(m map[string]string) []app.PinView {
	var out []app.PinView
	for _, p := range slices.Sorted(maps.Keys(m)) {
		out = append(out, app.PinView{Path: p, SHA: m[p]})
	}
	return out
}
