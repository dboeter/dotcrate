package main

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func parseStatus(args []string, _ bool) (invocation, error) {
	f := newFlags("status")
	strict, runtimes := f.Bool("strict", false, ""), f.Bool("runtimes", false, "")
	_, err := f.parse(args, "")
	if err == nil && *strict && *runtimes {
		err = f.misuse("--strict and --runtimes are two reports, ask for one")
	}
	if *runtimes {
		return invocation{run: runtimesCommand(f.verbose), part: true}, err
	}
	return invocation{run: statusCommand(*strict, f.verbose)}, err
}

// statusCommand is dotcrate status. It goes through the facade, which holds
// the repo lock shared while it reads, so it is not wrapped in a lock. It
// exits 0 whatever it reports; strict exits 1 when anything needs
// attention, so a script or CI job can gate on a clean, approved install.
func statusCommand(strict, verbose bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		f, err := finderFor(cfg, home)
		if err != nil {
			return screen{}, err
		}
		// What is installed decides whether anything needs attention. So a source
		// to fetch does not fail strict by itself, and is next on the screen.
		all, _ := s.Before(nil)
		items := attentionItems(f, all, nil)
		v, waits := known(s)
		if len(waits) > 0 && len(items) > 0 {
			if cfg, err = cfg.Before(waits); err != nil {
				return screen{}, err
			}
			if f, err = finderFor(cfg, home); err != nil {
				return screen{}, err
			}
			items = attentionItems(f, v, waits)
		}
		nothing := len(all.Records) <= 1 && onlyOwn(items)
		if nothing && (!strict || len(items) == 0) {
			return f.nothingYet(fetchesFirst(v, waits)), nil
		}
		if len(items) == 0 {
			rest := ", nothing to do"
			if len(waits) > 0 { // those are next, and can bring more
				rest = ""
			}
			return cleanScreen(home, all.Records, rest, verbose), nil
		}
		what, n := tally(items)
		out := screen{head: answer(attention, what+" "+agree(n, "needs", "need")+" attention")}
		out.list(items, verbose, "-v")
		if nothing { // nextAfter does not name it for that
			out.next = []hint{{"dotcrate install", ""}}
		}
		if strict {
			return out, errReported
		}
		return out, nil
	}
}

// attentionItems lists, most urgent first, the check errors that block
// install, the borrowed components that wait for a review, and what is
// installed and differs from the plan. An error in a component no runtime
// selects blocks nothing, so it is left to dotcrate check, as install
// leaves it. waits are the sources that v leaves out, since they are not
// fetched yet.
func attentionItems(f finder, v app.ConfigView, waits []string) []item {
	found := f.once(v.Findings)
	first := map[string]bool{}
	for _, v := range found {
		if c, ok := f.component(v); ok && v.Level == check.LevelError && !v.Unselected {
			first[c.Type.Dir()+"/"+c.Key()] = true
		}
	}
	var unapproved []item
	for _, c := range v.Components {
		if c.Selected && c.Approval == app.ApprovalNeedsReview {
			first[c.ID] = true
			unapproved = append(unapproved, item{kind: string(c.Type), name: c.Installed, what: component(string(c.Type), c.Installed), where: c.Source, mark: attention, why: dim(notApproved)})
		}
	}
	rest, own := drift(f.home, v.Status, first, stillToCome(f.cfg))
	out := slices.Concat(f.errors(found), awaited(f.cfg.RepoRoot, waits, found), unapproved, rest)
	if len(out) == 0 {
		return own
	}
	return out
}

// drift lists what is installed and differs from the plan, and apart
// from that DotCrate's own list of the skills, which follows from them.
// first holds the components with an error or without an approval: what
// they lack comes after that.
func drift(home string, verdicts []app.VerdictView, first map[string]bool, still coming) (out, own []item) {
	var stops []obstacle
	var settings []item
	var order []place
	groups, at, later := map[place]fates{}, map[place]item{}, map[place]bool{}
	for _, v := range verdicts {
		it := verdictAt(home, v)
		if v.Code == core.StatusInvalid || v.Action == core.ActionRefuse {
			stops = append(stops, obstacle{at: it, path: v.Destination, reason: cmp.Or(v.Reason, v.Destination+": cannot be read"), link: v.Link})
			continue
		}
		file, known := still.before(it, verdictFile(home, v, it))
		if !known {
			continue
		}
		if v.Key != "" {
			settings = withKey(settings, home, v, it, file)
			continue
		}
		k := placeOf(it)
		if groups[k] == nil {
			order = append(order, k)
			at[k] = it
		}
		if file.name == hookFile && file.fate != fateFine {
			at[k] = at[k].registered(adapters.HookEvents(home, v.Destination))
		}
		later[k] = later[k] || first[v.ComponentID]
		groups[k] = append(groups[k], file)
	}
	var postponed []item // what comes after an approval or a fix
	for _, k := range order {
		it, any := groups[k].row(home, at[k], driftWords)
		switch {
		case !any:
		case later[k] && !it.odd:
			postponed = append(postponed, it)
		case it.own && !it.odd:
			own = append(own, it)
		default:
			out = append(out, it)
		}
	}
	sortByKind(out)
	for _, it := range settings {
		if it.follows = it.followsOneOf(out); it.follows || !it.followsOneOf(postponed) {
			out = append(out, it)
		}
	}
	return append(blocked(home, stops), out...), own
}

// withKey adds a line about f, a key of a settings file, when it needs one. All
// keys of a file that nobody can read have one line.
func withKey(rows []item, home string, v app.VerdictView, at item, f file) []item {
	it, any := fates{f}.row(home, at, driftWords)
	if v.Action == core.ActionRelease && v.Reason != "" {
		it = givenUp(home, at, v.Destination, v.Reason)
	}
	if !any || slices.ContainsFunc(rows, func(r item) bool { return r.name == it.name }) {
		return rows
	}
	return append(rows, it)
}

const ownList = "DotCrate's own list of your skills"

// verdictAt names what v is about.
func verdictAt(home string, v app.VerdictView) item {
	it := placedAt(home, v.Destination, string(v.Type), v.Installed)
	if v.Runtime != "" {
		it.where = v.Runtime
	}
	if v.Key != "" {
		it.kind, it.name, it.detail = kindSetting, v.Destination+"#"+v.Key, plain(keyName(v.Key))
		it.registers, it.removed = registersHooks(home, v.Destination, v.Key) && (v.Owner == "" || v.Rendered), v.Removed
	}
	if v.Owner == "shared" {
		it = ownFile(it)
	}
	return it
}

func verdictFile(home string, v app.VerdictView, at item) file {
	f := file{path: v.Destination, name: partOf(home, v.Destination, at.name), old: v.Edited && v.Moved}
	if v.Key != "" {
		f.path += "#" + v.Key
	}
	switch v.Code {
	case core.StatusMissing:
		f.fate = fateMissing
	case core.StatusDrifted:
		switch {
		case v.Edited:
			f.fate = fateEdited
		case v.Moved:
			f.fate = fateOld
		case v.Key != "":
			f.fate, f.says = fateForeign, "another value is there, install replaces it"
		default:
			f.fate = fateForeign
		}
	case core.StatusStale:
		f.fate = map[core.Action]fate{
			core.ActionNone: fateGone, core.ActionDelete: fateDropped, core.ActionRelease: fateKept,
			core.ActionReleaseOther: fateOther, core.ActionRetire: fateReplaced,
		}[v.Action]
	}
	return f
}

// driftWords words a fate for who looks at what is installed.
func driftWords(f fate) string {
	return map[fate]string{
		fateMissing: "missing", fateOld: "out of date", fateEdited: "edited there, install replaces your edit", fateForeign: "another file is there, install replaces it",
		fateDropped: "no longer selected", fateKept: "stays because you edited it", fateOther: "stays, something else is in its place",
		fateReplaced: "edited there, and a file with another name replaces it", fateOpen: canReplace,
	}[f]
}

// cleanScreen says what is installed where, when nothing needs attention.
func cleanScreen(home string, records []app.RecordView, rest string, verbose bool) screen {
	byRuntime := map[string][]item{}
	var all []item
	for _, r := range records {
		if r.Owner == "shared" { // DotCrate's own list of the skills
			continue
		}
		typ, _, _ := strings.Cut(r.ComponentID, "/")
		it := placedAt(home, r.Destination, typ, r.Installed)
		byRuntime[r.Owner] = append(byRuntime[r.Owner], it)
		all = append(all, it)
	}
	what, _ := tally(componentsFirst(all))
	out := screen{head: answer(fine, what+" installed"+rest)}
	var rows []row
	size := func(rt string) int { return len(merged(byRuntime[rt])) }
	for _, rt := range slices.SortedFunc(maps.Keys(byRuntime), func(a, b string) int {
		return cmp.Or(size(b)-size(a), cmp.Compare(a, b))
	}) {
		r := row{what: plain(rt), where: plain(perKind(componentsFirst(byRuntime[rt])))}
		for _, m := range merged(byRuntime[rt]) {
			r.more = append(r.more, m.what)
		}
		rows = append(rows, r)
	}
	out.add(table(rows, verbose)...)
	return out
}

// componentsFirst leaves out the files of the runtime itself, unless there
// is nothing else.
func componentsFirst(items []item) []item {
	var out []item
	for _, it := range items {
		if slices.Contains([]string{kindSkill, kindAgent, kindHook}, it.kind) {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return items
	}
	return out
}
