package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/vet"
)

// finder says which component a finding of the checks is about.
type finder struct {
	repo, home string
	comps      []components.Component
}

func finderFor(cfg plan.Config, home string) (finder, error) {
	f := finder{repo: cfg.RepoRoot, home: home}
	inst, err := cfg.LoadInstall()
	if err != nil {
		return f, err
	}
	found, err := cfg.Discover()
	if err != nil {
		return f, err
	}
	if f.comps, err = components.Resolve(found, inst.Overrides); err != nil {
		f.comps = found // a finding says why; the shipped names are left
	}
	return f, nil
}

func installedName(c components.Component) string {
	if c.Installed == "" {
		return c.Name
	}
	return c.Installed
}

// component is the one that the file of a finding is in.
func (f finder) component(v app.FindingView) (components.Component, bool) {
	for _, c := range f.comps {
		if v.Path == c.Path || strings.HasPrefix(v.Path, c.Path+string(filepath.Separator)) {
			return c, true
		}
	}
	return components.Component{}, false
}

// item places a finding. where is its file, inside the component.
func (f finder) item(v app.FindingView) item {
	it := item{kind: kindError, name: v.Gate + "|" + v.Path + "|" + v.Message, mark: attention, odd: true}
	if v.Level == check.LevelError {
		it.mark = stopped
	}
	why := v.Message
	it.files = []text{plain(tilde(f.home, v.Path))}
	c, found := f.component(v)
	switch {
	case found:
		it.what = component(c.Type.Dir(), installedName(c))
		if v.Path != c.Path {
			it.where = strings.TrimPrefix(v.Path, c.Path+string(filepath.Separator))
		}
		if v.Gate == check.GateVetted {
			it.where, why = c.Origin, strings.TrimPrefix(why, textfmt.EscapeLine(c.Key())+" ")
		}
	case v.Gate == check.GatePlan: // its path names a step of the check
		it.what, it.files = "config", nil
		if owner, rest, ok := strings.Cut(strings.TrimPrefix(why, "planner "), ": "); ok && strings.HasPrefix(why, "planner ") {
			it.where, why = owner, rest
		}
	case filepath.IsAbs(v.Path):
		it.what = plain(inside(f.repo, f.home, v.Path))
	default: // a file of the config, a source or a name
		it.what, it.files = plain(v.Path), nil
	}
	if v.Unselected {
		why += " (no runtime selects it)"
	}
	it.why = plain(why)
	return it
}

// errors are the findings that stop an install.
func (f finder) errors(vs []app.FindingView) []item {
	var out []item
	for _, v := range vs {
		if v.Level == check.LevelError && !v.Unselected {
			out = append(out, f.item(v))
		}
	}
	return out
}

func findingView(v check.Finding) app.FindingView {
	return app.FindingView{Gate: v.Gate, Level: v.Level, Path: v.Path, Message: v.Message}
}

const notApproved = "not approved yet"

// unapproved lists the borrowed components that wait for a review.
func unapproved(pending []vet.Item) []item {
	var out []item
	for _, p := range pending {
		typ, name := p.Component.Type.Dir(), installedName(p.Component)
		it := item{kind: typ, name: name, what: component(typ, name), where: p.Source, mark: attention, why: dim(notApproved)}
		if p.Err != nil {
			it.mark, it.odd, it.why = stopped, true, plain("cannot be approved: "+p.Err.Error())
		}
		out = append(out, it)
	}
	return out
}

func parseCheck(args []string, _ bool) (invocation, error) {
	f := newFlags("check")
	_, err := f.parse(args, "")
	return invocation{run: checkCommand(f.verbose)}, err
}

// checkCommand is dotcrate check. It fails when it finds an error.
func checkCommand(verbose bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		f, err := finderFor(cfg, home)
		if err != nil {
			return screen{}, err
		}
		out := checkScreen(f, s.Findings(), verbose)
		if slices.ContainsFunc(s.Findings(), func(v app.FindingView) bool { return v.Level == check.LevelError }) {
			return out, errReported
		}
		return out, nil
	}
}

// errReported fails a command whose screen says what is wrong already.
var errReported = errors.New("reported above")

func checkScreen(f finder, vs []app.FindingView, verbose bool) screen {
	var errs, waiting, suspicious, code, other []app.FindingView
	for _, v := range vs {
		switch {
		case v.Level == check.LevelError:
			errs = append(errs, v)
		case v.Gate == check.GateVetted:
			waiting = append(waiting, v)
		case v.Gate == check.GateInjection:
			suspicious = append(suspicious, v)
		case v.Gate == check.GateStatic:
			code = append(code, v)
		default:
			other = append(other, v)
		}
	}
	warnings := len(vs) - len(errs)
	var s screen
	switch {
	case len(vs) == 0:
		s.head = answer(fine, "No problems found")
	case len(errs) == 0:
		s.head = answer(fine, "No errors, "+plural(warnings, "warning"))
	case warnings == 0:
		s.head = answer(stopped, plural(len(errs), "error"))
	default:
		s.head = answer(stopped, plural(len(errs), "error")+", "+plural(warnings, "warning"))
	}
	s.add(table(f.rows(errs), verbose)...)
	var wait []row
	for _, r := range f.rows(waiting) {
		r.why = dim(notApproved)
		wait = append(wait, r)
	}
	s.add(table(wait, verbose)...)
	s.add(table(f.rows(other), verbose)...)
	if len(suspicious) > 0 {
		s.add(append([]text{dim("  Suspicious lines, read them once")}, table(f.lines(suspicious), verbose)...)...)
	}
	if len(code) > 0 {
		s.add(f.code(code, verbose)...)
	}
	return s
}

func (f finder) rows(vs []app.FindingView) []row {
	items := make([]item, len(vs))
	for i, v := range vs {
		items[i] = f.item(v)
	}
	return merged(items)
}

// lines gives each file one row, with every line that matched a pattern.
func (f finder) lines(vs []app.FindingView) []row {
	var out []row
	at := map[string]int{}
	numbers, names := map[string][]string{}, map[string][]string{}
	for _, v := range vs {
		it := f.item(v)
		n, name, _ := strings.Cut(strings.TrimPrefix(v.Message, "line "), ": ")
		if _, seen := at[v.Path]; !seen {
			at[v.Path] = len(out)
			out = append(out, row{mark: it.mark, what: it.what, where: plain(it.where), more: it.files})
		}
		if !slices.Contains(numbers[v.Path], n) {
			numbers[v.Path] = append(numbers[v.Path], n)
		}
		if !slices.Contains(names[v.Path], name) {
			names[v.Path] = append(names[v.Path], name)
		}
	}
	for path, i := range at {
		out[i].where += plain(":" + strings.Join(numbers[path], ", "))
		out[i].why = dim(strings.Join(names[path], ", "))
	}
	return out
}

// code sums up the files with code, which are no problem: they are what a
// person reads before anything else.
func (f finder) code(vs []app.FindingView, verbose bool) []text {
	seen := map[text]bool{}
	var rows []row
	for _, v := range vs {
		it := f.item(v)
		seen[it.what] = true
		rows = append(rows, row{mark: unmarked, what: it.what, where: plain(it.where)})
	}
	head := fmt.Sprintf("  %s in %s", plural(len(vs), "code file"), plural(len(seen), "component"))
	if !verbose {
		return []text{dim(head + ", -v lists them")}
	}
	return append([]text{dim(head)}, table(rows, false)...)
}
