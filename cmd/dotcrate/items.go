package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// The kinds of things that a command lists. The first three are component
// types, and have the names that install.yml gives them.
const (
	kindSkill        = "skills"
	kindAgent        = "agents"
	kindHook         = "hooks"
	kindSetting      = "setting"
	kindInstructions = "instruction file"
	kindSettings     = "settings file"
	kindFile         = "file"
	kindSource       = "source"
	kindError        = "error"
)

// item is one thing at one runtime, and what is the matter with it there.
type item struct {
	kind, name string // together they name one thing, at any runtime
	what       text
	where      string // the runtime; for a finding, the file
	mark       string
	detail     text // which key of a settings file; a short list leaves it out
	why        text
	gist       text // why, in a line that counts many things
	// odd keeps the item a row of its own in a long list: it is about work
	// of the user, or it stops the command.
	odd bool
	// writes: the command writes or removes a file of it. starts and stops are
	// the files that DotCrate begins or ceases to manage without that, and
	// whole says that those are all of it.
	writes        bool
	starts, stops []string
	whole         bool
	// partly: the command stopped before it was done with it.
	partly bool
	// own: DotCrate's own list of the skills.
	own bool
	// linked: a link for a directory, of which dotcrate import knows more.
	linked bool
	// registers: it is a key that registers hook components, for all of one event.
	registers bool
	// fate is that of a key, or of the HOOK.md that says what a hook registers.
	// events are those that the installed HOOK.md registers.
	fate   fate
	events []string
	// removed: somebody took out the key after an install wrote it.
	removed bool
	// follows: it changes because another item does. Only -v names it, and it
	// counts for nothing.
	follows bool
	files   []text // what -v adds
}

const hookFile = "HOOK.md"

// registered is it as a hook that is installed for events.
func (it item) registered(events []string) item {
	it.events = events
	return it
}

// followsOneOf reports whether it is a key that registers hooks and that
// changes because one of items does. What somebody did to the key itself does
// not follow from a hook. A key goes only with a hook that was installed for
// its event.
func (it item) followsOneOf(items []item) bool {
	event := it.name[strings.LastIndex(it.name, "/")+1:]
	return it.registers && !it.odd && !it.removed && slices.ContainsFunc(items, func(h item) bool {
		explains := h.fate.writes() && (it.fate != fateDropped || slices.Contains(h.events, event)) || !it.fate.writes() && h.fate == it.fate
		return h.kind == kindHook && h.where == it.where && explains
	})
}

// ownFile is it as a file that DotCrate keeps for itself.
func ownFile(it item) item {
	it.own, it.what = true, plain(filepath.Base(it.name))
	return it
}

// managed is what sum counts for paths, which are files of it: it as a whole,
// or each file.
func (it item) managed(paths []string) []item {
	if it.whole && len(paths) > 0 {
		return []item{it}
	}
	var out []item
	for _, p := range paths {
		out = append(out, item{kind: kindFile, name: p})
	}
	return out
}

// sortByKind puts the components first, then what is of a runtime itself.
func sortByKind(items []item) {
	rank := []string{kindSkill, kindAgent, kindHook, kindInstructions, kindSettings, kindFile}
	slices.SortStableFunc(items, func(a, b item) int { return slices.Index(rank, a.kind) - slices.Index(rank, b.kind) })
}

// place is one thing at one runtime.
type place struct{ kind, name, where string }

func placeOf(it item) place { return place{it.kind, it.name, it.where} }

// says is the last column of the item's line.
func (it item) says() text {
	if it.detail != "" && it.why != "" {
		return it.detail + ", " + it.why
	}
	return it.detail + it.why
}

// onlyOwn reports whether items holds nothing that concerns the user.
func onlyOwn(items []item) bool {
	return !slices.ContainsFunc(items, func(it item) bool { return !it.own || it.odd })
}

// placedAt names what the plan puts at path: a component when typ is given.
func placedAt(home, path, typ, name string) item {
	it := thingAt(home, path)
	if typ != "" {
		it.kind, it.name, it.what = typ, name, component(typ, name)
	}
	return it
}

// runtimeDirs are the directories where the runtimes keep their components.
func runtimeDirs(home string) []string {
	var out []string
	for _, rt := range adapters.Runtimes() {
		for _, l := range rt.Locations(home) {
			out = append(out, l.Path)
		}
	}
	return out
}

// foldAbove is the longest list that people still read.
const foldAbove = 15

// list adds a line for each thing, with the runtimes where the same is true.
// Above foldAbove lines it gives each runtime a line instead, and names only
// the odd things. verbose names everything, and more is what does that later. It
// reports whether it left out names.
func (s *screen) list(items []item, verbose bool, more string) (folded bool) {
	if !verbose {
		items = slices.DeleteFunc(slices.Clone(items), func(it item) bool { return it.follows })
	}
	all := merged(items)
	if verbose || len(all) <= foldAbove {
		s.add(table(all, verbose)...)
		return false
	}
	type key struct {
		where, mark string
		why         text
	}
	var order []key
	groups := map[key][]item{}
	var odd []item
	for _, it := range items {
		if it.odd {
			odd = append(odd, it)
			continue
		}
		k := key{it.where, it.mark, cmp.Or(it.gist, it.why)}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], it)
	}
	var short []row
	for _, k := range order {
		short = append(short, row{mark: k.mark, what: plain(k.where), where: plain(perKind(groups[k])), why: k.why})
	}
	if len(short) > 0 {
		lines := table(short, false)
		if more != "" {
			lines = append(lines, dim("  "+more+" names each of them"))
		}
		s.add(lines...)
	}
	s.add(table(merged(odd), false)...)
	return len(short) > 0
}

// listDone is list for a command that has run, which finds nothing to name when
// it runs again. later is the command that names it all then. When there is none,
// the names are here.
func (s *screen) listDone(items []item, verbose bool, later string) {
	if folded := s.list(items, verbose, later); folded && later == "" {
		s.add(names(items)...)
	}
}

// names has a paragraph for each mark and kind, with what a folded list only
// counts.
func names(items []item) []text {
	type group struct{ mark, kind string }
	var order []group
	of := map[group][]string{}
	for _, it := range items {
		name := it.name
		switch it.kind {
		case kindSkill, kindAgent, kindHook:
		case kindSetting:
			_, key, _ := strings.Cut(it.name, "#")
			name = keyName(key)
		default:
			name = filepath.Base(it.name)
		}
		g := group{it.mark, it.kind}
		if it.odd || it.follows || slices.Contains(of[g], name) {
			continue
		}
		if of[g] == nil {
			order = append(order, g)
		}
		of[g] = append(of[g], name)
	}
	var out []text
	w := 0
	label := func(g group) string {
		for _, k := range kindWords {
			if k.kind == g.kind {
				_, words, _ := strings.Cut(plural(len(of[g]), k.word), " ")
				return words
			}
		}
		return g.kind
	}
	for _, g := range order {
		w = max(w, len(label(g)))
	}
	for _, g := range order {
		line := "  " + mark(g.mark) + " " + pad(plain(label(g)), w+3)
		indent := width(line)
		for i, name := range of[g] {
			part := plain(name)
			if i < len(of[g])-1 {
				part += ","
			}
			if width(line) > indent && width(line)+width(part)+1 > lineWidth {
				out = append(out, line)
				line = pad("", indent)
			}
			if width(line) > indent {
				line += " "
			}
			line += part
		}
		out = append(out, line)
	}
	return out
}

// lineWidth is where a paragraph breaks. A list keeps its lines whole.
const lineWidth = 80

// merged gives each thing one row for all runtimes where the same is true.
// The rows of one thing stand together.
func merged(items []item) []row {
	type thing struct{ kind, name string }
	type key struct {
		thing
		mark string
		says text
	}
	at, first := map[key]*row{}, map[thing]int{}
	var groups [][]*row
	where := map[*row][]string{}
	for _, it := range items {
		k := key{thing{it.kind, it.name}, it.mark, it.says()}
		r := at[k]
		if r == nil {
			r = &row{mark: it.mark, what: it.what, why: it.says()}
			at[k] = r
			i, seen := first[k.thing]
			if !seen {
				i = len(groups)
				first[k.thing] = i
				groups = append(groups, nil)
			}
			groups[i] = append(groups[i], r)
		}
		if it.where != "" && !slices.Contains(where[r], it.where) {
			where[r] = append(where[r], it.where)
		}
		r.more = append(r.more, it.files...)
	}
	var out []row
	for _, r := range slices.Concat(groups...) {
		r.where = plain(strings.Join(where[r], ", "))
		out = append(out, *r)
	}
	return out
}

// counts is how many things of each kind there are, each counted once
// however many runtimes have it.
func counts(items []item) map[string]int {
	seen := map[[2]string]bool{}
	out := map[string]int{}
	for _, it := range items {
		if k := [2]string{it.kind, it.name}; !seen[k] && !it.follows {
			seen[k] = true
			out[it.kind]++
		}
	}
	return out
}

// kindWord is a kind in words, of which people see how many there are.
type kindWord struct{ kind, word string }

var kindWords = []kindWord{
	{kindSkill, "skill"}, {kindAgent, "agent definition"}, {kindHook, "hook"},
	{kindSetting, kindSetting}, {kindInstructions, kindInstructions}, {kindSettings, kindSettings}, {kindFile, kindFile},
}

// perKind is "42 skills · 5 agent definitions · 28 hooks".
func perKind(items []item) string {
	n := counts(items)
	var parts []string
	for _, k := range kindWords {
		if n[k.kind] > 0 {
			parts = append(parts, plural(n[k.kind], k.word))
		}
	}
	return strings.Join(parts, " · ")
}

// tally is "3 components and 1 setting", and how many things that is.
func tally(items []item) (string, int) {
	n := counts(items)
	n["component"] = n[kindSkill] + n[kindAgent] + n[kindHook]
	var parts []string
	total := 0
	for _, word := range []string{kindError, "component", kindSetting, kindInstructions, kindSettings, kindFile, kindSource} {
		if n[word] > 0 {
			parts = append(parts, plural(n[word], word))
			total += n[word]
		}
	}
	return list(parts), total
}

func plural(n int, word string) string { return textfmt.Plural(n, word) }

// agree picks the form of a verb for n.
func agree(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
