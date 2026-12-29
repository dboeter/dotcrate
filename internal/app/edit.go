package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// Toggle stages including (on) or excluding the component of type typ
// installed as name on runtime, and recomposes. On a runtime whose list
// is "all" it edits exclude. Excluding the last one is refused: an
// exclude covering everything fails the plan, and rewriting the list as
// [] would silently stop "all" picking up new components, so selecting
// none is SetList's job. On a literal list (or none) it inserts name in
// sorted position (appends it when the list is not sorted), or removes
// it. A runtime whose adapter has no destination for the type is
// refused, naming both (planning.md, Failure behaviour), and so is a
// runtime that takes its list from a preset (ownList). A refused toggle stages nothing.
func (s *Session) Toggle(runtime string, typ ComponentType, name string, on bool) (Outcome, error) {
	rt, t, err := s.target(runtime, typ)
	if err != nil {
		return Outcome{}, err
	}
	all := s.installedNames(t)
	if !slices.Contains(all, name) {
		return Outcome{}, fmt.Errorf("no %s installed as %q", t, name)
	}
	if err := s.ownList(rt.Name, t); err != nil {
		return Outcome{}, err
	}
	draft := cloneInstall(s.draft)
	r := draft.Runtimes[rt.Name]
	l, ok := toggled(includeList(r, t), name, on, all)
	if !ok {
		return Outcome{}, fmt.Errorf("excluding %s %q would leave runtime %s's \"all\" list selecting nothing; use SetList with no names to select none",
			t, name, rt.Name)
	}
	setIncludeList(&r, t, l)
	draft.Runtimes[rt.Name] = r
	return s.stage(draft)
}

// toggled is l with name selected or not; all are the installed names of
// its type. ok is false when an "all" list would exclude every one.
func toggled(l manifest.IncludeList, name string, on bool, all []string) (_ manifest.IncludeList, ok bool) {
	switch {
	case l.All && on:
		l.Exclude = slices.DeleteFunc(l.Exclude, func(n string) bool { return n == name })
		if len(l.Exclude) == 0 {
			l.Exclude = nil
		}
	case l.All:
		if !slices.Contains(l.Exclude, name) {
			l.Exclude = append(l.Exclude, name)
		}
		return l, !covers(l.Exclude, all)
	case on:
		// A literal list's order is its plan order: keep a sorted list
		// sorted, but never reorder one arranged by hand.
		if !slices.Contains(l.Names, name) {
			i := len(l.Names)
			if slices.IsSorted(l.Names) {
				i = sort.SearchStrings(l.Names, name)
			}
			l.Names = slices.Insert(append([]string{}, l.Names...), i, name)
		}
	default:
		if l.Names != nil {
			l.Names = slices.DeleteFunc(l.Names, func(n string) bool { return n == name })
		}
	}
	return l, true
}

// ownList refuses an edit of one runtime's list while a preset decides
// it. Writing the list there would expand the preset without a word, and
// editing the preset would change other runtimes: the caller chooses
// first, with TogglePreset, ToggleOwn or UsePreset (ADR 0022).
func (s *Session) ownList(runtime string, t components.Type) error {
	p := includeList(s.draft.Runtimes[runtime], t).Preset
	if p == "" {
		return nil
	}
	return fmt.Errorf("runtime %s takes its %s from preset %s (used by %s): change the preset, or give %s its own list first",
		runtime, t.Dir(), p, strings.Join(s.draft.PresetRuntimes(p), ", "), runtime)
}

// TogglePreset stages including or excluding the skill installed as name
// in the named preset, so in every runtime that uses it, and recomposes.
// The rules are Toggle's. A refused toggle stages nothing.
func (s *Session) TogglePreset(preset, name string, on bool) (Outcome, error) {
	l, ok := s.draft.Presets[preset]
	if !ok {
		return Outcome{}, fmt.Errorf("no preset %q in install.yml", preset)
	}
	all := s.installedNames(components.Skill)
	if !slices.Contains(all, name) {
		return Outcome{}, fmt.Errorf("no skill installed as %q", name)
	}
	if l, ok = toggled(l.Clone(), name, on, all); !ok {
		return Outcome{}, fmt.Errorf("excluding skill %q would leave preset %s's \"all\" list selecting nothing; write %s: [] in install.yml to select none", name, preset, preset)
	}
	draft := cloneInstall(s.draft)
	draft.SetPreset(preset, l)
	return s.stage(draft)
}

// ToggleOwn stages including or excluding the skill installed as name on
// a runtime that uses a preset, without changing the preset: the runtime
// gets its own copy of the list with that one change, in one edit. An
// "all" list that would exclude every skill becomes an empty one.
func (s *Session) ToggleOwn(runtime, name string, on bool) (Outcome, error) {
	rt, t, err := s.target(runtime, Skills)
	if err != nil {
		return Outcome{}, err
	}
	all := s.installedNames(t)
	if !slices.Contains(all, name) {
		return Outcome{}, fmt.Errorf("no %s installed as %q", t, name)
	}
	draft := cloneInstall(s.draft)
	r := draft.Runtimes[rt.Name]
	l := includeList(r, t)
	if l.Preset == "" {
		return Outcome{}, fmt.Errorf("runtime %s already has its own skills list", rt.Name)
	}
	l.Preset = ""
	l, ok := toggled(l, name, on, all)
	if !ok {
		l = manifest.IncludeList{Names: []string{}}
	}
	setIncludeList(&r, t, l)
	draft.Runtimes[rt.Name] = r
	return s.stage(draft)
}

// UsePreset stages the named preset as runtime's skill selection and
// recomposes. An empty name gives a runtime that uses a preset its own
// list: a copy of the preset's, so the plan stays the same.
func (s *Session) UsePreset(runtime, preset string) (Outcome, error) {
	rt, t, err := s.target(runtime, Skills)
	if err != nil {
		return Outcome{}, err
	}
	draft := cloneInstall(s.draft)
	if preset != "" {
		if err := draft.UsePreset(rt.Name, preset); err != nil {
			return Outcome{}, err
		}
		return s.stage(draft)
	}
	r := draft.Runtimes[rt.Name]
	l := includeList(r, t)
	if l.Preset == "" {
		return Outcome{}, fmt.Errorf("runtime %s already has its own skills list", rt.Name)
	}
	l.Preset = ""
	setIncludeList(&r, t, l)
	draft.Runtimes[rt.Name] = r
	return s.stage(draft)
}

// SetExclude stages runtime's list for typ as "all" minus exclude
// (installed names), and recomposes. Invalid names are staged and
// reported by the plan gate, as for a hand edit. An exclude covering
// every installed component is refused, as in Toggle.
func (s *Session) SetExclude(runtime string, typ ComponentType, exclude []string) (Outcome, error) {
	// a target error is left to setList, which reports it
	if rt, t, err := s.target(runtime, typ); err == nil {
		if all := s.installedNames(t); len(exclude) > 0 && len(all) > 0 && covers(exclude, all) {
			return Outcome{}, fmt.Errorf("excluding every %s would leave runtime %s's \"all\" list selecting nothing; use SetList with no names to select none",
				t, rt.Name)
		}
	}
	return s.setList(runtime, typ, manifest.IncludeList{All: true, Exclude: nilIfEmpty(exclude)})
}

// SetList stages runtime's list for typ as the literal names, in the
// given order (it is the plan order), and recomposes. A nil names drops
// the key; an empty one writes []. A list that selects nothing is
// allowed even for a type the runtime cannot place: that is how a saved
// selection of one, which fails the plan, is repaired.
func (s *Session) SetList(runtime string, typ ComponentType, names []string) (Outcome, error) {
	return s.setList(runtime, typ, manifest.IncludeList{Names: slices.Clone(names)})
}

func (s *Session) setList(runtime string, typ ComponentType, l manifest.IncludeList) (Outcome, error) {
	rt, t, err := s.target(runtime, typ)
	if err != nil && (l.Selected() || rt.Name == "") {
		return Outcome{}, err
	}
	if err := s.ownList(rt.Name, t); err != nil {
		return Outcome{}, err
	}
	draft := cloneInstall(s.draft)
	r := draft.Runtimes[rt.Name]
	setIncludeList(&r, t, l)
	draft.Runtimes[rt.Name] = r
	return s.stage(draft)
}

// SetOverride stages the override for key (origin/name) and recomposes.
// An empty installed name, or the shipped name itself, removes the
// override. References to the component's previous installed name (per
// the draft's overrides) in every runtime's include and exclude lists of
// its type, and in every preset, follow the rename, unless another component of that type
// also goes by that name, which leaves the reference ambiguous. A key
// matching no discovered component is refused, except that removing a
// staged override is always allowed: a stale one (its component no
// longer discovered) is exactly what makes the config fail.
func (s *Session) SetOverride(key, installed string) (Outcome, error) {
	var matched []components.Component
	for _, c := range s.resolved {
		if c.Key() == key {
			matched = append(matched, c)
		}
	}
	_, staged := s.draft.Overrides[key]
	if len(matched) == 0 && (installed != "" || !staged) {
		return Outcome{}, fmt.Errorf("override key %q matches no discovered component (want origin/name)", key)
	}
	shipped := key[strings.LastIndex(key, "/")+1:]
	if installed == "" {
		installed = shipped
	}
	draft := cloneInstall(s.draft)
	prev := s.installedAs(key, s.draft.Overrides)
	if installed == shipped {
		delete(draft.Overrides, key)
	} else {
		// Checked only here: a reset to the shipped name must stay
		// possible, since it repairs a config that holds a refused name.
		if err := components.CheckInstalledName(installed); err != nil {
			return Outcome{}, fmt.Errorf("override %s: %w", textfmt.EscapeLine(key), err)
		}
		draft.Overrides[key] = installed
	}
	for _, c := range matched {
		if prev == installed || s.nameShared(c.Type, key, prev) {
			continue
		}
		for name, r := range draft.Runtimes {
			l := includeList(r, c.Type)
			if l.Preset != "" {
				continue // SetPreset below follows the rename
			}
			l.Names = rename(l.Names, prev, installed)
			l.Exclude = rename(l.Exclude, prev, installed)
			setIncludeList(&r, c.Type, l)
			draft.Runtimes[name] = r
		}
		if c.Type != components.Skill {
			continue
		}
		for name, l := range draft.Presets {
			l.Names, l.Exclude = rename(l.Names, prev, installed), rename(l.Exclude, prev, installed)
			draft.SetPreset(name, l)
		}
	}
	return s.stage(draft)
}

// installedAs is the installed name of the component keyed key under
// overrides. It reads the overrides directly rather than s.resolved,
// which falls back to shipped names when the draft does not resolve.
func (s *Session) installedAs(key string, overrides map[string]string) string {
	if n, ok := overrides[key]; ok {
		return n
	}
	return key[strings.LastIndex(key, "/")+1:]
}

// nameShared reports whether a component of type t other than key goes
// by name under the draft's overrides.
func (s *Session) nameShared(t components.Type, key, name string) bool {
	return slices.ContainsFunc(s.resolved, func(c components.Component) bool {
		return c.Type == t && c.Key() != key && s.installedAs(c.Key(), s.draft.Overrides) == name
	})
}

// SetRef stages source's git ref in sources.yml. Setting the saved ref
// drops the staged one. It changes no plan: the new ref takes effect
// once saved and updated.
func (s *Session) SetRef(source, ref string) error {
	var saved []string
	for _, src := range s.sources {
		if src.Name == source {
			saved = append(saved, src.Ref)
		}
	}
	if len(saved) == 0 {
		return fmt.Errorf("sources.yml declares no source %q", source)
	}
	if ref == "" {
		return fmt.Errorf("source %s: empty ref", source)
	}
	if s.refs == nil {
		s.refs = map[string]string{}
	}
	s.refs[source] = ref
	if !slices.ContainsFunc(saved, func(r string) bool { return r != ref }) {
		delete(s.refs, source)
	}
	return nil
}

// stage makes draft the session's draft and recomposes under the shared
// repo lock; if the lock cannot be taken, nothing is staged.
func (s *Session) stage(draft manifest.Install) (Outcome, error) {
	if _, err := manifest.SaveInstall(s.origInstall, draft); err != nil {
		return Outcome{}, err // Save could not write it: refuse before it is staged
	}
	prev := s.draft
	s.draft = draft
	if err := s.withLock(flock.AcquireShared, s.recompute); err != nil {
		s.draft = prev
		return Outcome{}, err
	}
	return Outcome{Records: s.Records(), Findings: s.Findings(), PlanErr: s.PlanError()}, nil
}

func (s *Session) target(runtime string, typ ComponentType) (adapters.Runtime, components.Type, error) {
	t, ok := typ.internal()
	if !ok {
		return adapters.Runtime{}, "", fmt.Errorf("unknown component type %q", typ)
	}
	for _, rt := range adapters.Runtimes() {
		if rt.Name != runtime {
			continue
		}
		if !rt.Supports(t) {
			// rt and t still come back: clearing such a list is allowed
			return rt, t, fmt.Errorf("runtime %s has no destination for %ss", runtime, t)
		}
		return rt, t, nil
	}
	return adapters.Runtime{}, "", fmt.Errorf("unknown runtime %q", runtime)
}

// installedNames lists the distinct installed names of type t.
func (s *Session) installedNames(t components.Type) []string {
	var out []string
	for _, c := range s.resolved {
		if c.Type == t && !slices.Contains(out, c.Installed) {
			out = append(out, c.Installed)
		}
	}
	return out
}

func covers(exclude, all []string) bool {
	for _, n := range all {
		if !slices.Contains(exclude, n) {
			return false
		}
	}
	return true
}

func rename(names []string, from, to string) []string {
	for i, n := range names {
		if n == from {
			names[i] = to
		}
	}
	return names
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return slices.Clone(s)
}
