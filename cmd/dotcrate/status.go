package main

import (
	"cmp"
	"maps"
	"os"
	"slices"
	"strings"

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
		items := attentionItems(f, s)
		if len(items) == 0 {
			return cleanScreen(home, s, verbose), nil
		}
		if len(s.Records()) <= 1 && onlyOwn(items) {
			var out screen
			if out.head, out.next = nothingYet(); strict {
				return out, errReported
			}
			return out, nil
		}
		what, n := tally(items)
		out := screen{head: answer(attention, what+" "+agree(n, "needs", "need")+" attention")}
		out.list(items, verbose)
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
// leaves it.
func attentionItems(f finder, s *app.Session) []item {
	out := f.errors(s.Findings())
	waits := map[string]bool{}
	for _, v := range s.Findings() {
		if c, ok := f.component(v); ok && v.Level == check.LevelError && !v.Unselected {
			waits[c.Type.Dir()+"/"+c.Key()] = true
		}
	}
	for _, c := range s.Components() {
		if c.Selected && c.Approval == app.ApprovalNeedsReview {
			waits[c.ID] = true
			out = append(out, item{kind: string(c.Type), name: c.Installed, what: component(string(c.Type), c.Installed), where: c.Source, mark: attention, why: dim(notApproved)})
		}
	}
	rest, own := drift(f.home, s.Status(), waits)
	if len(out)+len(rest) == 0 {
		return own
	}
	return append(out, rest...)
}

// drift lists what is installed and differs from the plan, and apart
// from that DotCrate's own list of the skills, which follows from them.
// waits holds the components with an error or without an approval: what
// they lack comes after that.
func drift(home string, verdicts []app.VerdictView, waits map[string]bool) (out, own []item) {
	var order []place
	at, parts := map[place][]item{}, partsOf(home, verdicts)
	for _, v := range verdicts {
		if v.Code == core.StatusOK {
			continue
		}
		it := verdictItem(home, v)
		if part := parts[placeOf(it)]; v.Key == "" && part != nil {
			part.words(v, &it)
		}
		if waits[v.ComponentID] && !it.odd {
			continue
		}
		if v.Owner == "shared" {
			it.own, it.why = true, dim(ownList)
			own = append(own, it)
			continue
		}
		k := placeOf(it)
		if at[k] == nil {
			order = append(order, k)
		}
		at[k] = append(at[k], it)
	}
	for _, k := range order {
		out = append(out, most(at[k])...)
	}
	return out, own
}

const ownList = "DotCrate's own list of your skills"

// verdictItem words v on its own.
func verdictItem(home string, v app.VerdictView) item {
	it := placedAt(home, v.Destination, string(v.Type), v.Installed)
	if v.Runtime != "" {
		it.where = v.Runtime
	}
	file := tilde(home, v.Destination)
	if v.Key != "" {
		it.kind, it.name, it.detail = kindSetting, v.Destination+"#"+v.Key, plain(keyName(v.Key))
		file += "#" + v.Key
	}
	if v.Link != "" {
		it.kind, it.name, it.what = kindFile, v.Link, plain(tilde(home, v.Link))
	}
	it.mark, it.why, it.odd = driftWords(home, v)
	it.files = []text{mark(it.mark) + " " + plain(file)}
	return it
}

func driftWords(home string, v app.VerdictView) (m string, why text, odd bool) {
	switch v.Code {
	case core.StatusMissing:
		return added, dim("missing"), false
	case core.StatusInvalid:
		if v.Link != "" {
			target, _ := os.Readlink(v.Link)
			return stopped, linkedDirectory(home, target), true
		}
		if target, err := os.Readlink(v.Destination); err == nil {
			return stopped, linkedFile(home, target), true
		}
		return stopped, plain(shortened(home, reasonAlone(v.Reason, v.Destination))), true
	case core.StatusStale:
		switch v.Action {
		case core.ActionNone:
			return gone, dim("no longer selected, " + goneAlready), false
		case core.ActionRelease:
			return attention, yellow("no longer selected, stays because you edited it"), true
		case core.ActionReleaseOther:
			return attention, yellow("no longer selected, something else is in its place"), true
		}
		return gone, dim("no longer selected"), false
	}
	switch { // DRIFTED
	case v.Edited:
		return changed, yellow("edited there"), true
	case v.Moved:
		return changed, dim("out of date"), false
	case v.Key != "":
		return changed, yellow("another value is there"), true
	}
	return changed, yellow("another file is there"), true
}

// parts are the files of a component that is installed at a runtime and stays
// there, by what is the matter with them. Then a verdict about one of them is
// not about all of it.
type parts map[[2]string][]string

func matter(v app.VerdictView) [2]string { return [2]string{string(v.Code), string(v.Action)} }

func partsOf(home string, verdicts []app.VerdictView) map[place]parts {
	out := map[place]parts{}
	for _, v := range verdicts {
		if v.Owner != "" && v.Installed != "" && v.Key == "" && (v.Code == core.StatusOK || v.Code == core.StatusDrifted) {
			out[placeOf(verdictItem(home, v))] = parts{}
		}
	}
	for _, v := range verdicts {
		if p := out[placeOf(verdictItem(home, v))]; p != nil && v.Key == "" {
			p[matter(v)] = append(p[matter(v)], partOf(home, v.Destination, v.Installed))
		}
	}
	return out
}

// words puts what v says about one file in it, which is about the whole.
func (p parts) words(v app.VerdictView, it *item) {
	files := p[matter(v)]
	switch {
	case v.Code == core.StatusMissing:
		it.mark, it.why = changed, ofFiles(files, dim("missing"))
	case v.Code == core.StatusStale && v.Action == core.ActionRelease:
		it.why = ofFiles(files, yellow("stays, you edited it"))
	case v.Code == core.StatusStale && v.Action == core.ActionReleaseOther:
		it.why = ofFiles(files, yellow("stays, something else is in its place"))
	case v.Code == core.StatusStale:
		it.mark, it.why = changed, dim("out of date")
	}
}

// cleanScreen says what is installed where, when nothing needs attention.
func cleanScreen(home string, s *app.Session, verbose bool) screen {
	byRuntime := map[string][]item{}
	var all []item
	for _, r := range s.Records() {
		if r.Owner == "shared" { // DotCrate's own list of the skills
			continue
		}
		typ, _, _ := strings.Cut(r.ComponentID, "/")
		it := placedAt(home, r.Destination, typ, r.Installed)
		byRuntime[r.Owner] = append(byRuntime[r.Owner], it)
		all = append(all, it)
	}
	var out screen
	if len(all) == 0 {
		out.head, out.next = nothingYet()
		return out
	}
	what, _ := tally(componentsFirst(all))
	out.head = answer(fine, what+" installed, nothing to do")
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
