package main

import (
	"cmp"
	"maps"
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
		if c, ok := f.component(v); ok && v.Level == check.LevelError {
			waits[c.Type.Dir()+"/"+c.Key()] = true
		}
	}
	for _, c := range s.Components() {
		if c.Selected && c.Approval == app.ApprovalNeedsReview {
			waits[c.ID] = true
			out = append(out, item{kind: string(c.Type), name: c.Installed, what: component(string(c.Type), c.Installed), where: c.Source, mark: attention, why: dim(notApproved)})
		}
	}
	return append(out, drift(f.home, s.Status(), waits)...)
}

// drift lists what is installed and differs from the plan. waits holds the
// components with an error or without an approval: what they lack comes
// after that.
func drift(home string, verdicts []app.VerdictView, waits map[string]bool) []item {
	var out, own []item
	for _, v := range verdicts {
		if v.Code == core.StatusOK {
			continue
		}
		it := placedAt(home, v.Destination, string(v.Type), v.Installed)
		if v.Runtime != "" {
			it.where = v.Runtime
		}
		file := tilde(home, v.Destination)
		if v.Key != "" {
			it.kind, it.name = kindSetting, v.Destination+"#"+v.Key
			file += "#" + v.Key
		}
		it.mark, it.why, it.odd = driftWords(home, v)
		if v.Key != "" {
			it.detail = plain(keyName(v.Key))
		}
		if v.Link != "" {
			it.kind, it.name, it.what = kindFile, v.Link, plain(tilde(home, v.Link))
		}
		it.files = []text{mark(it.mark) + " " + plain(file)}
		if waits[v.ComponentID] && !it.odd {
			continue
		}
		if v.Owner == "shared" {
			it.own, it.why = true, dim(ownList)
			own = append(own, it)
			continue
		}
		out = append(out, it)
	}
	if len(out) == 0 && len(waits) == 0 {
		return own
	}
	return out
}

const ownList = "DotCrate's own list of your skills"

func driftWords(home string, v app.VerdictView) (m string, why text, odd bool) {
	switch v.Code {
	case core.StatusMissing:
		return added, dim("missing"), false
	case core.StatusInvalid:
		if v.Link != "" {
			return stopped, plain("a link, install needs a real directory"), true
		}
		return stopped, plain(without(v.Reason, v.Destination)), true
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
		return changed, dim("not as in the config"), false
	}
	return changed, yellow("another file is there"), true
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
