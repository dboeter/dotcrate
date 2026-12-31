package main

import (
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
	// odd keeps the item a row of its own in a long list: it is about work
	// of the user, or it stops the command.
	odd bool
	// stays: nothing is written for it, and DotCrate stops managing it. part:
	// that is about some files of a component, not all of it. writes: something
	// is written for it after all, which another line would say.
	stays, part, writes bool
	// own: DotCrate's own list of the skills, which follows from them.
	own bool
	// linked: a link for a directory, of which dotcrate import knows more.
	linked bool
	files  []text // what -v adds
}

// written reports whether the command writes or removes a file for it.
func (it item) written() bool { return it.writes || it.mark != same && !it.stays }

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

// partOf names a file of the component name as people know it: by its path
// inside the component.
func partOf(home, path, name string) string {
	for _, rt := range adapters.Runtimes() {
		for _, l := range rt.Locations(home) {
			if rest, ok := strings.CutPrefix(path, filepath.Join(l.Path, name)+string(filepath.Separator)); ok {
				return filepath.ToSlash(rest)
			}
		}
	}
	return filepath.Base(path)
}

// severally makes a reason about one file one about more.
var severally = strings.NewReplacer("stays", "stay", "edited it", "edited them", "its place", "their place")

// ofFiles says which files of a component a reason is about.
func ofFiles(files []string, why text) text {
	if len(files) > 1 {
		why = text(severally.Replace(string(why)))
	}
	return plain(some(files, "file")+" ") + why
}

// foldAbove is the longest list that people still read.
const foldAbove = 15

// list adds a line for each thing, with the runtimes where the same is true.
// Above foldAbove lines it gives each runtime a line instead, and names only
// the odd things. verbose names everything.
func (s *screen) list(items []item, verbose bool) {
	all := merged(items)
	if verbose || len(all) <= foldAbove {
		s.add(table(all, verbose)...)
		return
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
		k := key{it.where, it.mark, it.why}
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
		s.add(append(table(short, false), dim("  -v names each of them"))...)
	}
	s.add(table(merged(odd), false)...)
}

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
		if k := [2]string{it.kind, it.name}; !seen[k] {
			seen[k] = true
			out[it.kind]++
		}
	}
	return out
}

// perKind is "42 skills · 5 agent definitions · 28 hooks".
func perKind(items []item) string {
	n := counts(items)
	var parts []string
	for _, k := range []struct{ kind, word string }{
		{kindSkill, "skill"}, {kindAgent, "agent definition"}, {kindHook, "hook"},
		{kindSetting, kindSetting}, {kindInstructions, kindInstructions}, {kindSettings, kindSettings}, {kindFile, kindFile},
	} {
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
