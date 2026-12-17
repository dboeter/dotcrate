package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// The Overview answers what the GUI's home screen answers
// (web/src/screens/Overview.svelte): is what the config says installed
// in every runtime, and what needs the operator next? Its one list is
// what needs doing; Enter opens the view where each item is done.

// need is one item of Needs you, most urgent first.
type need struct {
	glyph  string // styled
	text   string
	target string // where Enter takes the operator, as the footer names it
	open   func(m *Model) tea.Cmd
}

func goTab(t tab) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		m.tab, m.detail, m.scroll = t, false, 0
		return nil
	}
}

// waiting counts the selected vendored components that wait for
// approval: the vetted gate warns about each, as the GUI counts them.
func (m *Model) waiting() int {
	n := 0
	for _, f := range m.finds {
		if f.Gate == "vetted" && f.Level == "warning" {
			n++
		}
	}
	return n
}

func (m *Model) checkCounts() (errs, warns int) {
	for _, f := range m.finds {
		if f.Level == "error" {
			errs++
		} else {
			warns++
		}
	}
	return errs, warns
}

func (m *Model) notOK() []app.VerdictView {
	var out []app.VerdictView
	for _, v := range m.verdicts {
		if v.Code != "OK" {
			out = append(out, v)
		}
	}
	return out
}

// verb picks the singular or plural form for n.
func verb(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// needs is the facade's list (app.NeedsOf), with where Enter takes the
// operator for each item.
func (m *Model) needs() []need {
	var out []need
	for _, n := range app.NeedsOf(m.dirty, m.planErr, m.finds, m.verdicts, m.sources) {
		nd := need{glyph: stErr.Render("✗"), text: n.Text + "."}
		switch n.Kind {
		case app.NeedUnsaved:
			nd.glyph, nd.target = stWarn.Render("●"), "w save"
			nd.open = func(m *Model) tea.Cmd { return m.askSave("") }
		case app.NeedPlan, app.NeedCheck:
			nd.target, nd.open = tabLabel(tabPlan), goTab(tabPlan)
		case app.NeedReview:
			nd.glyph, nd.target = stWarn.Render("!"), "V review"
			nd.open = func(m *Model) tea.Cmd { return m.startReview() }
		case app.NeedDrift:
			nd.target, nd.open = tabLabel(tabStatus), goTab(tabStatus)
		case app.NeedUnpinned:
			nd.glyph, nd.target, nd.open = stWarn.Render("!"), tabLabel(tabSources), goTab(tabSources)
		default:
			continue
		}
		out = append(out, nd)
	}
	return out
}

// lede is the screen's answer in one sentence, in the GUI's order.
// lede is the Overview's one-sentence answer and its colour, apart so
// each row of the wrapped sentence gets the colour.
func (m *Model) lede() (string, lipgloss.Style) {
	errs := 0 // only errors install runs into: not those in unselected components
	for _, f := range m.finds {
		if f.Level == "error" && !f.Unselected {
			errs++
		}
	}
	bad := m.notOK()
	switch {
	case m.planErr != "":
		return "✗ The staged config does not compose, so nothing can be installed until it does.", stErr
	case errs > 0:
		return "✗ " + textfmt.Plural(errs, "check error") + ": install refuses this plan.", stErr
	case m.waiting() > 0:
		n := m.waiting()
		return fmt.Sprintf("! %s %s for approval: install refuses %s.", textfmt.Plural(n, "vendored component"), verb(n, "waits", "wait"), verb(n, "it", "them")), stWarn
	case len(bad) > 0:
		return fmt.Sprintf("✗ %d of %d installed files differ from the plan.", len(bad), len(m.verdicts)), stErr
	case len(m.verdicts) == 0:
		return "The plan installs nothing yet. Select components for a runtime in " + tabLabel(tabComponents) + ".", lipgloss.NewStyle()
	}
	return fmt.Sprintf("✓ All %d installed files match the plan.", len(m.verdicts)), stOK
}

func (m *Model) overviewKey(s string) {
	switch s {
	case "pgdown", "ctrl+d":
		m.ovScroll = min(m.ovScroll+10, m.ovMore)
		return
	case "pgup", "ctrl+u":
		m.ovScroll = max(m.ovScroll-10, 0)
		return
	}
	ns := m.needs()
	if move(&m.ovCur, s, len(ns)) {
		m.ovFollow = true
		return
	}
	if s == "enter" && len(ns) > 0 {
		m.next = ns[min(m.ovCur, len(ns)-1)].open(m)
	}
}

// types is every component type the config or a runtime knows, the most
// used first, as the GUI orders its columns.
func (m *Model) types() []app.ComponentType {
	n := map[app.ComponentType]int{}
	var all []app.ComponentType
	add := func(t app.ComponentType) {
		if !slices.Contains(all, t) {
			all = append(all, t)
		}
	}
	for _, c := range m.comps {
		n[c.Type]++
		add(c.Type)
	}
	for _, rt := range m.rts {
		for _, t := range rt.Types {
			add(t)
		}
	}
	slices.SortStableFunc(all, func(a, b app.ComponentType) int { return cmp.Or(n[b]-n[a], strings.Compare(string(a), string(b))) })
	return all
}

var typeTitle = map[app.ComponentType]string{app.Skills: "Skills", app.Agents: "Agent definitions", app.Hooks: "Hooks"}

// bar draws on of all as a line of w cells: the share in the accent, the
// rest in the rule colour.
func bar(on, all, w int) string {
	if w <= 0 {
		return ""
	}
	n := 0
	if all > 0 {
		n = (on*w + all/2) / all
	}
	return stAccent.Render(strings.Repeat("━", n)) + stChrome.Render(rule(w-n))
}

// right pads s on the left to w cells.
func right(s string, w int) string {
	if n := ansi.StringWidth(s); n < w {
		return strings.Repeat(" ", w-n) + s
	}
	return s
}

// filesCell is a runtime's installed files: whether they match the plan,
// then how many there are.
func filesCell(files, bad, w int) string {
	if files == 0 {
		return right(stDim.Render("0"), w)
	}
	state := stOK.Render("✓ In sync")
	if bad > 0 {
		state = stErr.Render(fmt.Sprintf("✗ %d %s", bad, verb(bad, "differs", "differ")))
	}
	return right(state+"  "+fmt.Sprint(files), w)
}

// routing is What goes where: per runtime, how many components of each
// type it selects, and its files' verdicts.
func (m *Model) routing(w int, compact bool) []string {
	types := m.types()
	cols, _ := boxInner(w, 3)
	rtW, filesW := 14, 18
	cellW := 12
	if len(types) > 0 {
		cellW = max(8, (cols-rtW-filesW)/len(types))
	}
	head := fit("Runtime", rtW)
	for _, t := range types {
		head += fit(typeTitle[t], cellW)
	}
	lines := []string{stDim.Render(head + right("Files", filesW))}
	for _, rt := range m.rts {
		top, under := fit(textfmt.EscapeLine(rt.Name), rtW), fit("", rtW)
		if !rt.Installed {
			under = stDim.Render(fit("not installed", rtW))
		}
		for _, t := range types {
			all, on := 0, 0
			for _, c := range m.comps {
				if c.Type == t {
					all++
					if c.Runtimes[rt.Name] == app.Included {
						on++
					}
				}
			}
			if !slices.Contains(rt.Types, t) {
				top += stDim.Render(fit("–", cellW))
				under += fit("", cellW)
				continue
			}
			figure := fmt.Sprintf("%d of %d", on, all)
			if on == 0 {
				figure = stDim.Render(figure)
			}
			top += fit(figure, cellW-1) + " "
			if all == 0 { // nothing to take a share of
				under += fit("", cellW)
				continue
			}
			under += bar(on, all, cellW-2) + "  "
		}
		files, bad := 0, 0
		for _, v := range m.verdicts {
			if v.Owner == rt.Name {
				files++
				if v.Code != "OK" {
					bad++
				}
			}
		}
		lines = append(lines, top+filesCell(files, bad, filesW))
		switch { // a short terminal drops the bars, not the panes below
		case !compact:
			lines = append(lines, under)
		case !rt.Installed:
			lines = append(lines, stDim.Render(fit("not installed", rtW)))
		}
	}
	var shared, sharedBad int
	for _, v := range m.verdicts {
		if !slices.ContainsFunc(m.rts, func(rt app.RuntimeView) bool { return rt.Name == v.Owner }) {
			shared++
			if v.Code != "OK" {
				sharedBad++
			}
		}
	}
	if shared > 0 {
		lines = append(lines, fit("Shared", rtW)+stDim.Render(fit("files every runtime reads", cellW*len(types)))+filesCell(shared, sharedBad, filesW))
	}
	if len(m.rts) == 0 {
		lines = append(lines, "No runtimes in install.yml.")
	}
	return lines
}

func (m *Model) needsLines(ns []need, w int) []string {
	cols, _ := boxInner(w, 3)
	if len(ns) == 0 {
		return []string{
			stOK.Render("✓") + " Nothing needs you. The saved config, the checks",
			"  and the installed files agree.", "",
			stDim.Render(fit("Components", 16)) + right(fmt.Sprint(len(m.comps)), 6),
			stDim.Render(fit("Plan records", 16)) + right(fmt.Sprint(len(m.recs)), 6),
			stDim.Render(fit("Sources", 16)) + right(fmt.Sprint(len(m.sources)), 6),
			stDim.Render(fit("Overrides", 16)) + right(fmt.Sprint(len(m.overrides)), 6),
		}
	}
	// an item wraps rather than being cut: the sentence is the point
	var lines []string
	for i, n := range ns {
		on := i == min(m.ovCur, len(ns)-1)
		if on {
			m.ovCurAt[0] = len(lines)
		}
		for j, l := range strings.Split(ansi.Wrap(n.text, max(cols-4, 10), ""), "\n") {
			if j == 0 {
				lines = append(lines, cursorRow(n.glyph+" "+l, on, cols))
			} else if on {
				lines = append(lines, stCursor.Render(fit("    "+l, cols)))
			} else {
				lines = append(lines, "    "+l)
			}
		}
		lines = append(lines, "    "+stDim.Render("enter opens "+n.target))
		if on {
			m.ovCurAt[1] = len(lines)
		}
	}
	return lines
}

func (m *Model) lastRunLines() []string {
	switch {
	case m.running != "":
		return []string{runningTitle(m.running)}
	case m.report == nil:
		return []string{stDim.Render("No verb has run in this session.")}
	}
	state := stOK.Render("✓ done")
	switch {
	case errors.Is(m.repErr, context.Canceled):
		state = stWarn.Render("− cancelled")
	case m.repErr != nil:
		state = stErr.Render("✗ failed")
	}
	lines := []string{stBold.Render(m.report.Verb) + "  " + state}
	if m.repErr != nil && !errors.Is(m.repErr, context.Canceled) {
		lines = append(lines, stErr.Render(textfmt.EscapeLine(textLines(m.repErr.Error())[0])))
	}
	lines = append(lines, stDim.Render(fmt.Sprintf("%s, %s, %s of output.",
		textfmt.Plural(len(m.report.Changes), "change"), textfmt.Plural(len(m.report.Findings), "finding"), textfmt.Plural(len(m.report.Lines), "line"))))
	return lines
}

// overviewWideAt is the width from which the Overview's panes sit side
// by side: What goes where needs about 80 columns for three types, as the
// GUI stacks its lead row below 1240px.
const overviewWideAt = 140

const overviewRows = 5 // rows a summary list shows before it says how many more

func (m *Model) sourceLines(w int) []string {
	if len(m.sources) == 0 {
		return []string{stDim.Render("No vendored sources. ") + stBold.Render("A") + stDim.Render(" in "+tabLabel(tabSources)+" adds one.")}
	}
	cols, _ := boxInner(w, 3)
	nameW := max(10, cols-30)
	var lines []string
	for _, s := range m.sources[:min(len(m.sources), overviewRows)] {
		ref := textfmt.EscapeLine(s.Ref)
		if s.StagedRef != "" {
			ref = stWarn.Render("● " + textfmt.EscapeLine(s.StagedRef))
		}
		pin := stDim.Render(ansi.Truncate(textfmt.EscapeLine(s.Pin), 7, ""))
		if s.Pin == "" {
			pin = stWarn.Render("not pinned")
		}
		lines = append(lines, fit(textfmt.EscapeLine(s.Name), nameW)+" "+fit(ref, 16)+" "+right(pin, 10))
	}
	if n := len(m.sources) - overviewRows; n > 0 {
		lines = append(lines, stDim.Render(fmt.Sprintf("and %d more in %s", n, tabLabel(tabSources))))
	}
	return lines
}

func (m *Model) checkLines(w int) []string {
	if m.planErr != "" {
		return []string{stErr.Render("✗ The staged config does not compose.")}
	}
	if len(m.finds) == 0 {
		return []string{stOK.Render("✓") + " No findings: install accepts this plan."}
	}
	type tally struct {
		gate        string
		errs, warns int
	}
	var gs []tally
	for _, f := range m.finds {
		i := slices.IndexFunc(gs, func(g tally) bool { return g.gate == f.Gate })
		if i < 0 {
			gs = append(gs, tally{gate: f.Gate})
			i = len(gs) - 1
		}
		if f.Level == "error" {
			gs[i].errs++
		} else {
			gs[i].warns++
		}
	}
	slices.SortStableFunc(gs, func(a, b tally) int { return cmp.Or(b.errs-a.errs, b.warns-a.warns) })
	cols, _ := boxInner(w, 3)
	gateW := max(10, cols-20)
	lines := []string{stDim.Render(fit("Gate", gateW) + right("Errors", 10) + right("Warnings", 10))}
	for _, g := range gs[:min(len(gs), overviewRows)] {
		e := fmt.Sprint(g.errs)
		if g.errs > 0 {
			e = stErr.Render(e)
		} else {
			e = stDim.Render(e)
		}
		lines = append(lines, fit(textfmt.EscapeLine(g.gate), gateW)+right(e, 10)+right(fmt.Sprint(g.warns), 10))
	}
	errs, warns := m.checkCounts()
	return append(lines, stDim.Render(fmt.Sprintf("%s, %s in total", textfmt.Plural(errs, "error"), textfmt.Plural(warns, "warning"))))
}

// pane is a box exactly as tall as its body plus a gap row under it, as
// wide as the box so a pane beside it keeps its column.
func pane(title string, body []string, w int) []string {
	return append(box(title, body, w, len(body)+2, false), strings.Repeat(" ", w))
}

func (m *Model) overviewView(w, h int) []string {
	ns := m.needs()
	needsTitle := "Needs you"
	if len(ns) > 0 {
		needsTitle = fmt.Sprintf("Needs you  %d", len(ns))
	}
	// the lede wraps on a narrow terminal; Needs you's items start below
	// it and the box's heading and rule, in both layouts
	lines := []string{""}
	lede, st := m.lede()
	for _, l := range strings.Split(ansi.Wrap(lede, max(w-4, 10), ""), "\n") {
		lines = append(lines, "  "+st.Render(l))
	}
	lines = append(lines, "")
	needsAt := len(lines) + 2
	if w >= overviewWideAt {
		leftW := w * 60 / 100
		rightW := w - leftW - 1
		left := pane("What goes where", m.routing(leftW, false), leftW)
		side := append(box(needsTitle, m.needsLines(ns, rightW), rightW, len(m.needsLines(ns, rightW))+2, len(ns) > 0), strings.Repeat(" ", rightW))
		side = append(side, pane("Last run", m.lastRunLines(), rightW)...)
		lines = append(lines, padRows(sideBySide(padTo(left, len(side), leftW), padTo(side, len(left), rightW)))...)
		low := sideBySide(pane("Sources", m.sourceLines(leftW), leftW), pane("Checks", m.checkLines(rightW), rightW))
		lines = append(lines, padRows(low)...)
	} else {
		// stacked, what needs doing comes first, as in the GUI
		stack := func(compact bool) []string {
			out := append(box(needsTitle, m.needsLines(ns, w), w, len(m.needsLines(ns, w))+2, len(ns) > 0), "")
			out = append(out, pane("What goes where", m.routing(w, compact), w)...)
			out = append(out, pane("Last run", m.lastRunLines(), w)...)
			out = append(out, pane("Sources", m.sourceLines(w), w)...)
			return append(out, pane("Checks", m.checkLines(w), w)...)
		}
		body := stack(false)
		if len(lines)+len(body) > h {
			body = stack(true)
		}
		lines = append(lines, body...)
	}
	// what still does not fit scrolls with pgup and pgdn
	m.ovMore = max(0, len(lines)-h)
	if m.ovFollow { // j/k scroll the highlighted item into view
		m.ovFollow = false
		top := needsAt + m.ovCurAt[0]
		// the item's first row, with the cursor, wins over its last
		m.ovScroll = min(max(m.ovScroll, needsAt+m.ovCurAt[1]-h), top)
	}
	m.ovScroll = min(m.ovScroll, m.ovMore)
	lines = lines[m.ovScroll:]
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

// padTo pads a pane with blank rows of width w to n rows, so two panes
// side by side keep their columns.
func padTo(p []string, n, w int) []string {
	for len(p) < n {
		p = append(p, strings.Repeat(" ", w))
	}
	return p
}

// padRows leaves a row that is only the divider blank: the gap rows
// between panes need no divider.
func padRows(rows []string) []string {
	for i, r := range rows {
		if strings.TrimSpace(ansi.Strip(r)) == "│" {
			rows[i] = ""
		}
	}
	return rows
}
