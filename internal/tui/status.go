package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// stRow is one row of the Status master pane: an owner group, one
// verdict, or the fold that holds an owner's OK verdicts.
type stRow struct {
	kind  int // rowGroup, rowVerdict, rowFold
	owner string
	v     app.VerdictView
	text  string
	dir   string // the group's common directory, which its rows leave out
}

const (
	rowGroup = iota
	rowVerdict
	rowFold
)

// statusRows groups verdicts by owner, discrepancies first. A group
// with something to fix starts expanded; OK verdicts stay folded until
// opened.
func (m *Model) statusRows() []stRow {
	by := map[string][]app.VerdictView{}
	for _, v := range m.verdicts {
		by[v.Owner] = append(by[v.Owner], v)
	}
	var rows []stRow
	for _, o := range m.owners() {
		vs := by[o]
		if len(vs) == 0 {
			continue
		}
		var bad, good []app.VerdictView
		c := map[string]int{}
		for _, v := range vs {
			c[v.Code]++
			if v.Code == "OK" {
				good = append(good, v)
			} else {
				bad = append(bad, v)
			}
		}
		var parts []string
		for _, code := range []string{"DRIFTED", "MISSING", "STALE", "OK"} {
			if c[code] > 0 {
				word := map[string]string{"DRIFTED": "drifted", "MISSING": "missing", "STALE": "stale", "OK": "OK"}[code]
				parts = append(parts, fmt.Sprintf("%d %s", c[code], word))
			}
		}
		open, set := m.expanded[o]
		if !set {
			open = len(bad) > 0
		}
		glyph := "▸"
		if open {
			glyph = "▾"
		}
		paths := make([]string, len(vs))
		for i, v := range vs {
			paths[i] = m.shorten(v.Destination)
		}
		dir := textfmt.EscapeLine(commonDir(paths))
		rows = append(rows, stRow{kind: rowGroup, owner: o, dir: dir, text: fmt.Sprintf("%s %-12s %s", glyph, textfmt.EscapeLine(o), strings.Join(parts, ", "))})
		if !open {
			continue
		}
		for _, v := range bad {
			rows = append(rows, stRow{kind: rowVerdict, owner: o, v: v, dir: dir})
		}
		if len(good) == 0 {
			continue
		}
		if m.okOpen[o] {
			rows = append(rows, stRow{kind: rowFold, owner: o, text: fmt.Sprintf("  ▾ %d OK", len(good))})
			for _, v := range good {
				rows = append(rows, stRow{kind: rowVerdict, owner: o, v: v, dir: dir})
			}
		} else {
			rows = append(rows, stRow{kind: rowFold, owner: o, text: fmt.Sprintf("  ▸ %d OK", len(good))})
		}
	}
	return rows
}

// commonDir is the directory every path shares, when it is more than a
// root or home: the group row shows it once, so each row shows the part
// that tells destinations apart.
func commonDir(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	sep := string(filepath.Separator)
	common := strings.Split(filepath.Dir(paths[0]), sep)
	for _, p := range paths[1:] {
		parts := strings.Split(filepath.Dir(p), sep)
		n := 0
		for n < len(common) && n < len(parts) && common[n] == parts[n] {
			n++
		}
		common = common[:n]
	}
	dir := strings.Join(common, sep)
	if len(common) < 2 || dir == "~" || strings.Trim(dir, sep) == "" {
		return ""
	}
	return dir
}

// relTo is p without the group directory dir.
func relTo(p, dir string) string {
	if dir == "" {
		return p
	}
	return strings.TrimPrefix(p, dir+string(filepath.Separator))
}

func (m *Model) statusCursor() (stRow, bool) {
	rows := m.statusRows()
	if len(rows) == 0 {
		return stRow{}, false
	}
	m.stCur = min(m.stCur, len(rows)-1)
	return rows[m.stCur], true
}

func (m *Model) statusKey(s string) {
	rows := m.statusRows()
	if (m.detail || m.focus[tabStatus] == 1) && m.scrollKey(s) {
		return
	}
	if move(&m.stCur, s, len(rows)) {
		m.compare, m.scroll = "", 0
		return
	}
	r, ok := m.statusCursor()
	if !ok {
		return
	}
	switch s {
	case "enter":
		switch r.kind {
		case rowGroup:
			open, set := m.expanded[r.owner]
			if !set {
				open = slices.ContainsFunc(m.verdicts, func(v app.VerdictView) bool { return v.Owner == r.owner && v.Code != "OK" })
			}
			m.expanded[r.owner] = !open
		case rowFold:
			m.okOpen[r.owner] = !m.okOpen[r.owner]
		default:
			m.openDetail(tabStatus)
		}
	case "[", "]":
		if r.kind != rowVerdict {
			return
		}
		gens, err := m.f.Backups(r.v.Destination)
		if err != nil {
			m.fail(err)
			return
		}
		gens = newestFirst(gens)
		n := m.comparePos(gens)
		if s == "]" {
			n = min(n+1, len(gens))
		} else {
			n = max(n-1, 0)
		}
		m.compare = ""
		if n > 0 {
			m.compare = gens[n-1]
		}
		m.scroll = 0
	case "a":
		if r.kind != rowVerdict {
			return
		}
		if why := adoptBlocked(r.v); why != "" {
			m.msgErr, m.msg = true, "✗ Adopt unavailable: "+why
			return
		}
		rel, err := m.f.Adopt(r.v.Destination)
		if err != nil {
			if errors.Is(err, app.ErrNotAdoptable) {
				m.msgErr, m.msg = true, "✗ Adopt unavailable: "+errLine(err)
				return
			}
			m.fail(err)
			return
		}
		m.ok()
		m.reload()
		m.say("Adopted %s.", rel)
	case "b":
		if r.kind != rowVerdict {
			return
		}
		gens, err := m.f.Backups(r.v.Destination)
		if err != nil {
			m.fail(err)
			return
		}
		gen := m.compare
		if gen == "" {
			m.msgErr, m.msg = true, "✗ Restore: pick a backup with [ or ] first."
			return
		}
		if !slices.Contains(gens, gen) {
			m.compare = ""
			m.msgErr, m.msg = true, "✗ Restore: backup "+gen+" was pruned since it was picked; pick again."
			return
		}
		changed, err := m.f.Restore(r.v.Destination, gen)
		if err != nil {
			m.fail(err)
			return
		}
		m.ok()
		// the restore adds a backup generation, so the numbering shifts
		m.compare, m.scroll = "", 0
		m.reload()
		if !changed {
			m.say("Restored nothing: %s already holds backup %s.", m.short(r.v.Destination), gen)
			return
		}
		m.say("Restored %s. It reads DRIFTED until install; a adopts it into the config.", gen)
	}
}

// newestFirst returns Backups' generations (oldest first) newest first,
// the order the detail pane numbers them in.
func newestFirst(gens []string) []string {
	gens = slices.Clone(gens)
	slices.Reverse(gens)
	return gens
}

// comparePos is the 1-based position of the picked backup in gens
// (newest first), or 0 when none is picked or it was pruned.
func (m *Model) comparePos(gens []string) int {
	if m.compare == "" {
		return 0
	}
	return slices.Index(gens, m.compare) + 1
}

// adoptBlocked says why a verdict cannot be adopted, before asking the
// facade, so the detail pane can show it.
func adoptBlocked(v app.VerdictView) string {
	switch {
	case v.Code != "DRIFTED":
		return "only a DRIFTED file can be adopted."
	case v.Origin == "":
		return "this file comes from no component."
	case v.Origin != "own":
		return "upstream/" + v.Origin + " is machine-managed. Install restores the vendored version."
	}
	return ""
}

func (m *Model) statusView(w, h int) []string {
	rows := m.statusRows()
	masterW := w
	wide := w >= wideAt
	if wide {
		masterW = w * 55 / 100
	}
	if m.detail && !wide {
		return m.statusDetail(w, h)
	}
	attention := 0
	for _, v := range m.verdicts {
		if v.Code != "OK" {
			attention++
		}
	}
	var lines []string
	if attention == 0 && len(m.verdicts) > 0 {
		lines = append(lines, stOK.Render(fmt.Sprintf("All %d destinations match the plan.", len(m.verdicts))), "")
	}
	if m.planErr != "" {
		lines = append(lines, stErr.Render("✗ The staged config does not compose: "+textfmt.EscapeLine(m.planErr)), "")
	}
	inner := masterW - 4
	start, end := window(len(rows), m.stCur, h-2-len(lines))
	for i := start; i < end; i++ {
		r := rows[i]
		text := r.text
		switch r.kind {
		case rowGroup:
			if r.dir != "" {
				text += "   " + stDim.Render(r.dir+string(filepath.Separator))
			}
		case rowVerdict:
			text = "  " + verdictWord(r.v.Code) + " " + fitPath(relTo(m.short(r.v.Destination), r.dir)+keySuffix(r.v), inner-15)
		}
		lines = append(lines, cursorRow(text, i == m.stCur && m.focus[tabStatus] == 0, inner))
	}
	title := fmt.Sprintf("Needs attention: %d of %d", attention, len(m.verdicts))
	master := box(title, lines, masterW, h, m.focus[tabStatus] == 0)
	if !wide {
		return master
	}
	return sideBySide(master, m.statusDetail(w-masterW-1, h))
}

func (m *Model) statusDetail(w, h int) []string {
	r, ok := m.statusCursor()
	if !ok || r.kind != rowVerdict {
		return box("Detail", []string{"Select a destination to see its diff."}, w, h, m.focus[tabStatus] == 1)
	}
	v := r.v
	key := fmt.Sprintf("status|%s|%s|%s", v.Destination, v.Key, m.compare)
	body, cached := m.cache[key]
	if !cached {
		body = m.verdictDetail(v)
		m.cache[key] = body
	}
	return box(v.Destination, m.scrolledBy(body, h-2), w, h, m.focus[tabStatus] == 1 || m.detail)
}

func (m *Model) verdictDetail(v app.VerdictView) []string {
	var lines []string
	from := "no component (STALE: not in the plan any more)"
	if v.Origin != "" {
		from = v.Origin + "/" + v.Component
		if v.Installed != "" && v.Installed != v.Component {
			from += ", renamed to " + v.Installed
		}
	} else if v.Code != "STALE" {
		from = "dotcrate itself (shared)"
	}
	lines = append(lines, stDim.Render("From     ")+textfmt.EscapeLine(from))
	gens, err := m.f.Backups(v.Destination)
	if err != nil {
		return append(lines, stErr.Render("✗ "+errLine(err)))
	}
	gens = newestFirst(gens)
	n := m.comparePos(gens) // 0 also when the picked backup was pruned
	cmp := "installed vs plan"
	if n > 0 {
		cmp = fmt.Sprintf("backup %d of %d, %s vs installed", n, len(gens), m.compare)
	}
	lines = append(lines, stDim.Render("Compare  ")+textfmt.EscapeLine(cmp)+"     "+stDim.Render(fmt.Sprintf("[ / ] backups (%d)", len(gens))), "")

	var d app.DiffView
	var oldL, newL string
	if n > 0 {
		d, err = m.f.BackupDiff(v.Destination, m.compare)
		oldL, newL = "backup "+m.compare, "installed: what "+v.Owner+" has now"
	} else {
		d, err = m.f.Diff(v.Destination)
		oldL, newL = "installed: what "+v.Owner+" has now", "plan: what install writes"
	}
	if err != nil {
		return append(lines, stErr.Render("✗ "+errLine(err)))
	}
	switch {
	case v.Code == "MISSING" && n == 0:
		lines = append(lines, "Not installed. The plan writes:", "")
		lines = append(lines, diffLines(d, "(nothing)", "plan: what install writes")...)
	case v.Code == "STALE" && n == 0:
		lines = append(lines, "Not in the plan any more. Install "+staleText(v)+".")
	default:
		lines = append(lines, diffLines(d, oldL, newL)...)
	}
	lines = append(lines, "", stChrome.Render("──"))
	if why := adoptBlocked(v); why != "" {
		lines = append(lines, stDim.Render("a  Adopt unavailable: "+textfmt.EscapeLine(why)))
	} else {
		lines = append(lines, "a  Adopt: copy the installed version into the config")
	}
	switch v.Code {
	case "MISSING":
		lines = append(lines, "i  Install: write the plan version")
	case "STALE":
		lines = append(lines, "i  Install "+staleText(v))
	case "DRIFTED":
		lines = append(lines, "i  Install: back up the installed file, write the plan version")
	}
	if n > 0 {
		lines = append(lines, "b  Restore: write this backup over the installed file (backed up first)")
	} else {
		lines = append(lines, stDim.Render("b  Restore: pick a backup with [ or ] first"))
	}
	return lines
}

// staleText says what install does with a STALE file or key.
func staleText(v app.VerdictView) string {
	what := "the file"
	if v.Key != "" {
		what = "the key"
	}
	switch v.Action {
	case "delete":
		return "removes " + what
	case "retire":
		return "backs up the edited file and removes it"
	case "release":
		if v.Key != "" {
			return "leaves the key in place and stops managing it"
		}
		return "leaves the edited file in place and stops managing it"
	case "release-other":
		return "leaves what stands there and stops managing it"
	case "refuse":
		return "stops: it cannot handle " + what
	}
	return "only stops managing it: " + what + " is already gone"
}

// keySuffix names the owned path of a settings file verdict.
func keySuffix(v app.VerdictView) string {
	if v.Key == "" {
		return ""
	}
	return "#" + textfmt.EscapeLine(v.Key)
}
