package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// changes is the change report of the last update, or install that fetched, in
// this session; nothing persists it (TUI spec decision 7).
func (m *Model) changes() []app.ChangeView {
	if m.report == nil {
		return nil
	}
	return m.report.Changes
}

func (m *Model) sourcesKey(s string) {
	switch m.focus[tabSources] {
	case 0:
		if move(&m.sCur, s, len(m.sources)) {
			return
		}
	case 1:
		if move(&m.oCur, s, len(m.overrides)) {
			return
		}
	case 2:
		if m.review != "" {
			switch s {
			case "j", "down":
				m.scroll++
				return
			case "k", "up":
				m.scroll = max(0, m.scroll-1)
				return
			}
		} else if move(&m.chCur, s, len(m.changes())) {
			return
		}
	}
	switch s {
	case "enter":
		switch m.focus[tabSources] {
		case 0:
			if len(m.sources) > 0 {
				m.review, m.scroll = "upstream/"+m.sources[min(m.sCur, len(m.sources)-1)].Name, 0
				m.reviewFromSource = true
				m.focus[tabSources], m.detail = 2, m.w < wideAt
			}
		case 2:
			if cs := m.changes(); len(cs) > 0 {
				m.review, m.scroll = cs[min(m.chCur, len(cs)-1)].Path, 0
				m.reviewFromSource = false
				m.detail = m.w < wideAt
			}
		}
	case "e":
		switch m.focus[tabSources] {
		case 0:
			if len(m.sources) == 0 {
				return
			}
			src := m.sources[min(m.sCur, len(m.sources)-1)]
			ref := src.Ref
			if src.StagedRef != "" {
				ref = src.StagedRef
			}
			m.edit("ref for "+src.Name, ref, false, func(m *Model, v string) {
				if err := m.f.SetRef(src.Name, strings.TrimSpace(v)); err != nil {
					m.fail(err)
					return
				}
				m.ok()
				m.reload()
				m.say("Ref for %s staged. Press u to save it and move this source's pin.", src.Name)
			})
		case 1:
			if len(m.overrides) == 0 {
				return
			}
			o := m.overrides[min(m.oCur, len(m.overrides)-1)]
			m.edit("install "+o.Key+" as (empty: remove)", o.Installed, false, func(m *Model, v string) {
				m.setOverride(o.Key, strings.TrimSpace(v))
			})
		}
	case "u":
		// a staged ref goes through the save overlay first; start keeps
		// m.updating across it
		if m.focus[tabSources] == 0 && len(m.sources) > 0 {
			m.updating = m.sources[min(m.sCur, len(m.sources)-1)].Name
			m.next = m.start("update")
		}
	case "A":
		m.askAdd()
	case "v":
		if m.focus[tabSources] == 0 {
			m.next = m.askBrowseSource()
		}
	case "a":
		m.edit("override (origin/name: installed-name)", "", false, func(m *Model, v string) {
			key, name, ok := strings.Cut(v, ":")
			if !ok || strings.TrimSpace(key) == "" || strings.TrimSpace(name) == "" {
				m.msgErr, m.msg = true, "✗ Write the override as origin/name: installed-name. Nothing staged."
				return
			}
			m.setOverride(strings.TrimSpace(key), strings.TrimSpace(name))
		})
	case "d":
		if m.focus[tabSources] != 1 || len(m.overrides) == 0 {
			return
		}
		m.setOverride(m.overrides[min(m.oCur, len(m.overrides)-1)].Key, "")
	}
}

func (m *Model) setOverride(key, installed string) {
	if _, err := m.f.SetOverride(key, installed); err != nil {
		m.fail(err)
		return
	}
	m.ok()
	m.reload()
	if installed == "" {
		m.say("Override for %s removed (staged).", key)
	} else {
		m.say("%s installs as %s (staged).", key, installed)
	}
}

func (m *Model) sourcesView(w, h int) []string {
	wide := w >= wideAt
	if m.detail && !wide {
		return m.reviewPane(w, h)
	}
	leftW := w
	if wide {
		leftW = w * 55 / 100
	}
	inner := leftW - 4
	srcH := min(max(len(m.sources), 1)+4, h*2/3)
	sl := []string{"  " + stDim.Render(fit("Origin", inner/2-2)+fit("Ref", inner/4)+"Pinned")}
	start, end := window(len(m.sources), m.sCur, srcH-3)
	for i := start; i < end; i++ {
		s := m.sources[i]
		ref := textfmt.EscapeLine(s.Ref)
		if s.StagedRef != "" {
			ref = stWarn.Render("● " + textfmt.EscapeLine(s.StagedRef))
		}
		row := fit(textfmt.EscapeLine(s.Name), inner/2-3) + " " + fit(ref, inner/4-1) + " " + stDim.Render(textfmt.EscapeLine(textfmt.Short(s.Pin)))
		sl = append(sl, cursorRow(row, i == m.sCur && m.focus[tabSources] == 0, inner))
	}
	if len(m.sources) == 0 {
		sl = append(sl, "  No upstream sources in sources.yml. "+stBold.Render("A")+" adds one.")
	}
	left := box("Upstream sources", sl, leftW, srcH, m.focus[tabSources] == 0)

	ol := []string{"  " + stDim.Render(fit("Component", inner/2-2)+"Installed as")}
	start, end = window(len(m.overrides), m.oCur, h-srcH-3)
	for i := start; i < end; i++ {
		o := m.overrides[i]
		ol = append(ol, cursorRow(fit(textfmt.EscapeLine(o.Key), inner/2-3)+" "+textfmt.EscapeLine(o.Installed), i == m.oCur && m.focus[tabSources] == 1, inner))
	}
	if len(m.overrides) == 0 {
		ol = append(ol, "  No overrides. "+stBold.Render("a")+" adds one.")
	}
	left = append(left, box("Overrides", ol, leftW, h-srcH, m.focus[tabSources] == 1)...)
	if !wide {
		if m.focus[tabSources] == 2 {
			return m.reviewPane(w, h)
		}
		return left
	}
	return sideBySide(left, m.reviewPane(w-leftW-1, h))
}

func (m *Model) reviewPane(w, h int) []string {
	focused := m.focus[tabSources] == 2 || m.detail
	if m.review != "" {
		key := "review|" + m.review
		body, ok := m.cache[key]
		if !ok {
			body = m.reviewDiff(m.review)
			m.cache[key] = body
		}
		return box("Review: "+textfmt.EscapeLine(m.review), m.scrolledBy(body, h-2), w, h, focused)
	}
	cs := m.changes()
	title := "Review"
	var lines []string
	if m.report != nil && (m.report.Verb == "update" || (m.report.Verb == "install" && len(m.report.Changes) > 0)) {
		title = "Review: last dotcrate " + m.report.Verb
	}
	if len(cs) == 0 {
		cols, _ := boxInner(w, h)
		for _, p := range []string{
			"No change report this session. An update, or an install that fetches, run here lists its changes; one run from the CLI printed them there.",
			"Enter on a source diffs its newest snapshot (the tree before its last changing sync) against upstream/ now.",
		} {
			lines = append(lines, strings.Split(ansi.Wrap(p, cols, ""), "\n")...)
			lines = append(lines, "")
		}
	}
	start, end := window(len(cs), m.chCur, h-6)
	for i := start; i < end; i++ {
		lines = append(lines, cursorRow(changeLine(cs[i]), i == m.chCur && focused, w-4))
	}
	if len(cs) > 0 {
		lines = append(lines, "", "Enter opens the file's diff.", "Read every listed file before you install.")
	}
	return box(title, lines, w, h, focused)
}

// reviewDiff renders the snapshot diff for "upstream/<source>" or for
// one reported file "upstream/<source>/<path>".
func (m *Model) reviewDiff(path string) []string {
	rest, ok := strings.CutPrefix(path, "upstream/")
	if !ok {
		return []string{"Nothing to diff for " + textfmt.EscapeLine(path) + "."}
	}
	source, file, _ := strings.Cut(rest, "/")
	d, err := m.f.UpstreamDiff(source)
	if err != nil {
		return []string{stErr.Render("✗ " + errLine(err))}
	}
	old := "snapshot " + d.Old
	if d.Old == "" {
		old = "(no snapshot: every file reads as added)"
	}
	if file != "" {
		var keep []app.FileDiff
		for _, f := range d.Files {
			if f.Path == file {
				keep = append(keep, f)
			}
		}
		if len(keep) == 0 {
			return []string{fmt.Sprintf("%s does not differ from the newest snapshot of %s.", textfmt.EscapeLine(file), textfmt.EscapeLine(source))}
		}
		d.Files = keep
	}
	if len(d.Files) == 0 {
		return []string{fmt.Sprintf("upstream/%s matches its newest snapshot.", textfmt.EscapeLine(source))}
	}
	return diffLines(d, old, "upstream/"+source+" now")
}
