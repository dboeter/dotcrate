package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// A runtime whose skills come from a preset has no list of its own to
// edit. The space key then asks which of the two to change (ADR 0022),
// and p moves a runtime between a preset and its own list.

// presetAsk is the toggle the preset overlay asks about.
type presetAsk struct {
	runtime, preset, skill string
	on                     bool
}

// presetUsers names the runtimes that use the preset.
func (m *Model) presetUsers(preset string) []string {
	for _, p := range m.presets {
		if p.Name == preset {
			return p.Runtimes
		}
	}
	return nil
}

// why says which rule of install.yml selects components of type t on rt.
func (m *Model) why(rt app.RuntimeView, t app.ComponentType) string {
	l := rt.Lists[t]
	switch {
	case l.Preset != "":
		others := slices.DeleteFunc(slices.Clone(m.presetUsers(l.Preset)), func(n string) bool { return n == rt.Name })
		if len(others) == 0 {
			return "preset " + l.Preset
		}
		return "preset " + l.Preset + " (shared with " + strings.Join(others, ", ") + ")"
	case l.Mode == "all":
		return "all " + string(t)
	}
	return "its own list"
}

func (m *Model) runtime(name string) app.RuntimeView {
	for _, rt := range m.rts {
		if rt.Name == name {
			return rt
		}
	}
	return app.RuntimeView{}
}

// toggle stages c on a runtime with its own list. Deselecting the last
// component of an "all" list writes an empty list, which Toggle refuses.
func (m *Model) toggle(rt app.RuntimeView, installed string, on bool) {
	var err error
	if !on && rt.Lists[m.cType].Mode == "all" && m.selectedCount(rt) <= 1 {
		_, err = m.f.SetList(rt.Name, m.cType, []string{})
	} else {
		_, err = m.f.Toggle(rt.Name, m.cType, installed, on)
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.ok()
	m.reload()
	m.say("%s %s on %s (staged).", selectVerb(on), installed, rt.Name)
}

func selectVerb(on bool) string {
	if on {
		return "Selected"
	}
	return "Deselected"
}

func (m *Model) presetKey(s string) {
	ask := m.ask
	if (s == "p" || s == "o") && !m.presetFits() {
		return // the question is not readable as a whole, and says so
	}
	switch s {
	case "p":
		users := m.presetUsers(ask.preset)
		m.overlay = ovNone
		if _, err := m.f.TogglePreset(ask.preset, ask.skill, ask.on); err != nil {
			m.fail(err)
			return
		}
		m.ok()
		m.reload()
		m.say("Preset changed for %s (staged). See %s.", textfmt.Plural(len(users), "runtime"), tabLabel(tabStatus))
	case "o":
		m.overlay = ovNone
		if _, err := m.f.ToggleOwn(ask.runtime, ask.skill, ask.on); err != nil {
			m.fail(err)
			return
		}
		m.ok()
		m.reload()
		m.say("%s has its own list now (staged). See %s.", ask.runtime, tabLabel(tabStatus))
	case "esc":
		m.overlay = ovNone
	}
}

// presetFits reports whether the screen shows the whole question: the
// operator agrees to every runtime and skill it names.
func (m *Model) presetFits() bool {
	q := m.presetQuestion(overlayWidth(m.w))
	return len(q) <= m.bodyHeight() && ansi.StringWidth(q[0]) <= m.w
}

func (m *Model) presetOverlay(w int) []string {
	if !m.presetFits() {
		return modal("Preset", []string{"Make the terminal larger", "to read this question.", "", actions("esc", "Cancel")}, min(w, m.w), 6)
	}
	return m.presetQuestion(w)
}

// presetQuestion wraps every line, so no runtime or skill is cut.
func (m *Model) presetQuestion(w int) []string {
	ask := m.ask
	verb := "Deselects "
	if ask.on {
		verb = "Selects "
	}
	cols, _ := boxInner(w, 3)
	var body []string
	say := func(indent int, text string) {
		for _, l := range wrapWords(text, cols-indent) {
			body = append(body, strings.Repeat(" ", indent)+l)
		}
	}
	skill, runtime := textfmt.EscapeLine(ask.skill), textfmt.EscapeLine(ask.runtime)
	say(0, runtime+" takes its skills from preset "+textfmt.EscapeLine(ask.preset)+".")
	body = append(body, "", stBold.Render("p")+"  Change the preset")
	say(3, verb+skill+" on "+textfmt.EscapeLine(strings.Join(m.presetUsers(ask.preset), ", "))+".")
	body = append(body, "", stBold.Render("o")+"  Give "+runtime+" its own list")
	say(3, verb+skill+" on "+runtime+" only. Later changes of the preset no longer reach "+runtime+".")
	body = append(body, "", actions("p", "Preset", "o", "Own list", "esc", "Cancel"))
	return modal("Change the preset or one runtime?", body, w, len(body)+2)
}

// wrapWords breaks text at spaces into lines of at most w cells, and
// within a word only when the word alone is wider.
func wrapWords(text string, w int) []string {
	w = max(w, 2)
	var out []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && ansi.StringWidth(line)+1+ansi.StringWidth(word) <= w {
			line += " " + word
			continue
		}
		if line != "" {
			out = append(out, line)
		}
		pieces := wrapCells(word, w, w)
		out = append(out, pieces[:len(pieces)-1]...)
		line = pieces[len(pieces)-1]
	}
	return append(out, line)
}

// askPreset opens the editor that names the preset rt uses.
func (m *Model) askPreset(rt app.RuntimeView) {
	if m.cType != app.Skills {
		m.say("Presets hold skills only.")
		return
	}
	cur := rt.Lists[app.Skills].Preset
	if len(m.presets) == 0 {
		m.say("install.yml defines no presets. Add one under presets: first.")
		return
	}
	var names []string
	for _, p := range m.presets {
		names = append(names, p.Name)
	}
	label := "preset for " + rt.Name + "'s skills (empty: own list)"
	if long := "preset for " + rt.Name + "'s skills (" + strings.Join(names, ", ") + "; empty: own list)"; ansi.StringWidth(long)+40 <= m.w {
		label = long // else the input would leave the footer; a wrong name lists them too
	}
	m.edit(label, cur, false, func(m *Model, v string) {
		v = strings.TrimSpace(v)
		if v == cur {
			return
		}
		before := m.skillsOn(rt.Name)
		if _, err := m.f.UsePreset(rt.Name, v); err != nil {
			m.fail(err)
			return
		}
		m.ok()
		m.reload()
		if v == "" {
			m.say("%s has its own copy of preset %s (staged). Nothing else changes.", rt.Name, cur)
			return
		}
		added, removed := 0, 0
		after := m.skillsOn(rt.Name)
		for _, n := range after {
			if !slices.Contains(before, n) {
				added++
			}
		}
		for _, n := range before {
			if !slices.Contains(after, n) {
				removed++
			}
		}
		m.say("%s", fmt.Sprintf("%s uses preset %s: %d added, %d removed (staged). See %s.", rt.Name, v, added, removed, tabLabel(tabStatus)))
	})
}

func (m *Model) skillsOn(runtime string) []string {
	var out []string
	for _, c := range m.comps {
		if c.Type == app.Skills && c.Runtimes[runtime] == app.Included {
			out = append(out, c.Installed)
		}
	}
	return out
}
