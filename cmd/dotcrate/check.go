package main

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/vet"
)

// finder says which component a finding of the checks is about.
type finder struct {
	cfg   plan.Config
	home  string
	comps []components.Component
	// alone: the screen is about the one component of comps, so a finding names
	// only the file in it.
	alone bool
}

func finderFor(cfg plan.Config, home string) (finder, error) {
	f := finder{cfg: cfg, home: home}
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

// alone is the finder of a screen about one component, which is at path.
func alone(home string, typ app.ComponentType, path string) finder {
	i := slices.IndexFunc(components.Types, func(t components.Type) bool { return t.Dir() == string(typ) })
	return finder{home: home, comps: []components.Component{{Type: components.Types[i], Path: path}}, alone: true}
}

func installedName(c components.Component) string {
	if c.Installed == "" {
		return c.Name
	}
	return c.Installed
}

// once is vs with each error once and in words. A file that keeps a component
// from being approved is no second error. Names that clash, or lead to
// nothing, stop the plan too. Else the error of the plan is about one line of
// it, where people know the file.
func (f finder) once(all []app.FindingView) []app.FindingView {
	all = f.noneLeft(all)
	var vs []app.FindingView
	for _, v := range all {
		refused := v.Gate == check.GateJunk && slices.ContainsFunc(all, func(o app.FindingView) bool {
			return o.Gate == check.GateVetted && strings.Contains(o.Message, textfmt.EscapeLine(v.Path)+" is not a regular file")
		})
		if !refused && !slices.Contains(vs, v) { // a file can have one broken link twice
			vs = append(vs, v)
		}
	}
	i := slices.IndexFunc(vs, func(v app.FindingView) bool { return v.Gate == check.GatePlan })
	if i < 0 {
		return vs
	}
	_, err := validPlan(f.cfg, f.home)
	ofNames := errors.Is(err, core.ErrClaimed) || errors.As(err, new(components.OverrideError))
	if ofNames && slices.ContainsFunc(vs, func(v app.FindingView) bool { return v.Gate == check.GateCollision }) {
		return slices.Delete(vs, i, i+1)
	}
	h, r := (*adapters.HookError)(nil), (*core.RecordError)(nil)
	switch {
	case err == nil || err.Error() != vs[i].Message:
	case errors.As(err, &h):
		why := strings.TrimPrefix(reasonAlone(h.Err.Error(), h.File), "HOOK.md ")
		if slices.ContainsFunc(vs, func(v app.FindingView) bool { return v.Path == h.File && strings.HasSuffix(v.Message, why) }) { // the check of its files has it
			return slices.Delete(vs, i, i+1)
		}
		vs[i].Path, vs[i].Message = h.File, why
	case errors.As(err, &r):
		if why := f.askedTwice(r); why != "" {
			vs[i].Message = "planner " + r.Record.Owner + ": " + why
			break
		}
		why := strings.TrimPrefix(r.Err.Error(), fmt.Sprintf("destination %q ", r.Record.Destination))
		vs[i].Message = reasonAlone(why, r.Record.Source)
		if r.Record.Source != f.cfg.RepoRoot { // that one is made of several files
			vs[i].Path = r.Record.Source
		}
	}
	return vs
}

// noneLeft joins the errors about sources that sources.yml no longer has, when it
// has no other one. No command solves them: vendir takes no config without one.
func (f finder) noneLeft(all []app.FindingView) []app.FindingView {
	var left []string
	var rest []app.FindingView
	for _, v := range all {
		if dropped(v) {
			left = append(left, v.Path)
		} else {
			rest = append(rest, v)
		}
	}
	if len(left) == 0 {
		return all
	}
	if names, err := manifest.LoadSourceNames(f.cfg.RepoRoot); err != nil || len(names) > 0 {
		return all
	}
	why := "names no source, but " + list(left) + " " + agree(len(left), "is", "are") + " left; add " + agree(len(left), "it", "them") + " there again, or delete upstream/ and " + manifest.LockName
	return append([]app.FindingView{{Gate: check.GateLock, Level: check.LevelError, Path: "sources.yml", Message: why}}, rest...)
}

// askedTwice words an error of two lines of the plan that are in the way of each
// other, when install.yml asks for both. once has left out names that clash.
func (f finder) askedTwice(e *core.RecordError) string {
	if o := (*core.OverlapError)(nil); errors.As(e, &o) { // no others share a file
		return keyName(o.Path) + " comes from a hook and from its settings file, keep one"
	}
	c, ok := f.component(app.FindingView{Path: e.Record.Source})
	if !ok || !errors.Is(e, core.ErrClaimed) {
		return ""
	}
	return fmt.Sprintf("%s: include list names %s %q twice", c.Type.Dir(), c.Type, installedName(c))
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
			why = strings.Replace(why, textfmt.EscapeLine(c.Path+string(filepath.Separator)), "", 1)
		}
		if f.alone {
			it.what, it.where, it.files = plain(filepath.ToSlash(cmp.Or(it.where, filepath.Base(c.Path)))), "", nil
		}
	case v.Gate == check.GatePlan && !filepath.IsAbs(v.Path): // it names a step of the check
		it.what, it.files = "install.yml", nil
		if owner, rest, ok := strings.Cut(strings.TrimPrefix(why, "planner "), ": "); ok && strings.HasPrefix(why, "planner ") {
			it.where, why = owner, rest
		}
		why = strings.TrimPrefix(why, "install.yml ")
		if path, rest, ok := strings.Cut(why, " for runtime "+it.where+": "); ok && filepath.IsAbs(path) {
			it.what, why = plain(inside(f.cfg.RepoRoot, f.home, path)), rest
			if c, ok := f.component(app.FindingView{Path: path}); ok {
				it.what = component(c.Type.Dir(), installedName(c))
			}
		}
	case v.Gate == check.GateCollision:
		it.what, it.files = f.named(v), nil
	case filepath.IsAbs(v.Path):
		name := inside(f.cfg.RepoRoot, f.home, v.Path)
		it.what, why = plain(name), afterName(why, name)
	default: // a file of the config, a source or a name
		it.what, it.files, why = plain(v.Path), nil, afterName(why, v.Path)
	}
	if v.Unselected {
		why += " (no runtime selects it)"
	}
	it.why = plain(shortened(f.home, why))
	return it
}

// afterName is why without the name of the file that it starts with. The row has
// that already.
func afterName(why, file string) string {
	if said, ok := strings.CutPrefix(why, file+": "); ok {
		return said
	}
	if line, ok := strings.CutPrefix(why, file+":"); ok {
		return "line " + line
	}
	return why
}

// named is the name that several components have, with their type.
func (f finder) named(v app.FindingView) text {
	have := map[components.Type]int{}
	for _, c := range f.comps {
		if installedName(c) == v.Path {
			have[c.Type]++
		}
	}
	var out text
	for typ, n := range have {
		switch {
		case n < 2:
		case out != "": // it clashes in two types, and v does not say which
			return plain(v.Path)
		default:
			out = component(typ.Dir(), v.Path)
		}
	}
	return cmp.Or(out, plain(v.Path))
}

// errors are the findings that stop an install.
func (f finder) errors(vs []app.FindingView) []item {
	var out []item
	for _, v := range f.once(vs) {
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
		out = append(out, item{kind: typ, name: name, what: component(typ, name), where: p.Source, mark: attention, why: dim(notApproved)})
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
		found, loads, err := findings(cfg, home)
		if err != nil {
			return screen{}, err
		}
		f, err := finderFor(cfg, home)
		if err != nil {
			return screen{}, err
		}
		out := checkScreen(f, found, verbose)
		if slices.ContainsFunc(found, func(v app.FindingView) bool { return v.Level == check.LevelError }) {
			if !loads { // no other verb says more about it
				out.next = []hint{}
			}
			return out, errReported
		}
		return out, nil
	}
}

// findings runs the checks. They are about the config alone, so they go on when
// the facade cannot load the config or the record of the last install. Only the
// facade knows what no runtime selects.
func findings(cfg plan.Config, home string) (vs []app.FindingView, loads bool, err error) {
	s, err := app.Load(cfg.RepoRoot, home)
	if err == nil {
		return s.Findings(), true, nil
	}
	if errors.Is(err, flock.ErrHeld) {
		return nil, false, err
	}
	release, err := flock.AcquireShared(core.RepoLockPath(home, cfg.RepoRoot))
	if err != nil {
		return nil, false, err
	}
	defer release()
	found, err := check.Run(cfg, home)
	for _, v := range found {
		vs = append(vs, findingView(v))
	}
	return vs, false, err
}

// errReported fails a command whose screen says what is wrong already.
var errReported = errors.New("reported above")

func checkScreen(f finder, vs []app.FindingView, verbose bool) screen {
	vs = f.once(vs)
	var errs, waiting, rest []app.FindingView
	for _, v := range vs {
		switch {
		case v.Level == check.LevelError:
			errs = append(errs, v)
		case v.Gate == check.GateVetted:
			waiting = append(waiting, v)
		default:
			rest = append(rest, v)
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
	var wait []item
	for _, v := range waiting {
		it := f.item(v)
		if c, ok := f.component(v); ok { // which is what a long list counts
			it.kind, it.name = c.Type.Dir(), installedName(c)
		}
		it.why, it.odd = dim(notApproved), false
		wait = append(wait, it)
	}
	s.list(wait, verbose, "-v")
	f.toRead(&s, rest, verbose)
	return s
}

// addFindings adds vs, which are about the one component of the screen.
func (f finder) addFindings(s *screen, vs []app.FindingView, verbose bool) {
	var errs, warnings []app.FindingView
	for _, v := range vs {
		if v.Level == check.LevelError {
			errs = append(errs, v)
		} else {
			warnings = append(warnings, v)
		}
	}
	s.add(table(f.rows(errs), false)...)
	switch n := len(warnings); {
	case verbose:
		f.toRead(s, warnings, true)
	case n > 0:
		s.add(dim("  " + plural(n, "warning") + " about what is in it, -v shows " + agree(n, "it", "them")))
	}
}

// toRead adds the warnings vs, about what a person reads in a component.
func (f finder) toRead(s *screen, vs []app.FindingView, verbose bool) {
	var suspicious, code, other []app.FindingView
	for _, v := range vs {
		switch v.Gate {
		case check.GateInjection:
			suspicious = append(suspicious, v)
		case check.GateStatic:
			code = append(code, v)
		default:
			other = append(other, v)
		}
	}
	s.add(table(f.rows(other), verbose)...)
	if lines := f.lines(suspicious); len(lines) > foldAbove && !verbose {
		s.add(dim(fmt.Sprintf("  Suspicious lines in %d files, -v lists them", len(lines))))
	} else if len(lines) > 0 {
		s.add(append([]text{dim("  Suspicious lines, read them once")}, table(lines, verbose)...)...)
	}
	if len(code) > 0 {
		s.add(f.code(code, verbose)...)
	}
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
		r := &out[i]
		file := &r.where
		if f.alone {
			file = &r.what
		}
		*file += plain(":" + strings.Join(numbers[path], ", "))
		r.why = dim(strings.Join(names[path], ", "))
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
	head := "  " + plural(len(vs), "code file")
	if !f.alone {
		head += " in " + plural(len(seen), "component")
	}
	if !verbose {
		return []text{dim(head + ", -v lists " + agree(len(vs), "it", "them"))}
	}
	return append([]text{dim(head)}, table(rows, false)...)
}
