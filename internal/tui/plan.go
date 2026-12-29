package tui

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

var gates = []string{"structural", "junk", "collision", "override", "static", "injection", "lock", "vetted", "plan"}

// shownRecords are the plan records the owner, kind and text filters
// keep.
func (m *Model) shownRecords() []app.RecordView {
	var out []app.RecordView
	for _, r := range m.recs {
		if m.ownerF != "" && r.Owner != m.ownerF || m.kindF != "" && r.Kind != m.kindF {
			continue
		}
		if f := strings.ToLower(m.pFilter); f != "" && !strings.Contains(strings.ToLower(r.Line+" "+r.Origin+"/"+r.Component), f) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func cycle(cur string, opts []string) string {
	for i, o := range opts {
		if o == cur {
			return opts[(i+1)%len(opts)]
		}
	}
	return opts[0]
}

func (m *Model) planKey(s string) {
	if m.detail {
		m.scrollKey(s)
		return
	}
	recs := m.shownRecords()
	switch m.focus[tabPlan] {
	case 0:
		if move(&m.fCur, s, len(m.finds)) {
			return
		}
	default:
		if move(&m.rCur, s, len(recs)) {
			return
		}
	}
	switch s {
	case "o":
		m.ownerF = cycle(m.ownerF, append([]string{""}, m.owners()...))
		m.rCur = 0
	case "t":
		m.kindF = cycle(m.kindF, []string{"", "render", "seed", "merge"})
		m.rCur = 0
	case "enter":
		if m.focus[tabPlan] == 0 {
			if len(m.finds) > 0 {
				m.detail, m.detailFinding, m.scroll = true, true, 0
				f := m.finds[min(m.fCur, len(m.finds)-1)]
				if _, rest := findingRows(f, m.w, m.bodyHeight()); len(rest) == 0 { // else the message is read first
					m.scroll = findingLineNo(f)
				}
			}
		} else if len(recs) > 0 {
			m.detail, m.detailFinding, m.scroll = true, false, 0
			m.detailRecordAt = recs[min(m.rCur, len(recs)-1)].Line
		}
	}
}

var lineNo = regexp.MustCompile(`(?i)\bline (\d+)`)

// findingRows is a finding's message as the rows that stay above its file
// in a pane of w by h cells, and the rest of a message that would take more
// than half of the pane. The rest scrolls with the file.
func findingRows(f app.FindingView, w, h int) (head, rest []string) {
	cols, _ := boxInner(w, h)
	msg := row{text: f.Level + "  " + f.Gate + "  " + textfmt.EscapeLine(f.Message)}
	rows := append(wrapLines([]row{msg}, cols), "")
	n := min(len(rows), h/2)
	return rows[:n:n], rows[n:]
}

// findingLineNo is where the detail scrolls to for a finding that names
// a line; the message stays above it.
func findingLineNo(f app.FindingView) int {
	if mm := lineNo.FindStringSubmatch(f.Message); mm != nil {
		n, _ := strconv.Atoi(mm[1])
		return max(0, n-1)
	}
	return 0
}

// verdictOf is dest's verdict; a settings file has one per owned path,
// and the first that is not OK speaks for the file.
func (m *Model) verdictOf(dest string) string {
	code := ""
	for _, v := range m.verdicts {
		if v.Destination != dest {
			continue
		}
		if v.Code != "OK" {
			return v.Code
		}
		code = v.Code
	}
	return code
}

func (m *Model) planView(w, h int) []string {
	if m.detail {
		return m.planDetail(w, h)
	}
	// gate bar: a failing gate is visible without scrolling
	bad := map[string]int{}
	worst := map[string]string{}
	for _, f := range m.finds {
		bad[f.Gate]++
		if f.Level == "error" {
			worst[f.Gate] = "error"
		} else if worst[f.Gate] == "" {
			worst[f.Gate] = "warning"
		}
	}
	// gates with findings first, errors before warnings: the bar is cut
	// at the right edge on a narrow terminal, and passing gates matter least
	rank := map[string]int{"error": 0, "warning": 1, "": 2}
	order := slices.Clone(gates)
	slices.SortStableFunc(order, func(a, b string) int { return rank[worst[a]] - rank[worst[b]] })
	var bar []string
	for _, g := range order {
		switch worst[g] {
		case "error":
			bar = append(bar, stErr.Render(fmt.Sprintf("✗ %s %d", g, bad[g])))
		case "warning":
			bar = append(bar, stWarn.Render(fmt.Sprintf("! %s %d", g, bad[g])))
		default:
			bar = append(bar, stOK.Render("✓")+" "+g)
		}
	}
	// one row more than the findings need: a gap above the records pane
	findH := min(max(len(m.finds)+3, 5), h/3)
	if m.planErr != "" {
		findH++
	}
	var fl []string
	if m.planErr != "" {
		fl = append(fl, stErr.Render("✗ plan does not compose: "+textfmt.EscapeLine(m.planErr)))
	}
	start, end := window(len(m.finds), m.fCur, findH-3-len(fl))
	for i := start; i < end; i++ {
		fl = append(fl, cursorRow(m.findingLine(m.finds[i], w-8), i == m.fCur && m.focus[tabPlan] == 0, w-4))
	}
	if len(m.finds) == 0 && m.planErr == "" {
		fl = append(fl, "No findings.")
	}
	head := "Gates  " + strings.Join(bar, "  ")
	top := headedBox(head, fl, w, findH, m.focus[tabPlan] == 0)

	recs := m.shownRecords()
	destW := max(20, (w-40)/2)
	rl := []string{"  " + stDim.Render(fit("Verdict", 10)+fit("Kind", 8)+fit("Owner", 13)+fit("Destination", destW)+" From")}
	rh := h - findH
	start, end = window(len(recs), m.rCur, rh-3)
	for i := start; i < end; i++ {
		r := recs[i]
		code := m.verdictOf(r.Destination)
		from := r.Renderer + " renderer"
		if r.Renderer == "" {
			from = filepath.Base(r.Source) // a settings fragment
		}
		if r.Origin != "" {
			from = r.Origin + "/" + r.Component
			if r.Installed != r.Component {
				from += " as " + r.Installed
			}
		}
		row := verdictWord(code) + fit(r.Kind, 8) + stDim.Render(fit(textfmt.EscapeLine(r.Owner), 13)) +
			fitPath(m.short(r.Destination), destW) + " " + stDim.Render(textfmt.EscapeLine(from))
		rl = append(rl, cursorRow(row, i == m.rCur && m.focus[tabPlan] == 1, w-4))
	}
	owner, kind := m.ownerF, m.kindF
	if owner == "" {
		owner = "all"
	}
	if kind == "" {
		kind = "all"
	}
	title := fmt.Sprintf("Plan: %d records   owner: %s   kind: %s", len(recs), owner, kind)
	if m.pFilter != "" {
		title += "   filter: " + m.pFilter
	}
	return append(top, box(title, rl, w, rh, m.focus[tabPlan] == 1)...)
}

func (m *Model) planDetail(w, h int) []string {
	if m.detailFinding {
		if len(m.finds) == 0 {
			m.detail = false
			return m.planView(w, h)
		}
		f := m.finds[min(m.fCur, len(m.finds)-1)]
		head, body := findingRows(f, w, h)
		data, err := m.f.File(f.Path)
		if err != nil {
			body = append(body, stDim.Render("(no file to show: "+errLine(err)+")"))
		} else {
			for i, l := range fileLines(string(data)) {
				body = append(body, stDim.Render(fmt.Sprintf("%4d  ", i+1))+l)
			}
		}
		return box(f.Path, append(head, m.scrolledBy(body, h-2-len(head))...), w, h, true)
	}
	var r app.RecordView
	for _, x := range m.recs {
		// by line: two merge records share one settings file
		if x.Line == m.detailRecordAt {
			r = x
		}
	}
	key := "rec|" + r.Line
	body, ok := m.cache[key]
	if !ok {
		from := r.Renderer + " renderer"
		if r.Renderer == "" {
			from = filepath.Base(r.Source) // a settings fragment
		}
		if r.Origin != "" {
			from = r.Origin + "/" + r.Component
			if r.Installed != r.Component {
				from += ", override renames to " + r.Installed
			}
		}
		code := m.verdictOf(r.Destination)
		body = []string{
			stDim.Render("Record   ") + textfmt.EscapeLine(r.Line),
			stDim.Render("From     ") + textfmt.EscapeLine(from),
			stDim.Render("Renderer ") + textfmt.EscapeLine(r.Renderer) + stDim.Render("   Verdict ") + verdictGlyph(code) + " " + code,
			"",
		}
		d, err := m.f.Diff(r.Destination)
		if err != nil {
			body = append(body, stErr.Render("✗ "+errLine(err)))
		} else {
			body = append(body, diffLines(d, "installed: what "+r.Owner+" has now", "plan: what install writes")...)
		}
		m.cache[key] = body
	}
	return box(r.Destination, m.scrolledBy(body, h-2), w, h, true)
}
