package tui

import (
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// The vet review (ADR 0012). y approves only after the view's last row
// has been on screen since the view was shown, and never moves on by
// itself, so a held y approves at most one component.

const (
	refusedTitle = "Install refused: vendored components not approved"
	refusedMsg   = "✗ " + refusedTitle
)

type vetState struct {
	views        []app.VetView
	cur          int
	seen         bool         // the current view's last row has been on screen
	rereadFailed map[int]bool // views that may be stale: no y
	approved     int          // approvals in this review
	rows         []string     // the current view's wrapped rows, at width rowsW
	rowsW        int
}

func (s vetState) notApproved() int {
	n := 0
	for _, v := range s.views {
		if !v.Approved {
			n++
		}
	}
	return n
}

// vetDone carries a finished Vet back into Update. reread is the index of
// the view a re-read replaces, or -1 for a whole review.
type vetDone struct {
	reread int
	views  []app.VetView
	err    error
}

// startReview reads every pending component. Until Vet returns the
// overlay draws only its title: the tabs below would read the session on
// a cache miss while Vet uses it.
func (m *Model) startReview() tea.Cmd {
	m.vet, m.overlay = vetState{}, ovVet
	return m.runVet("", -1)
}

// rereadView reads view i again after it changed since it was shown.
func (m *Model) rereadView(i int) tea.Cmd { return m.runVet(m.vet.views[i].Key, i) }

// runVet runs Vet under the busy guard. Vet takes no context, so there is
// no cancel function; m.cancel may still hold the spent one of a verb.
func (m *Model) runVet(key string, reread int) tea.Cmd {
	m.running, m.lock = "vet", "shared"
	m.cancel, m.ending, m.ctrlC = nil, false, false
	f := m.f
	return func() tea.Msg {
		views, err := f.Vet(key)
		return vetDone{reread: reread, views: views, err: err}
	}
}

func (m *Model) finishVet(d vetDone) {
	m.running, m.lock, m.ctrlC = "", "free", false
	if d.err == nil {
		m.ok()
	}
	if d.reread < 0 {
		switch {
		case d.err != nil:
			m.overlay = ovNone
			m.fail(d.err)
		case len(d.views) == 0:
			m.overlay = ovNone
			m.say("Nothing to review: every selected vendored component is approved")
		default:
			m.openVet(d.views)
		}
		return
	}
	i := d.reread // the footer keeps the "changed since it was shown" message
	if d.err != nil {
		m.vet.rereadFailed[i] = true
		m.fail(d.err)
		return
	}
	for _, v := range d.views { // Vet(key) returns every type sharing the key
		if v.Type == m.vet.views[i].Type {
			m.vet.views[i] = v
			m.showView(i)
			return
		}
	}
	m.dropView(i)
}

// dropView removes view i, whose type no longer exists, keeping each
// remaining view's re-read failure.
func (m *Model) dropView(i int) {
	m.vet.views = append(m.vet.views[:i], m.vet.views[i+1:]...)
	failed := map[int]bool{}
	for j := range m.vet.rereadFailed {
		switch {
		case j < i:
			failed[j] = true
		case j > i:
			failed[j-1] = true
		}
	}
	m.vet.rereadFailed = failed
	if len(m.vet.views) == 0 {
		m.overlay = ovNone
		m.say("The component is no longer vendored with that type; nothing left to review")
		return
	}
	m.showView(min(i, len(m.vet.views)-1))
}

func (m *Model) openVet(views []app.VetView) {
	m.vet = vetState{views: views, rereadFailed: map[int]bool{}}
	m.overlay = ovVet
	if m.msg == refusedMsg {
		m.msg, m.msgErr = "", false // the review answers it
	}
	m.showView(0)
}

// showView shows view i at its top, its end not yet seen.
func (m *Model) showView(i int) {
	m.vet.cur, m.vet.seen, m.vet.rows, m.scroll = i, false, nil, 0
	m.checkSeen()
}

// vetGeometry is the overlay body's row width and visible rows, as
// render draws it.
func (m *Model) vetGeometry() (rowW, shown int) { return boxInner(m.w, m.bodyHeight()) }

func (m *Model) vetRows() []string {
	rowW, _ := m.vetGeometry()
	if m.vet.rows == nil || m.vet.rowsW != rowW {
		m.vet.rows, m.vet.rowsW = wrapLines(m.vetBody(m.vet.views[m.vet.cur]), rowW), rowW
	}
	return m.vet.rows
}

// checkSeen clamps the scroll to the last screenful and marks the end
// seen once the last row is on screen. Update calls it after every key,
// resize and change of view.
func (m *Model) checkSeen() {
	if m.overlay != ovVet || len(m.vet.views) == 0 {
		return
	}
	rows := m.vetRows()
	_, shown := m.vetGeometry()
	m.scroll = max(0, min(m.scroll, len(rows)-shown))
	// below 9 rows or 6 columns dotcrate draws more than the terminal shows,
	// so the terminal itself may cut off the last row
	if m.scroll+shown >= len(rows) && m.h >= 9 && m.w >= 6 {
		m.vet.seen = true
	}
}

// multiRows is multi-line text as escaped rows; rows after the first
// start with indent.
func multiRows(s, first, indent string, st *lipgloss.Style) []row {
	var out []row
	for i, l := range textLines(s) {
		p := indent
		if i == 0 {
			p = first
		}
		out = append(out, row{text: p + textfmt.Escape(l), st: st})
	}
	return out
}

// vetBody is what printVet prints for v, in its order.
func (m *Model) vetBody(v app.VetView) []row {
	var out []row
	if len(m.dirty) > 0 {
		out = append(out, row{text: "Lists what the saved install.yml selects; staged edits are not included.", st: &stWarn}, row{})
	}
	if v.Source != "" {
		out = append(out, row{text: "from upstream/" + textfmt.EscapeLine(v.Source)})
	}
	if v.Refused != "" {
		return append(out, multiRows(v.Refused, "Cannot be approved: ", "  ", &stErr)...)
	}
	if v.Base != "" {
		out = append(out, row{text: "Changes since snapshot " + textfmt.EscapeLine(v.Base) + ", the newest this ledger approves"})
	} else {
		out = append(out, row{text: "No approved snapshot of this component on this machine: showing every file"})
	}
	if len(v.Findings) > 0 {
		out = append(out, row{})
	}
	for _, f := range v.Findings {
		glyph, st := "!", &stWarn
		if f.Level == "error" {
			glyph, st = "✗", &stErr
		}
		lead := glyph + " " + textfmt.EscapeLine(f.Gate) + " " + textfmt.EscapeLine(f.Path) + "  "
		out = append(out, multiRows(f.Message, lead, "    ", st)...)
	}
	out = append(out, row{})
	if len(v.Files) == 0 {
		out = append(out, row{text: "No file changed"})
	} else {
		old := "snapshot " + v.Base
		if v.Base == "" {
			old = "(no approved snapshot)"
		}
		out = append(out, diffRows(app.DiffView{Files: v.Files}, old, "upstream/"+v.Source, true)...)
	}
	return append(out, row{}, row{text: "digest " + textfmt.EscapeLine(v.Digest), st: &stBold})
}

// canApprove is when y works: the end has been on screen, the view can
// be approved and is not yet, and dotcrate was started on a terminal.
func (m *Model) canApprove() bool {
	v := m.vet.views[m.vet.cur]
	return m.vet.seen && v.ID != "" && !v.Approved && !m.vet.rereadFailed[m.vet.cur] && m.approval
}

func (m *Model) vetKey(s string) tea.Cmd {
	if len(m.vet.views) == 0 {
		if s == "esc" {
			m.overlay = ovNone
		}
		return nil
	}
	switch s {
	case "esc":
		m.overlay = ovNone
		if left := m.vet.notApproved(); left > 0 {
			m.say("Approved %d; %d not approved, install refuses them until they are", m.vet.approved, left)
		} else {
			m.say("Approved %d; every component this review listed is approved", m.vet.approved)
		}
	case "n":
		if m.vet.cur+1 < len(m.vet.views) {
			m.showView(m.vet.cur + 1)
		}
	case "p":
		if m.vet.cur > 0 {
			m.showView(m.vet.cur - 1)
		}
	case "g", "home":
		m.scroll = 0
	case "G", "end":
		m.scroll = len(m.vetRows())
	case "y":
		if m.canApprove() {
			return m.approve()
		}
	case "V":
		return m.startReview()
	default:
		m.scrollKey(s)
	}
	return nil
}

func (m *Model) approve() tea.Cmd {
	i := m.vet.cur
	v := m.vet.views[i]
	err := m.f.Approve(v.ID)
	switch {
	case err == nil:
		m.ok()
		m.vet.views[i].Approved = true
		m.vet.approved++
		m.reload()
		if m.vet.notApproved() == 0 {
			m.say("Approved; every component this review listed is approved")
		} else {
			m.say("Approved; n for the next component")
		}
	case errors.Is(err, app.ErrDigestChanged):
		m.msgErr, m.msg = true, fmt.Sprintf("✗ %s changed since it was shown; showing it again", textfmt.EscapeLine(v.Key))
		return m.rereadView(i)
	case errors.Is(err, app.ErrUnknownReview):
		// the TUI uses each ID once, so this is a bug: start over
		m.fail(err)
		return m.startReview()
	default:
		m.fail(err)
	}
	return nil
}

func (m *Model) vetView(w, h int) []string {
	if len(m.vet.views) == 0 {
		return box(runningTitle("vet"), nil, w, h, true)
	}
	v := m.vet.views[m.vet.cur]
	title := fmt.Sprintf("Review %d of %d: %s (%s)", m.vet.cur+1, len(m.vet.views), textfmt.EscapeLine(v.Key), v.Type)
	if v.Approved {
		title += " · approved"
	}
	_, shown := boxInner(w, h)
	return box(title, scrolled(m.vetRows(), m.scroll, shown), w, h, true)
}

// vetFooter puts the key hint before the last message, so neither a
// message nor fit's cut at the right edge can hide whether y works.
func (m *Model) vetFooter() string {
	if len(m.vet.views) == 0 {
		return fit(" "+runningTitle("vet"), m.w)
	}
	v := m.vet.views[m.vet.cur]
	var approveHint string
	switch {
	case v.Refused != "":
		approveHint = "cannot be approved"
	case v.Approved:
		approveHint = "Already approved"
	case m.vet.rereadFailed[m.vet.cur]:
		approveHint = "V starts a fresh review"
	case !m.approval:
		approveHint = "Approval is off: dotcrate was not started on a terminal"
	case !m.vet.seen:
		approveHint = "scroll to the end to approve"
	default:
		approveHint = stAccent.Render("y approve")
	}
	keys := renderHints([]hint{{"j/k", "scroll"}, {"n/p", "next/previous"}, {"esc", "close"}})
	msg := ""
	if m.msg != "" {
		msg = m.msg + "   "
		if m.msgErr {
			msg = stErr.Render(m.msg) + "   "
		}
	}
	return fit(" "+approveHint+"   "+msg+keys, m.w)
}
