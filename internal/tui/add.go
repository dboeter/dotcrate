package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// addState is the add overlay: a remote repository's candidates as
// Browse found them, the picks, and the source name to add them under.
type addState struct {
	b       *app.BrowseView
	picked  map[string]bool // by candidate path
	cur     int
	name    string
	plan    []app.AddLine // PlanAdd for the picks, recomputed when picks or name change
	planErr error
}

// replan asks the facade what y would do with the current picks.
func (m *Model) replan() {
	a := &m.add
	a.plan, a.planErr = nil, nil
	if picks := a.picks(); len(picks) > 0 {
		a.plan, a.planErr = m.f.PlanAdd(*a.b, a.name, picks)
	}
}

// browseDone carries a finished Browse back into Update.
type browseDone struct {
	b   app.BrowseView
	err error
}

// RunAdd opens the TUI on f with the add overlay browsing url at ref
// (dotcrate add <url> on a terminal).
func RunAdd(f Facade, o Options, url, ref, name string) error {
	return runProgram(newAdd(f, url, ref, name).with(o))
}

func newAdd(f Facade, url, ref, name string) *Model {
	m := New(f)
	m.tab = tabSources
	m.initCmd, m.addName = m.browse(url, ref), name
	return m
}

// RunAddSource opens the TUI browsing a declared source again at its
// pin (dotcrate add <source> on a terminal).
func RunAddSource(f Facade, o Options, source, name string) error {
	return runProgram(newAddSource(f, source, name).with(o))
}

func newAddSource(f Facade, source, name string) *Model {
	m := New(f)
	m.tab = tabSources
	m.initCmd, m.addName = m.browseSource(source), name
	return m
}

// askAdd opens the URL editor. Add refuses while edits are staged, so
// the editor does not open either.
func (m *Model) askAdd() {
	if len(m.dirty) > 0 {
		m.msgErr, m.msg = true, "✗ Save or discard staged edits first: adding a source writes sources.yml."
		return
	}
	m.edit("repository URL [ref]", "", false, func(m *Model, v string) {
		fields := strings.Fields(v)
		if len(fields) == 0 || len(fields) > 2 {
			m.msgErr, m.msg = true, "✗ Write a repository URL, optionally followed by a ref. Nothing fetched."
			return
		}
		ref := ""
		if len(fields) == 2 {
			ref = fields[1]
		}
		m.next = m.browse(fields[0], ref)
	})
}

// browse clones and scans in the background; it writes nothing and
// takes no lock, and ctrl+c cancels it like a verb.
func (m *Model) browse(url, ref string) tea.Cmd {
	f := m.f
	return m.browseWith(func(ctx context.Context) (app.BrowseView, error) { return f.Browse(ctx, url, ref) })
}

// browseSource browses a declared source again at its pin, so picks
// extend its entries.
func (m *Model) browseSource(source string) tea.Cmd {
	f := m.f
	return m.browseWith(func(ctx context.Context) (app.BrowseView, error) { return f.BrowseSource(ctx, source) })
}

func (m *Model) browseWith(fn func(context.Context) (app.BrowseView, error)) tea.Cmd {
	m.running, m.overlay, m.scroll = "browse", ovAdd, 0
	m.add = addState{}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel, m.ending = cancel, false
	return func() tea.Msg {
		defer cancel()
		b, err := fn(ctx)
		return browseDone{b, err}
	}
}

// askBrowseSource re-browses the highlighted source, unless edits are
// staged (Add would refuse them).
func (m *Model) askBrowseSource() tea.Cmd {
	if len(m.sources) == 0 {
		m.say("No sources yet. A adds one.")
		return nil
	}
	if len(m.dirty) > 0 {
		m.msgErr, m.msg = true, "✗ Save or discard staged edits first: vendoring writes sources.yml."
		return nil
	}
	return m.browseSource(m.sources[min(m.sCur, len(m.sources)-1)].Name)
}

func (m *Model) finishBrowse(d browseDone) {
	m.running, m.ending = "", false
	name := d.b.Name
	if m.addName != "" {
		name = m.addName
	}
	m.addName = "" // only the browse dotcrate add started takes --name
	if d.err != nil {
		m.overlay = ovNone
		m.fail(d.err)
		return
	}
	m.add = addState{b: &d.b, picked: map[string]bool{}, name: name}
	switch {
	case len(d.b.Candidates) == 0:
		m.say("%s has no %s.", d.b.URL, app.ComponentKinds)
	case d.b.Source != "":
		m.say("Components marked vendored are in upstream/ already. Pick more to vendor.")
	case len(d.b.Vendored) > 0:
		m.say("Already vendored from this URL as %s; picks that fit extend it.", strings.Join(d.b.Vendored, ", "))
	default:
		m.say("Found %s.", textfmt.Plural(len(d.b.Candidates), "component"))
	}
}

func (m *Model) addKey(s string) tea.Cmd {
	a := &m.add
	if a.b == nil {
		if s == "esc" {
			m.overlay = ovNone
		}
		return nil
	}
	cs := a.b.Candidates
	if move(&a.cur, s, len(cs)) {
		m.scroll = 0
		return nil
	}
	switch s {
	case "esc":
		m.overlay, m.add = ovNone, addState{}
	case "space":
		if len(cs) == 0 {
			return nil
		}
		c := cs[a.cur]
		if c.Problem != "" {
			m.msgErr, m.msg = true, "✗ "+c.Path+" cannot be picked: "+c.Problem+"."
			return nil
		}
		if c.Vendored != "" {
			m.msgErr, m.msg = true, "✗ "+c.Path+" is already vendored in "+c.Vendored+"."
			return nil
		}
		a.picked[c.Path] = !a.picked[c.Path]
		m.replan()
	case "n":
		m.edit("source name", a.name, false, func(m *Model, v string) {
			m.add.name = strings.TrimSpace(v)
			m.replan()
		})
	case "J", "pgdown":
		m.scroll++
	case "K", "pgup":
		m.scroll = max(0, m.scroll-1)
	case "y":
		paths := a.picks()
		if len(paths) == 0 {
			m.msgErr, m.msg = true, "✗ Pick at least one component with space."
			return nil
		}
		m.lastAdd = *a
		return m.startAdd(*a.b, a.name, paths)
	}
	return nil
}

// picks lists the picked candidates' paths in candidate order.
func (a addState) picks() []string {
	var out []string
	for _, c := range a.b.Candidates {
		if a.picked[c.Path] {
			out = append(out, c.Path)
		}
	}
	return out
}

// reopenAdd brings the add overlay back, picks and all, after Add
// failed (a taken name, a pick the fetch did not vendor); Add leaves
// nothing behind on failure, so the same picks can be retried.
func (m *Model) reopenAdd() {
	if m.lastAdd.b == nil {
		return
	}
	m.add, m.overlay, m.lastAdd = m.lastAdd, ovAdd, addState{}
}

// startAdd runs Add like a verb: the run log opens with its change
// report, which the Sources review pane then lists.
func (m *Model) startAdd(b app.BrowseView, name string, paths []string) tea.Cmd {
	m.running, m.overlay, m.scroll = "add", ovLog, 0
	m.report, m.repErr = nil, nil
	m.phases = nil // Add reports no phases
	m.lock = "exclusive"
	m.added = len(paths)
	m.add = addState{}
	f := m.f
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel, m.ending = cancel, false
	return func() tea.Msg {
		defer cancel()
		rep, err := f.Add(ctx, b, name, paths)
		return runDone{rep, err}
	}
}

func (m *Model) addView(w, h int) []string {
	a := m.add
	if a.b == nil {
		return box("Add a source", []string{runningTitle("browse")}, w, h, true)
	}
	title := fmt.Sprintf("Add from %s at %s (%s), new source %s", a.b.URL, a.b.Ref, textfmt.Short(a.b.Commit), a.name)
	if a.b.Source != "" {
		title = fmt.Sprintf("Vendor more from %s at its pin %s (U update first for newer upstream components), new source %s",
			a.b.Source, textfmt.Short(a.b.Commit), a.name)
	}
	wide := w >= wideAt
	listW := w
	if wide {
		listW = w * 55 / 100
	}
	inner := listW - 4
	var lines []string
	start, end := window(len(a.b.Candidates), a.cur, h-2)
	for i := start; i < end; i++ {
		c := a.b.Candidates[i]
		box := "[ ]"
		if a.picked[c.Path] {
			box = "[x]"
		}
		what := fit(string(c.Type), 6) + " " + textfmt.EscapeLine(c.Path)
		text := box + " " + what
		if c.Problem != "" {
			text = stDim.Render("✗   "+what) + "  " + stErr.Render(textfmt.EscapeLine(c.Problem))
		} else if c.Vendored != "" {
			text = stDim.Render("[v] " + what + "  vendored in " + textfmt.EscapeLine(c.Vendored))
		} else if c.Description != "" {
			text += "  " + stDim.Render(textfmt.EscapeLine(textfmt.FirstLine(c.Description, 0)))
		}
		lines = append(lines, cursorRow(text, i == a.cur, inner))
	}
	if len(lines) == 0 {
		lines = []string{"No " + app.ComponentKinds + " found."}
	}
	if a.planErr != nil || len(a.plan) > 0 {
		lines = append(lines, "", "y adds:")
		if a.planErr != nil {
			lines = append(lines, stErr.Render("✗ "+errLine(a.planErr)))
		}
		for _, l := range a.plan {
			how := "new source " + l.Source
			if l.Extends {
				how = "extends " + l.Source
			}
			lines = append(lines, "  "+textfmt.EscapeLine(l.Path)+"  "+stDim.Render(textfmt.EscapeLine(how)))
		}
	}
	list := box(title, lines, listW, h, true)
	if !wide || len(a.b.Candidates) == 0 {
		return list
	}
	c := a.b.Candidates[a.cur]
	preview := fileLines(strings.TrimRight(c.Preview, "\n"))
	return sideBySide(list, box(c.Path, scrolled(preview, m.scroll, h-2), w-listW-1, h, false))
}
