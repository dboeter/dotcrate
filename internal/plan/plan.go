// Package plan defines operation records, their canonical pipe-delimited
// serialization, and plan composition from registered planners.
package plan

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/manifest"
)

// Config carries the inputs every planner needs. Install, when set, is a
// staged install.yml that replaces the file on disk for planning and
// checks; nil means read install.yml from RepoRoot.
type Config struct {
	RepoRoot string
	Install  *manifest.Install
	// Added are own components to plan and check as if the config held
	// them, for the preview of an import. Their Path lies outside the
	// config; nothing but a preview sets it.
	Added []components.Component
	// Without are the sources whose components count as not there, although an
	// older version of them can be. Before sets it.
	Without []string
}

// Discover lists the config's components, the Added ones included and those of
// the sources in Without left out, in components.Discover's order.
func (c Config) Discover() ([]components.Component, error) {
	found, err := components.Discover(c.RepoRoot)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(x components.Component) bool { return slices.Contains(c.Without, x.Origin) })
	if len(c.Added) > 0 {
		found = append(found, c.Added...)
		components.Sort(found)
	}
	return found, nil
}

// Before is c as far as it is known before a fetch of sources: without their
// components, and without each name in install.yml that no other component has,
// since one of theirs can have it. So what its plan and its checks find is what
// such a fetch does not change.
func (c Config) Before(sources []string) (Config, error) {
	if len(sources) == 0 {
		return c, nil
	}
	inst, err := c.LoadInstall()
	if err != nil {
		return c, err
	}
	c.Without = sources
	here, err := c.Discover()
	if err != nil {
		return c, err
	}
	known := manifest.Install{Overrides: map[string]string{}, Runtimes: map[string]manifest.Runtime{}, Presets: inst.Presets, Awaits: map[string]string{}}
	for key, name := range inst.Overrides {
		if origin, _, _ := strings.Cut(key, "/"); slices.Contains(sources, origin) {
			known.Awaits[key] = name
		} else {
			known.Overrides[key] = name
		}
	}
	resolved, err := components.Resolve(here, known.Overrides)
	if err != nil { // the checks say why, and the shipped names are left
		if resolved, err = components.Resolve(here, nil); err != nil {
			return c, err
		}
	}
	for name, rt := range inst.Runtimes {
		for _, t := range components.Types {
			if l, ok := rt.List(t.Dir()); ok {
				rt.SetList(t.Dir(), knownOf(l, t, resolved))
			}
		}
		known.Runtimes[name] = rt
	}
	c.Install = &known
	return c, nil
}

// knownOf is l with only the names that a component of type t in here has, and
// with what it can select of the others.
func knownOf(l manifest.IncludeList, t components.Type, here []components.Component) manifest.IncludeList {
	names := map[string]bool{}
	for _, c := range here {
		if c.Type == t {
			names[c.Installed] = true
		}
	}
	l.Awaits, l.AwaitsAll = nil, l.All
	if l.All {
		others := slices.DeleteFunc(slices.Sorted(maps.Keys(names)), func(n string) bool { return slices.Contains(l.Exclude, n) })
		l.Awaits = slices.Concat(l.Exclude, others)
	}
	keep := func(list []string) []string {
		var out []string
		for _, n := range list {
			if names[n] || strings.HasPrefix(n, "preset:") { // which is no name
				out = append(out, n)
			} else if !l.All {
				l.Awaits = append(l.Awaits, n)
			}
		}
		return out
	}
	l.Names, l.Exclude = keep(l.Names), keep(l.Exclude)
	for _, n := range l.Exclude {
		delete(names, n)
	}
	if len(l.Exclude) > 0 && len(names) == 0 { // all that it selects is still to come
		l.All, l.Exclude = false, nil
	}
	return l
}

// LoadInstall returns the staged install.yml, or the one on disk.
func (c Config) LoadInstall() (manifest.Install, error) {
	if c.Install != nil {
		return *c.Install, nil
	}
	return manifest.LoadInstall(c.RepoRoot)
}

// Attribution names the component a record came from. It is zero for
// records no component decided, such as the shared skill index.
type Attribution struct {
	Type      string // "skills", "agents", or "hooks"
	Origin    string // components.OriginOwn or an upstream source name
	Component string // name as shipped
	Installed string // installed name; differs from Component after an override
}

// The operation kinds a record can have.
const (
	KindRender = "render"
	KindSeed   = "seed"
	KindMerge  = "merge"
)

// Record is one desired filesystem operation. Renderer applies to render
// records, and to merge records whose fragment a renderer builds. Renderer and From are not part of the canonical
// serialization; core ignores From.
type Record struct {
	Kind        string // KindRender, KindSeed, or KindMerge
	Owner       string // "shared" or a runtime ID
	Source      string
	Destination string
	Argument    string // render: "managed"; seed: empty; merge: "json"
	Renderer    string // render: registered renderer name; merge: optional, builds the fragment (ADR 0009)
	From        Attribution
	// Supersedes: the runtime loads every file in the destination's
	// directory, so this one takes the place of any other that an earlier
	// install placed there and the plan no longer names, edited or not.
	// Not part of the canonical serialization.
	Supersedes bool
}

// Line returns the canonical serialization:
// kind|owner|source|destination|argument.
func (r Record) Line() string {
	return strings.Join([]string{r.Kind, r.Owner, r.Source, r.Destination, r.Argument}, "|")
}

// PlannerFunc returns ordered records for one owner. Planners are pure:
// they must not mutate persistent state, and Compose runs each twice to
// reject nondeterministic output.
type PlannerFunc func(cfg Config, home string) ([]Record, error)

var planners = map[string]PlannerFunc{}

// RegisterPlanner registers fn under owner; duplicate registration is a
// bug and panics.
func RegisterPlanner(owner string, fn PlannerFunc) {
	if _, dup := planners[owner]; dup {
		panic("plan: duplicate planner " + owner)
	}
	planners[owner] = fn
}

// OwnerRegistered reports whether owner is "shared" or a registered
// planner.
func OwnerRegistered(owner string) bool {
	if owner == "shared" {
		return true
	}
	_, ok := planners[owner]
	return ok
}

// Compose runs the shared planner first, then the rest in stable sorted
// order, and rejects a planner whose two runs differ.
func Compose(cfg Config, home string) ([]Record, error) {
	var out []Record
	for _, owner := range Owners() {
		fn := planners[owner]
		first, err := fn(cfg, home)
		if err != nil {
			return nil, fmt.Errorf("planner %s: %w", owner, err)
		}
		second, err := fn(cfg, home)
		if err != nil {
			return nil, fmt.Errorf("planner %s: %w", owner, err)
		}
		if !slices.Equal(first, second) {
			return nil, fmt.Errorf("planner %s: nondeterministic output across two compositions with identical inputs", owner)
		}
		out = append(out, first...)
	}
	return out, nil
}

// Owners returns every registered planner owner in compose order: "shared"
// first, then the rest sorted.
func Owners() []string {
	var names []string
	for name := range planners {
		if name != "shared" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if _, ok := planners["shared"]; ok {
		names = append([]string{"shared"}, names...)
	}
	return names
}
