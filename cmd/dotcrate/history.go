package main

import (
	"errors"
	"fmt"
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
		if source == "" && len(s.Sources()) == 0 { // the history can still have changes of one that went
			return screen{head: answer("", "Your config has no sources"), otherwise: []hint{borrowHint}}, nil
		}
		views, err := s.History(source)
		if errors.As(err, new(app.NoSourceError)) {
			return screen{}, failure{screen{head: answer(stopped, "Your config and its history have no source "+source), next: []hint{{"dotcrate history", "lists the changes to your sources"}}}, err}
		}
		if err != nil {
			return screen{}, err
		}
		gone := source != "" && !slices.ContainsFunc(s.Sources(), func(src app.SourceView) bool { return src.Name == source })
		if gone { // it is at no commit, and an update did that
			views[0].Untracked = false
		}
		out := historyScreen(source, views, time.Now(), verbose)
		if gone {
			out.add("  " + mark(attention) + " " + plain(source+" is no longer in sources.yml"))
		}
		return out, nil
	}
}

// historyRun is one recorded run, with the source that it was about.
type historyRun struct {
	source string
	app.HistoryEntry
}

func historyScreen(source string, views []app.HistoryView, now time.Time, verbose bool) screen {
	if len(views) > 0 && views[0].Problem != "" {
		s := screen{head: answer(attention, "The history cannot be read")}
		s.add("  " + plain(views[0].Problem))
		return s
	}
	var runs []historyRun
	unreadable := 0 // the same in each view: it is about the whole file
	for _, v := range views {
		unreadable = v.Unreadable
		for _, h := range v.Entries {
			runs = append(runs, historyRun{v.Source, h})
		}
	}
	slices.SortStableFunc(runs, func(a, b historyRun) int { return b.At.Compare(a.At) })
	about := "your sources"
	if source != "" {
		about = source
	}
	s := screen{head: historyAnswer(runs, about)}
	s.add(historyLines(runs, now, verbose)...)
	var warnings []text
	warn := func(words string) { warnings = append(warnings, "  "+mark(attention)+" "+plain(words)) }
	switch lines := plural(unreadable, "line") + " of the history cannot be read"; {
	case unreadable == 0:
	case len(runs) == 0:
		s.head = answer(attention, lines+", and it has no others")
	default:
		warn(lines + " and " + agree(unreadable, "is", "are") + " left out")
	}
	for _, v := range views {
		if v.Untracked {
			warn(v.Source + " is not where its last change left it, something else moved it, such as a git pull")
		}
	}
	s.add(warnings...)
	return s
}

// historyLines gives each run a line and each component that it changed. A list
// that is too long has the newest runs, with a count of the components.
func historyLines(runs []historyRun, now time.Time, verbose bool) []text {
	lines := everyRun(runs, now, verbose)
	if verbose || len(lines) <= foldAbove {
		return lines
	}
	shown, sources := runs[:min(len(runs), foldAbove)], 0
	for _, r := range shown {
		sources = max(sources, width(plain(r.source)))
	}
	more := ""
	var rows []row
	for _, r := range shown {
		var items []item
		for _, c := range r.Components {
			items = append(items, changedItem(c.ID, string(c.Change)))
			more = "-v names each of them"
		}
		did := text("")
		for i, what := range perChange(items) {
			did += text(strings.Repeat(", ", min(i, 1))) + what
		}
		if why := reasonOf(r, false); why != "" {
			did += text(strings.Repeat("   ", min(len(did), 1))) + why
		}
		at := pad(plain(when(r.At, now)), day) + "   " + pad(plain(r.source), sources+3)
		rows = append(rows, row{what: at + pinMove(r.HistoryEntry, false), where: did})
	}
	if older := len(runs) - len(shown); older > 0 {
		more = fmt.Sprintf("%d older %s left out, -v lists all", older, agree(older, "one is", "ones are"))
	}
	lines = table(rows, false)
	if more != "" {
		lines = append(lines, dim("  "+more))
	}
	return lines
}

const day = 12 // columns of "30 Dec 09:46"

// changedItem is a component of a source, with the mark of what a run did to it.
func changedItem(id, change string) item {
	typ, name, _ := strings.Cut(id, "/")
	return item{kind: typ, name: name, mark: changeMarks[change]}
}

// perChange counts items by what a run did to them.
func perChange(items []item) []text {
	var out []text
	for _, m := range []string{added, changed, gone} {
		if did := slices.DeleteFunc(slices.Clone(items), func(it item) bool { return it.mark != m }); len(did) > 0 {
			out = append(out, mark(m)+" "+plain(perKind(did)))
		}
	}
	return out
}

// reasonOf is the reason that somebody gave for r.
func reasonOf(r historyRun, verbose bool) text {
	switch {
	case r.Note == "":
		return ""
	case verbose:
		return dim(`"` + r.Note + `"`)
	}
	return dim(`"` + cut(r.Note, 50) + `"`)
}

func everyRun(runs []historyRun, now time.Time, verbose bool) []text {
	did := func(c app.HistoryComponent) text {
		if verbose && c.Approved { // in the same run, as an update in the browser can
			return changedComponent(c.ID, string(c.Change)) + dim(", approved")
		}
		return changedComponent(c.ID, string(c.Change))
	}
	w := 0
	for _, r := range runs {
		w = max(w, width(plain(r.source)))
		for _, c := range r.Components {
			w = max(w, width(did(c)))
		}
	}
	indent := text(strings.Repeat(" ", 2+day+3))
	var lines []text
	for _, r := range runs {
		lines = append(lines, "  "+pad(plain(when(r.At, now)), day)+"   "+pad(plain(r.source), w+3)+pinMove(r.HistoryEntry, verbose))
		note := reasonOf(r, verbose)
		if len(r.Components) == 0 && note != "" {
			lines = append(lines, indent+note)
		}
		for i, c := range r.Components {
			l := did(c)
			if i == 0 && note != "" {
				l = pad(l, w+3) + note
			}
			lines = append(lines, indent+l)
		}
		if verbose && r.Error != "" {
			for _, l := range strings.Split(strings.TrimSpace(r.Error), "\n") {
				lines = append(lines, indent+plain(l))
			}
		}
	}
	return lines
}

// historyAnswer counts the changes. A run that failed or was put off changed
// nothing, so it counts apart.
func historyAnswer(runs []historyRun, about string) text {
	if len(runs) == 0 {
		return answer(fine, "No changes recorded yet")
	}
	failed, putOff := 0, 0
	for _, r := range runs {
		switch {
		case r.Kind == string(history.Postpone):
			putOff++
		case r.Outcome == string(history.Failed):
			failed++
		}
	}
	did := "No changes"
	if n := len(runs) - failed - putOff; n > 0 {
		did = plural(n, "change")
	}
	did += " to " + about
	if failed > 0 {
		did += ", " + plural(failed, "run") + " failed"
	}
	if putOff > 0 {
		did += fmt.Sprintf(", %d put off", putOff)
	}
	return answer("", did)
}

// when is a time as people write it, on this computer's clock.
func when(t, now time.Time) string {
	t = t.Local()
	if t.Year() != now.Local().Year() {
		return t.Format("02 Jan 2006")
	}
	return t.Format("02 Jan 15:04")
}

// changeMarks are the marks of what a run did to a file or a component of a
// source.
var changeMarks = map[string]string{fetch.ChangeAdded: added, fetch.ChangeChanged: changed, fetch.ChangeRemoved: gone}

func changeMark(did string) text { return mark(changeMarks[did]) }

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
