package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// The palette: body text in the terminal's own colour, chrome in greys,
// and hue only on data (verdicts, diffs, findings) and the one active
// tab. Each state also carries a glyph, and focus a heading underline
// (━), so the screen reads without colour; Bubble Tea drops the colours
// under NO_COLOR.
var (
	stAccent lipgloss.Style // the active tab, the focused pane's heading, the main data bar
	stChrome lipgloss.Style // rules and pane dividers
	stDim    lipgloss.Style // secondary text: origins, SHAs, labels, key names
	stOK     lipgloss.Style
	stWarn   lipgloss.Style
	stErr    lipgloss.Style
	stStale  lipgloss.Style
	stCursor lipgloss.Style                      // the highlighted row of the focused pane
	stCell   = lipgloss.NewStyle().Reverse(true) // the matrix cell space toggles: reverse video reads without colour
	stTab    lipgloss.Style                      // the active tab: a pill one tone step from the ground
	stBold   = lipgloss.NewStyle().Bold(true)
)

func init() { setTheme(true) }

// setTheme picks the dark or light variant of the palette. The dark one
// keeps the hues of the light one at a contrast that reads on a dark
// ground. Bubble Tea reports the terminal's background
// after Init asks for it; until then dotcrate assumes a dark one.
func setTheme(dark bool) {
	c := lipgloss.LightDark(dark)
	hex := func(light, dark string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(c(lipgloss.Color(light), lipgloss.Color(dark)))
	}
	stAccent = hex("#1b6c80", "#62b6cb").Bold(true)
	stChrome = hex("#c9cdd0", "#3d4145")
	stDim = hex("#5d5f60", "#9a9ea2")
	stOK = hex("#1e7b4f", "#4ec27f")
	stWarn = hex("#b45309", "#e3a33b")
	stErr = hex("#c4242a", "#f0686a")
	stStale = hex("#6b6e70", "#80858a")
	stCursor = lipgloss.NewStyle().Bold(true).Background(c(lipgloss.Color("#e3e8e9"), lipgloss.Color("#2d3237")))
	stTab = stCursor.Foreground(c(lipgloss.Color("#131416"), lipgloss.Color("#f2f4f5")))
}

const wideAt = 120 // columns from which master and detail sit side by side

func verdictGlyph(code string) string {
	switch code {
	case "OK":
		return stOK.Render("✓")
	case "DRIFTED":
		return stWarn.Render("~")
	case "MISSING":
		return stErr.Render("✗")
	case "INVALID":
		return stErr.Render("!")
	case "STALE":
		return stStale.Render("−")
	}
	return "?"
}

// verdictWord is a verdict's glyph and code in its colour, padded so the
// text after it starts on one edge.
func verdictWord(code string) string {
	st := map[string]*lipgloss.Style{"OK": &stOK, "DRIFTED": &stWarn, "MISSING": &stErr, "INVALID": &stErr, "STALE": &stStale}[code]
	if st == nil {
		return fit("? "+code, 10)
	}
	return st.Render(fit(ansi.Strip(verdictGlyph(code))+" "+code, 10))
}

// fit truncates s to w cells with … and pads it to exactly w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if n := ansi.StringWidth(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// fitPath fits a path to w cells keeping its tail, the part that tells
// destinations apart.
func fitPath(p string, w int) string {
	if n := ansi.StringWidth(p); n > w && w > 1 {
		p = "…" + ansi.TruncateLeft(p, n-w+1, "")
	}
	return fit(p, w)
}

// short is a path as the screens show it: escaped and shortened. The full
// path stays in detail pane titles.
func (m *Model) short(p string) string { return textfmt.EscapeLine(m.shorten(p)) }

// shorten makes a path under the config directory relative to it and one
// under home ~/….
func (m *Model) shorten(p string) string {
	for _, root := range []struct{ dir, label string }{{m.f.ConfigDir(), ""}, {m.f.Home(), "~"}} {
		if root.dir == "" {
			continue
		}
		rel, err := filepath.Rel(root.dir, p)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if root.label == "" {
			return rel
		}
		return root.label + string(filepath.Separator) + rel
	}
	return p
}

// scrollKey scrolls a detail pane; it reports whether s was a scroll key.
func (m *Model) scrollKey(s string) bool {
	switch s {
	case "j", "down":
		m.scroll++
	case "k", "up":
		m.scroll = max(0, m.scroll-1)
	case "pgdown", "ctrl+d":
		m.scroll += 10
	case "pgup", "ctrl+u":
		m.scroll = max(0, m.scroll-10)
	default:
		return false
	}
	return true
}

// rule is a horizontal line n cells wide; n may be negative on a
// terminal too small to draw one.
func rule(n int) string { return strings.Repeat("─", max(0, n)) }

// box draws a pane of exactly w by h cells: a heading, a rule under it,
// and the body, with no frame around it. The focused pane's heading is
// in the accent and underlined with ━, an unfocused one in bold with a
// light rule, so focus reads without colour. box escapes the title; the
// rows of the body are drawn as they are, so they come escaped.
func box(title string, body []string, w, h int, focused bool) []string {
	st := stBold
	if focused {
		st = stAccent
	}
	return headedBox(st.Render(textfmt.EscapeLine(title)), body, w, h, focused)
}

// headedBox is box with a heading that has its own colours.
func headedBox(head string, body []string, w, h int, focused bool) []string {
	w, h = max(w, 6), max(h, 3)
	cols, rows := boxInner(w, h)
	head = ansi.Truncate(head, cols, "…")
	under := stChrome.Render(rule(cols))
	if focused {
		n := ansi.StringWidth(head)
		under = stAccent.Render(strings.Repeat("━", n)) + stChrome.Render(rule(cols-n))
	}
	out := []string{"  " + fit(head, cols) + "  ", "  " + under + "  "}
	for i := 0; i < rows; i++ {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		out = append(out, "  "+fit(line, cols)+"  ")
	}
	return out
}

// modal draws a dialog that floats over the screen: the one place with a
// full frame, since it sits on top of panes. It escapes the title, as box
// does.
func modal(title string, body []string, w, h int) []string {
	w, h = max(w, 6), max(h, 3)
	inner := w - 2
	cols, rows := boxInner(w, h)
	t := ansi.Truncate(" "+textfmt.EscapeLine(title)+" ", inner-1, "…")
	out := []string{stDim.Render("╭─") + stAccent.Render(t) + stDim.Render(rule(inner-1-ansi.StringWidth(t))+"╮")}
	for i := 0; i < rows; i++ {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		out = append(out, stDim.Render("│")+" "+fit(line, cols)+" "+stDim.Render("│"))
	}
	return append(out, stDim.Render("╰"+rule(inner)+"╯"))
}

// boxInner is what box gives its body: the cells it fits each row to and
// the rows it shows below the heading and its rule. modal gives the same.
func boxInner(w, h int) (cols, rows int) { return max(w, 6) - 4, max(h, 3) - 2 }

// bodyHeight is the screen's height between the bars and the footer.
func (m *Model) bodyHeight() int { return max(m.h-3, 6) }

// textLines splits text at LF and drops the CR of a CRLF, so escaping
// each line afterwards leaves no raw CR or LF in a row.
func textLines(s string) []string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// fileLines is the text of a file as the rows of a pane.
func fileLines(text string) []string {
	lines := textLines(text)
	for i, l := range lines {
		lines[i] = expandTabs(textfmt.Escape(l))
	}
	return lines
}

// window returns the rows of a list of n that show with cur in view.
func window(n, cur, height int) (int, int) {
	if height <= 0 { // no room: the cursor row alone, never every row
		if n == 0 {
			return 0, 0
		}
		c := min(max(cur, 0), n-1)
		return c, c + 1
	}
	if n <= height {
		return 0, n
	}
	start := min(max(0, cur-height/2), n-height)
	return start, start + height
}

// scrolledBy is scrolled for a tab's detail pane: it also clamps
// m.scroll to the last full page, so j past the end banks nothing k must
// undo first. Under an overlay m.scroll belongs to the overlay (the save
// diff shares it), so the pane leaves it alone.
func (m *Model) scrolledBy(lines []string, height int) []string {
	if m.overlay == ovNone {
		m.scroll = max(0, min(m.scroll, len(lines)-max(height, 0)))
	}
	return scrolled(lines, m.scroll, height)
}

// scrolled returns lines from offset, clamped.
func scrolled(lines []string, off, height int) []string {
	off = min(off, max(0, len(lines)-height))
	return lines[max(0, off):]
}

// cursorRow draws a list row; the highlighted one gets › and the
// selected-row fill, as the GUI marks the row its detail pane shows.
func cursorRow(s string, on bool, w int) string {
	if on {
		return stCursor.Render(fit("› "+ansi.Strip(s), w))
	}
	return "  " + s
}

// sideBySide joins two panes with a light divider between them.
func sideBySide(a, b []string) []string {
	out := make([]string, max(len(a), len(b)))
	for i := range out {
		var l, r string
		if i < len(a) {
			l = a[i]
		}
		if i < len(b) {
			r = b[i]
		}
		out[i] = l + stChrome.Render("│") + r
	}
	return out
}

// row is one line of plain, escaped text and the style it is drawn in;
// cr marks a CRLF ending, drawn as a dim ␍ after the text. Wrapping
// works on the plain text and styles each piece, so a wrapped line keeps
// its colour on every row.
type row struct {
	text string
	st   *lipgloss.Style
	cr   bool
}

func (r row) render() string {
	s := expandTabs(r.text)
	if r.st != nil {
		s = r.st.Render(s)
	}
	if r.cr {
		s += stDim.Render("␍")
	}
	return s
}

func renderRows(rows []row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.render()
	}
	return out
}

// diffLines renders a facade diff with each side's label.
func diffLines(d app.DiffView, oldLabel, newLabel string) []string {
	return renderRows(diffRows(d, oldLabel, newLabel, false))
}

// diffRows builds a diff from Hunks and each line's EOL, as Unified does
// for dotcrate review: the ending comes from EOL, never from the text, so a lone
// CR at the end of a line shows as \r and only a CRLF ending as ␍. With
// paths it names every file, also when there is only one.
func diffRows(d app.DiffView, oldLabel, newLabel string, paths bool) []row {
	oldLabel, newLabel = textfmt.EscapeLine(oldLabel), textfmt.EscapeLine(newLabel)
	var out []row
	for _, f := range d.Files {
		out = append(out, row{text: "--- " + oldLabel, st: &stErr}, row{text: "+++ " + newLabel, st: &stOK})
		if paths || len(d.Files) > 1 {
			out = append(out, row{text: textfmt.EscapeLine(f.Path) + "  " + f.Change, st: &stDim})
		}
		for _, n := range f.BinaryNotes() {
			out = append(out, row{text: n})
		}
		for _, h := range f.Hunks(3) {
			out = append(out, row{text: fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldN, h.NewStart, h.NewN), st: &stDim})
			for _, l := range h.Lines {
				r := row{text: string(l.Op) + textfmt.Escape(l.Text), cr: l.EOL == "\r\n"}
				switch l.Op {
				case '+':
					r.st = &stOK
				case '-':
					r.st = &stErr
				}
				out = append(out, r)
				if l.EOL == "" {
					out = append(out, row{text: `\ No newline at end of file`})
				}
			}
		}
		if f.Change == "" {
			out = append(out, row{text: "no differences"})
		}
	}
	return out
}

const contMark = "↪ "

// wrapLines wraps rows to w cells and never cuts one, since the operator
// approves what a row shows; continuation rows start with a dim ↪. Tabs
// become spaces first, at widths the layout counts.
func wrapLines(rows []row, w int) []string {
	first, rest, mark := max(w, 2), w-ansi.StringWidth(contMark), contMark
	if rest < 2 { // no room for the mark and a wide character
		rest, mark = first, ""
	}
	var out []string
	for _, r := range rows {
		text := expandTabs(r.text)
		if r.cr {
			text += "␍"
		}
		pieces := wrapCells(text, first, rest)
		for i, p := range pieces {
			cr := r.cr && i == len(pieces)-1
			if cr {
				p = strings.TrimSuffix(p, "␍")
			}
			s := row{text: p, st: r.st, cr: cr}.render()
			if i > 0 {
				s = stDim.Render(mark) + s
			}
			out = append(out, s)
		}
	}
	return out
}

// wrapCells splits one line of plain text (no LF) into pieces: the first
// at most first cells, the rest at most rest. Spaces at a wrap point stay.
func wrapCells(s string, first, rest int) []string {
	head, tail, _ := strings.Cut(ansi.Hardwrap(s, first, true), "\n")
	out := []string{head}
	if tail = strings.ReplaceAll(tail, "\n", ""); tail != "" {
		out = append(out, strings.Split(ansi.Hardwrap(tail, rest, true), "\n")...)
	}
	return out
}

// expandTabs replaces each tab with spaces to the next stop of 8 cells.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	parts := strings.Split(s, "\t")
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(p)
		if i < len(parts)-1 {
			// p starts at a stop, so its own width gives the next one
			b.WriteString(strings.Repeat(" ", 8-ansi.StringWidth(p)%8))
		}
	}
	return b.String()
}

// errLine is an error as one escaped row: an error can quote content.
func errLine(err error) string { return textfmt.EscapeLine(err.Error()) }

// errLines is an error as escaped rows.
func errLines(err error) []string { return textLines(textfmt.EscapeError(err)) }

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render is the whole screen as text; tests read it with ANSI stripped.
func (m *Model) render() string {
	bodyH := m.bodyHeight()
	var body []string
	switch m.overlay {
	case ovLog:
		body = m.logView(m.w, bodyH)
	case ovHelp:
		hv := helpView(m.tab)
		_, rows := boxInner(m.w, bodyH)
		m.scroll = min(m.scroll, max(0, len(hv)-rows))
		body = box("Keys: "+tabNames[m.tab], hv[m.scroll:], m.w, bodyH, true)
	case ovAdd:
		body = m.addView(m.w, bodyH)
	case ovVet:
		body = m.vetView(m.w, bodyH)
	default:
		switch m.tab {
		case tabOverview:
			body = m.overviewView(m.w, bodyH)
		case tabStatus:
			body = m.statusView(m.w, bodyH)
		case tabComponents:
			body = m.componentsView(m.w, bodyH)
		case tabPlan:
			body = m.planView(m.w, bodyH)
		case tabSources:
			body = m.sourcesView(m.w, bodyH)
		}
		if o := m.overlayLines(); o != nil {
			body = centre(body, o, m.w)
		}
	}
	lines := append([]string{m.topBar(), m.tabBar()}, body...)
	return strings.Join(append(lines, m.footer()), "\n")
}

// centre lays an overlay over the middle of body.
func centre(body, o []string, w int) []string {
	top := max(0, (len(body)-len(o))/2)
	ow := ansi.StringWidth(o[0])
	pad := strings.Repeat(" ", max(0, (w-ow)/2))
	out := append([]string{}, body...)
	for i, l := range o {
		if top+i < len(out) {
			out[top+i] = pad + l
		}
	}
	return out
}

// topBar names the product and its scope on the left, and the session's
// state on the right: unsaved edits, a plan that does not compose, and
// the repo lock as last observed.
func (m *Model) topBar() string {
	lock := stDim.Render("repo lock: " + m.lock)
	if m.lock == "held" {
		lock = stErr.Render("repo lock: held by another dotcrate")
	}
	var right []string
	if len(m.dirty) > 0 {
		right = append(right, stWarn.Render("● unsaved: "+strings.Join(m.dirty, ", ")))
	}
	if m.planErr != "" {
		right = append(right, stErr.Render("✗ plan does not compose"))
	}
	right = append(right, lock)
	r := strings.Join(right, "   ") + " "
	// the config path gives way first, from the left, so the state on
	// the right stays readable under a long path
	left := " " + stAccent.Render("DotCrate") + "  "
	room := m.w - ansi.StringWidth(left) - ansi.StringWidth(r) - 2
	cfg := m.f.ConfigDir()
	if home := m.f.Home(); home != "" && cfg != home && strings.HasPrefix(cfg, home+string(filepath.Separator)) {
		cfg = "~" + strings.TrimPrefix(cfg, home)
	}
	cfg = textfmt.EscapeLine(cfg)
	if ansi.StringWidth(cfg) > room {
		cfg = strings.TrimRight(fitPath(cfg, max(room, 8)), " ")
	}
	left += cfg
	gap := m.w - ansi.StringWidth(left) - ansi.StringWidth(r)
	if gap < 2 {
		return fit(left+"  "+r, m.w)
	}
	return left + strings.Repeat(" ", gap) + r
}

// tabCount is the number a tab carries when something in it needs doing,
// coloured by the worst of it.
func (m *Model) tabCount(t tab) string {
	switch t {
	case tabStatus:
		n, worst := 0, &stWarn
		for _, v := range m.verdicts {
			if v.Code != "OK" {
				n++
				if v.Code == "MISSING" || v.Code == "INVALID" {
					worst = &stErr
				}
			}
		}
		if n > 0 {
			return worst.Render(fmt.Sprint(n))
		}
	case tabPlan:
		e, w := 0, 0
		for _, f := range m.finds {
			if f.Level == "error" {
				e++
			} else {
				w++
			}
		}
		switch {
		case m.planErr != "":
			return stErr.Render("✗")
		case e > 0:
			return stErr.Render(fmt.Sprint(e))
		case w > 0:
			return stWarn.Render(fmt.Sprint(w))
		}
	}
	return ""
}

func (m *Model) tabBar() string {
	var b strings.Builder
	b.WriteString(" ")
	for i, n := range tabNames {
		label := n
		if c := m.tabCount(tab(i)); c != "" {
			label += " " + c
		}
		if tab(i) == m.tab {
			b.WriteString(stTab.Render(fmt.Sprintf(" %d %s ", i+1, ansi.Strip(label))))
		} else {
			b.WriteString(" " + stDim.Render(fmt.Sprint(i+1)) + " " + label + " ")
		}
		b.WriteString(" ")
	}
	return fit(b.String(), m.w)
}

// hint is one key in the footer: the key in ink, what it does in grey.
type hint struct{ key, label string }

func renderHints(hs []hint) string {
	parts := make([]string, len(hs))
	for i, h := range hs {
		parts[i] = stBold.Render(h.key) + " " + stDim.Render(h.label)
	}
	return strings.Join(parts, "   ")
}

// hintBar fits a view's keys into w cells: the global ones stay at the
// right edge, and local keys that do not fit are left off whole, never
// cut mid-word; ? lists them all.
func hintBar(local, global []hint, w int) string {
	g := renderHints(global)
	room := w - 1 - ansi.StringWidth(g) - 3
	for len(local) > 0 && ansi.StringWidth(renderHints(local)) > room {
		local = local[:len(local)-1]
	}
	l := renderHints(local)
	gap := w - 1 - ansi.StringWidth(l) - ansi.StringWidth(g)
	if gap < 1 {
		return fit(" "+l+"   "+g, w)
	}
	return " " + l + strings.Repeat(" ", gap) + g
}

func (m *Model) footer() string {
	msg := textfmt.EscapeLine(m.msg)
	switch {
	case m.in.active:
		return fit(" "+textfmt.EscapeLine(m.in.label+": "+m.in.buf)+"█   "+renderHints([]hint{{"enter", "apply"}, {"esc", "cancel"}}), m.w)
	case m.running != "" && m.ending:
		return fit(" "+stWarn.Render("Cancelling "+m.running+"…"), m.w)
	case m.running != "" && !m.cancellable() && m.ctrlC:
		return fit(" "+runningTitle(m.running)+"   "+stDim.Render("this cannot be cancelled; it runs to its end"), m.w)
	case m.running != "" && !m.cancellable():
		return fit(" "+runningTitle(m.running), m.w)
	case m.running != "":
		return fit(" "+runningTitle(m.running)+"   "+renderHints([]hint{{"ctrl+c", "cancel"}}), m.w)
	case m.overlay == ovVet:
		return m.vetFooter()
	case m.msg == refusedMsg && m.msgErr:
		return fit(" "+stErr.Render(msg)+"   "+renderHints([]hint{{"V", "review"}}), m.w)
	case m.msg != "" && m.msgErr:
		return fit(" "+stErr.Render(msg), m.w)
	case m.msg != "":
		return fit(" "+msg+"   "+renderHints([]hint{{"?", "keys"}}), m.w)
	}
	local, global := footerKeys(m.tab, m.overlay)
	if m.tab == tabOverview && m.overlay == ovNone && (m.ovMore > 0 || m.ovScroll > 0) {
		local = append([]hint{{"pgdn/pgup", "more"}}, local...)
	}
	return hintBar(local, global, m.w)
}

func footerKeys(t tab, o overlay) (local, global []hint) {
	switch o {
	case ovLog:
		return []hint{{"j/k", "scroll"}, {"V", "review"}}, []hint{{"esc", "close"}}
	case ovHelp:
		return []hint{{"j/k", "scroll"}}, []hint{{"esc", "close"}}
	case ovAdd:
		return []hint{{"j/k", "move"}, {"space", "pick"}, {"n", "source name"}, {"J/K", "scroll preview"}, {"y", "add"}},
			[]hint{{"esc", "cancel"}}
	}
	global = []hint{{"V", "review"}, {"?", "keys"}, {"q", "quit"}} // every tab; the full list is under ?
	switch t {
	case tabOverview:
		local = []hint{{"j/k", "move"}, {"enter", "open"}, {"i", "install"}, {"c", "recheck"}, {"w", "save"}}
	case tabStatus:
		local = []hint{{"j/k", "move"}, {"enter", "expand"}, {"tab", "pane"}, {"[ ]", "backup"}, {"b", "restore"}, {"a", "adopt"}, {"i", "install"}, {"w", "save"}}
	case tabComponents:
		local = []hint{{"j/k", "row"}, {"h/l", "runtime"}, {"space", "select"}, {"m", "select all"}, {"p", "preset"}, {"t", "type"}, {"r", "rename"}, {"/", "filter"}, {"w", "save"}}
	case tabPlan:
		local = []hint{{"j/k", "move"}, {"enter", "open"}, {"tab", "pane"}, {"o", "owner"}, {"t", "kind"}, {"/", "filter"}, {"c", "recheck"}, {"i", "install"}}
	default:
		local = []hint{{"j/k", "move"}, {"tab", "pane"}, {"enter", "review"}, {"e", "edit"}, {"A", "add source"}, {"v", "vendor more"},
			{"u", "update source"}, {"a", "add override"}, {"d", "delete override"}, {"w", "save"}}
	}
	return local, global
}

// actions is a dialog's choices: each key in bold, then what it does.
func actions(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, stBold.Render(pairs[i])+"  "+pairs[i+1])
	}
	return strings.Join(parts, "     ")
}

// helpView is helpLines with the keys in bold under two headings.
func helpView(t tab) []string {
	out := []string{stDim.Render("Every view")}
	for _, l := range helpLines(t) {
		if l == "" {
			out = append(out, "", stDim.Render(tabNames[t]))
			continue
		}
		k, rest := l[:min(9, len(l))], l[min(9, len(l)):]
		out = append(out, stBold.Render(k)+rest)
	}
	return out
}

func helpLines(t tab) []string {
	global := []string{
		"1-5      switch view",
		"tab      next pane (shift+tab: previous)",
		"/        filter the list (Components, Plan & check)",
		"w        save staged install.yml and sources.yml edits",
		"D        discard staged edits",
		"i        install: fetch if upstream/ is out of sync, check, apply (asks to save first)",
		"X        uninstall everything (only y confirms)",
		"U        update: move every source's pin to its ref in sources.yml",
		"c        re-read the config, recheck, refresh status",
		"V        review: show and approve vendored components install refuses",
		"esc      close an overlay, cancel an edit, leave a detail pane",
		"q        quit (asks when edits are unsaved)",
		"",
	}
	var local []string
	switch t {
	case tabOverview:
		local = []string{
			"j/k      move through what needs you",
			"enter    open the view where it is done",
		}
	case tabStatus:
		local = []string{
			"j/k      move; enter expands a group or opens the detail",
			"[  ]     step the comparison through backup generations",
			"a        adopt: copy a drifted own file back into the config",
			"b        restore the backup the comparison shows",
		}
	case tabComponents:
		local = []string{
			"j/k h/l  move between components and runtimes",
			"space    select or deselect the component on the runtime",
			"m        select every component on the runtime",
			"p        use a preset for the runtime's skills, or give it its own list",
			"t        cycle skills, agent definitions and hooks",
			"r        rename the component with an override",
		}
	case tabPlan:
		local = []string{
			"j/k      move; enter opens the finding or record full-width",
			"o        cycle the owner filter",
			"t        cycle the kind filter",
		}
	case tabSources:
		local = []string{
			"j/k      move",
			"enter    review a source's last change (or a reported file)",
			"e        edit the focused ref or override",
			"u        update: move only the highlighted source's pin (saves a staged ref first)",
			"a        add an override",
			"d        delete the focused override",
			"A        add a source: browse a repository, pick components, vendor them",
			"v        vendor more from the highlighted source (browsed at its pin)",
		}
	}
	return append(global, local...)
}

func runningTitle(verb string) string {
	switch verb {
	case "install":
		return "Installing…"
	case "uninstall":
		return "Uninstalling…"
	case "update":
		return "Updating…"
	case "check":
		return "Checking…"
	case "browse":
		return "Cloning and scanning…"
	case "add":
		return "Adding…"
	case "vet":
		return "Reading vendored components…"
	}
	return "Running " + verb + "…"
}

// runTitle summarises a finished run in the action's own word. It is for a
// pane title or the footer, which escape it.
func runTitle(verb string, rep *app.Report, err error, verdicts []app.VerdictView, added int) string {
	if errors.Is(err, context.Canceled) {
		return fmt.Sprintf("Cancelled %s.", verb)
	}
	if app.IsUnapproved(err) && verb == "install" {
		return refusedTitle
	}
	if err != nil { // the run log shows the lines after the first
		return fmt.Sprintf("%s failed: %s", verb, errLines(err)[0])
	}
	clean := 0
	for _, v := range verdicts {
		if v.Code == "OK" {
			clean++
		}
	}
	all := clean == len(verdicts)
	switch verb {
	case "install":
		if all {
			return fmt.Sprintf("Installed: all %d destinations match the plan.", len(verdicts))
		}
		return fmt.Sprintf("Installed: %d of %d destinations match the plan.", clean, len(verdicts))
	case "uninstall":
		return "Uninstalled."
	case "add":
		if n := rep.Errors(); n > 0 {
			return fmt.Sprintf("Added %s, but check reports %s. Fix them before you install.", textfmt.Plural(added, "component"), textfmt.Plural(n, "error"))
		}
		return fmt.Sprintf("Added %s: %s. Review them in %s before you install.", textfmt.Plural(added, "component"), textfmt.Plural(len(rep.Changes), "change"), tabLabel(tabSources))
	case "update":
		if len(rep.Changes) == 0 {
			return "Updated: no changes."
		}
		return fmt.Sprintf("Updated: %s. Review them in %s before you install.", textfmt.Plural(len(rep.Changes), "change"), tabLabel(tabSources))
	}
	return verb + " done."
}

func (m *Model) logView(w, h int) []string {
	title := runningTitle(m.running)
	var lines []string
	if m.running != "" {
		// each phase as it started; the last one runs now
		for i, p := range m.phases {
			mark := "  "
			if i == len(m.phases)-1 {
				mark = "▸ "
			}
			lines = append(lines, mark+textfmt.EscapeLine(p))
		}
	}
	if m.running == "" && m.report != nil {
		title = runTitle(m.report.Verb, m.report, m.repErr, m.verdicts, m.added)
		for _, c := range m.report.Changes {
			lines = append(lines, changeLine(c))
		}
		for _, f := range m.report.Findings {
			lines = append(lines, m.findingLine(f, w))
		}
		for _, l := range m.report.Lines {
			lines = append(lines, textfmt.EscapeLine(l))
		}
		if m.repErr != nil {
			// an install refusal lists one component per line
			lines = append(lines, "")
			for i, l := range errLines(m.repErr) {
				if i == 0 {
					l = "✗ " + l
				}
				lines = append(lines, stErr.Render(l))
			}
		}
		if len(lines) == 0 {
			lines = []string{"Nothing to report."}
		}
	}
	return box(title, scrolled(lines, m.scroll, h-2), w, h, true)
}

func changeLine(c app.ChangeView) string {
	if c.Kind == "pin" {
		return fmt.Sprintf("pin      %s  %s → %s", textfmt.EscapeLine(c.Path), textfmt.EscapeLine(textfmt.Short(c.Old)), textfmt.EscapeLine(textfmt.Short(c.New)))
	}
	return fmt.Sprintf("%-8s %s", textfmt.EscapeLine(c.Kind), textfmt.EscapeLine(c.Path))
}

func (m *Model) findingLine(f app.FindingView, w int) string {
	g := stWarn.Render("!")
	if f.Level == "error" {
		g = stErr.Render("✗")
	}
	return g + " " + fit(f.Gate, 10) + " " + fitPath(m.short(f.Path), max(20, w/3)) + "  " + textfmt.EscapeLine(f.Message)
}

// overlayWidth is how wide a modal is on a screen of w cells.
func overlayWidth(w int) int { return min(max(w-8, 40), 90) }

// overlayLines draws the modal overlays, or nil.
func (m *Model) overlayLines() []string {
	w := overlayWidth(m.w)
	switch m.overlay {
	case ovQuit:
		return modal("Quit with unsaved changes?", []string{
			strings.Join(m.dirty, " and ") + " has changes you have not saved.", "",
			actions("s", "Save and quit", "d", "Discard and quit", "esc", "Keep editing"),
		}, w, 5)
	case ovUninstall:
		owners := map[string]bool{}
		var names []string
		for _, r := range m.recs {
			if !owners[r.Owner] {
				owners[r.Owner] = true
				names = append(names, textfmt.EscapeLine(r.Owner))
			}
		}
		return modal("Uninstall everything dotcrate installed?", []string{
			fmt.Sprintf("Removes %d files from %s.", len(m.recs), strings.Join(names, ", ")),
			"Each file is backed up to " + m.short(m.f.BackupDir()) + " first.", "",
			actions("y", "Uninstall", "esc", "Cancel") + stDim.Render("     (enter does nothing here)"),
		}, w, 6)
	case ovDiscard:
		return modal("Discard staged edits?", []string{
			"Drops the staged changes to " + strings.Join(m.dirty, " and ") + ".", "",
			actions("y", "Discard", "esc", "Cancel"),
		}, w, 5)
	case ovPreset:
		return m.presetOverlay(w)
	case ovSave:
		return m.saveOverlay(w)
	}
	return nil
}

// saveThen names what follows the save, for the overlay's title and
// action: the verb, with the one source an update moves.
func (m *Model) saveThen() string {
	if m.afterSave == "update" && m.updating != "" {
		return "update " + m.updating
	}
	return m.afterSave
}

func (m *Model) saveOverlay(w int) []string {
	title := "Save?"
	confirm := "Save " + strings.Join(m.dirty, " and ")
	if then := m.saveThen(); then != "" {
		title, confirm = "Save and "+then+"?", confirm+" and "+then
	}
	diffs, err := m.pending, m.pendErr
	if err != nil {
		return modal(title, []string{"✗ " + errLine(err), "", actions("esc", "Cancel")}, w, 5)
	}
	if len(diffs) == 0 {
		return modal(title, []string{"Nothing to save.", "", actions("esc", "Cancel")}, w, 5)
	}
	cur := diffs[m.saveFile%len(diffs)]
	var tabs []string
	for _, d := range diffs {
		var add, del int
		for _, l := range d.Lines {
			switch l.Op {
			case '+':
				add++
			case '-':
				del++
			}
		}
		label := fmt.Sprintf("%s  +%d −%d", textfmt.EscapeLine(d.Path), add, del)
		if d.Path == cur.Path {
			label = stBold.Render("[" + label + "]")
		}
		tabs = append(tabs, label)
	}
	h := min(max(m.h-8, 10), 30)
	body := diffLines(app.DiffView{Files: []app.FileDiff{cur}}, "on disk", "after save")
	body = scrolled(body, m.scroll, h-6)
	if len(body) > h-6 {
		body = body[:h-6]
	}
	lines := append([]string{strings.Join(tabs, "   ") + "   " + renderHints([]hint{{"tab", "file"}, {"j/k", "scroll"}}), stChrome.Render(rule(w - 4))}, body...)
	for len(lines) < h-4 {
		lines = append(lines, "")
	}
	lines = append(lines, "", actions("enter", textfmt.EscapeLine(confirm), "esc", "Cancel"))
	return modal(title, lines, w, h)
}
