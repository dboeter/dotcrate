package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// shownComponents are the components of the shown type that match the
// filter, in discovery order.
func (m *Model) shownComponents() []app.ComponentView {
	var out []app.ComponentView
	for _, c := range m.comps {
		if c.Type != m.cType {
			continue
		}
		if f := strings.ToLower(m.cFilter); f != "" &&
			!strings.Contains(strings.ToLower(c.Installed), f) && !strings.Contains(strings.ToLower(c.Origin), f) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (m *Model) componentsKey(s string) {
	cs := m.shownComponents()
	if (m.detail || m.focus[tabComponents] == 1) && m.scrollKey(s) {
		return
	}
	if move(&m.cCur, s, len(cs)) {
		m.scroll = 0
		return
	}
	switch s {
	case "h", "left":
		m.cCol = max(m.cCol-1, 0)
		return
	case "l", "right":
		m.cCol = min(m.cCol+1, max(0, len(m.rts)-1))
		return
	case "t":
		switch m.cType {
		case app.Skills:
			m.cType = app.Agents
		case app.Agents:
			m.cType = app.Hooks
		default:
			m.cType = app.Skills
		}
		m.cCur, m.scroll = 0, 0
		return
	case "enter":
		m.openDetail(tabComponents)
		return
	}
	if len(m.rts) == 0 {
		return
	}
	rt := m.rts[min(m.cCol, len(m.rts)-1)]
	switch s {
	case "m":
		m.selectAll(rt)
		return
	case "p":
		m.askPreset(rt)
		return
	}
	if len(cs) == 0 {
		return
	}
	c := cs[min(m.cCur, len(cs)-1)]
	switch s {
	case "space":
		on := c.Runtimes[rt.Name] != app.Included
		if p := rt.Lists[m.cType].Preset; p != "" {
			m.ask = presetAsk{runtime: rt.Name, preset: p, skill: c.Installed, on: on}
			m.overlay = ovPreset
			return
		}
		m.toggle(rt, c.Installed, on)
	case "r":
		key := c.Origin + "/" + c.Name
		m.edit("install "+key+" as (empty: shipped name)", c.Installed, false, func(m *Model, v string) {
			if _, err := m.f.SetOverride(key, strings.TrimSpace(v)); err != nil {
				m.fail(err)
				return
			}
			m.ok()
			m.reload()
			m.say("Override for %s staged.", key)
		})
	}
}

// selectAll makes the runtime's list plain "all": every component of
// the type is selected, the ones added to the config later too.
func (m *Model) selectAll(rt app.RuntimeView) {
	if !slices.Contains(rt.Types, m.cType) {
		m.msgErr, m.msg = true, fmt.Sprintf("✗ %s has no destination for %s.", rt.Name, m.cType)
		return
	}
	if p := rt.Lists[m.cType].Preset; p != "" {
		m.msgErr, m.msg = true, fmt.Sprintf("✗ %s uses preset %s: press p for its own list first.", rt.Name, p)
		return
	}
	if _, err := m.f.SetExclude(rt.Name, m.cType, nil); err != nil {
		m.fail(err)
		return
	}
	m.ok()
	m.reload()
	m.say("Every one of the %s is selected on %s (staged).", m.cType, rt.Name)
}

// selectedCount is how many components of the active type rt selects.
func (m *Model) selectedCount(rt app.RuntimeView) int {
	on := 0
	for _, c := range m.comps {
		if c.Type == m.cType && c.Runtimes[rt.Name] == app.Included {
			on++
		}
	}
	return on
}

// countLabel is the matrix's "selected" row for one runtime: how many
// components of the type it selects, of the ones it can take.
func (m *Model) countLabel(rt app.RuntimeView) string {
	if !slices.Contains(rt.Types, m.cType) {
		return "n/a"
	}
	all := 0
	for _, c := range m.comps {
		if c.Type == m.cType {
			all++
		}
	}
	return fmt.Sprintf("%d/%d", m.selectedCount(rt), all)
}

func (m *Model) cell(c app.ComponentView, rt app.RuntimeView) string {
	switch c.Runtimes[rt.Name] {
	case app.Included:
		return stOK.Render(" ✓ ")
	case app.Unsupported:
		return stDim.Render("n/a")
	}
	return stDim.Render(" ○ ")
}

func (m *Model) componentsView(w, h int) []string {
	wide := w >= wideAt
	if m.detail && !wide {
		return m.componentDetail(w, h)
	}
	masterW := w
	if wide {
		// the matrix widens past 55% when it needs to, so each runtime
		// column keeps room for its label
		masterW = min(max(w*55/100, 4+36+7*len(m.rts)), w-40)
	}
	inner := masterW - 4
	// runtime columns fit their names with a space after, when there is
	// room, never squeezing name and origin below 32 cells together
	colW := 6
	for _, rt := range m.rts {
		colW = max(colW, len(rt.Name)+2)
	}
	if n := len(m.rts); n > 0 {
		colW = max(7, min(colW, (inner-2-34)/n))
	}
	nameW := max(12, (inner-2-colW*len(m.rts))*45/100)
	originW := max(8, inner-2-colW*len(m.rts)-nameW-2)
	head := stDim.Render(fit("Installed", nameW)+" "+fit("Origin", originW)) + " "
	sel := fit("", nameW) + " " + fit("selected", originW) + " "
	from, presets := fit("", nameW)+" "+fit("preset", originW)+" ", false
	for i, rt := range m.rts {
		p := rt.Lists[m.cType].Preset
		from, presets = from+fit(textfmt.EscapeLine(p), colW-1)+" ", presets || p != ""
		label := fit(textfmt.EscapeLine(rt.Name), colW-1) + " "
		if i == m.cCol {
			label = stAccent.Render(label)
		} else {
			label = stDim.Render(label)
		}
		head += label
		sel += fit(m.countLabel(rt), colW)
	}
	lines := []string{"  " + head, "  " + stDim.Render(sel)}
	if presets {
		lines = append(lines, "  "+stDim.Render(from))
	}
	lines = append(lines, "  "+stChrome.Render(rule(inner-2)))
	cs := m.shownComponents()
	start, end := window(len(cs), m.cCur, h-2-len(lines)-2)
	for i := start; i < end; i++ {
		c := cs[i]
		name := textfmt.EscapeLine(c.Installed)
		if c.Installed != c.Name {
			name += " *"
		}
		row := fit(name, nameW) + " " + fit(textfmt.EscapeLine(c.Origin), originW) + " "
		for j, rt := range m.rts {
			cell := m.cell(c, rt)
			if i == m.cCur && j == m.cCol && m.focus[tabComponents] == 0 {
				cell = stCell.Render(ansi.Strip(cell))
			}
			row += cell + strings.Repeat(" ", max(0, colW-3))
		}
		if i == m.cCur {
			lines = append(lines, "› "+row)
		} else {
			lines = append(lines, "  "+row)
		}
	}
	if len(cs) == 0 {
		lines = append(lines, "  No components match.")
	}
	for len(lines) < h-4 {
		lines = append(lines, "")
	}
	lines = append(lines, "", "  "+stDim.Render("✓ selected  ○ not selected  n/a not taken  * renamed"))
	kind := map[app.ComponentType]string{app.Skills: "Skills", app.Agents: "Agent definitions", app.Hooks: "Hooks"}[m.cType]
	title := fmt.Sprintf("%s: %d", kind, len(cs))
	if m.cFilter != "" {
		title += "   filter: " + m.cFilter
	} else {
		title += "   / filter"
	}
	master := box(title, lines, masterW, h, m.focus[tabComponents] == 0)
	if !wide {
		return master
	}
	return sideBySide(master, m.componentDetail(w-masterW-1, h))
}

func (m *Model) componentDetail(w, h int) []string {
	cs := m.shownComponents()
	focused := m.focus[tabComponents] == 1 || m.detail
	if len(cs) == 0 {
		return box("Detail", nil, w, h, focused)
	}
	c := cs[min(m.cCur, len(cs)-1)]
	key := "comp|" + c.Preview + "|" + c.Installed
	body, ok := m.cache[key]
	if !ok {
		body = []string{stDim.Render("Origin      ") + textfmt.EscapeLine(c.Origin)}
		if c.Installed != c.Name {
			body = append(body, stDim.Render("Shipped as  ")+textfmt.EscapeLine(c.Name)+", renamed by override")
		}
		label := "Selected by "
		for _, rt := range m.rts {
			if c.Runtimes[rt.Name] == app.Included {
				for i, l := range wrapWords(textfmt.EscapeLine(rt.Name+": "+m.why(rt, c.Type)), w-6-len(label)) {
					if i > 0 {
						l = "  " + l
					}
					body = append(body, stDim.Render(label)+l)
					label = "            "
				}
			}
		}
		body = append(body, stDim.Render("File        ")+m.short(c.Preview), "")
		data, err := m.f.File(c.Preview)
		if err != nil {
			body = append(body, stErr.Render("✗ "+errLine(err)))
		} else {
			body = append(body, fileLines(string(data))...)
		}
		m.cache[key] = body
	}
	return box(c.Installed, m.scrolledBy(body, h-2), w, h, focused)
}
