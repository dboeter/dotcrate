// Package components discovers components on disk — own and vendored,
// of every type — applies declared override renames, and selects the
// components a runtime's include list names.
package components

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// OriginOwn is the origin of components written in this repo, as opposed
// to an upstream source name.
const OriginOwn = "own"

// Type is a component type. Its value is the prose name, used in
// messages; Dir gives its directory and install.yml key.
type Type string

const (
	Skill Type = "skill"
	Agent Type = "agent definition"
	Hook  Type = "hook"
)

// Types lists every component type in planning order.
var Types = []Type{Skill, Agent, Hook}

// Dir is the type's directory under the repo root and under
// upstream/<source>/, and its key in an install.yml runtime entry.
func (t Type) Dir() string {
	switch t {
	case Skill:
		return "skills"
	case Agent:
		return "agents"
	case Hook:
		return "hooks"
	}
	panic("unknown component type " + string(t))
}

// Component is one discovered component. Installed is the post-override
// installed name, set by Resolve.
type Component struct {
	Type      Type
	Name      string // as shipped: a skill's or hook's directory name, an agent definition's file stem
	Origin    string // OriginOwn or an upstream source name
	Path      string // absolute: a skill's or hook's directory, an agent definition's .md file
	Installed string
}

// Key identifies a component for override lookup: origin/name. It does
// not include the type, so one override renames every type sharing it.
func (c Component) Key() string { return c.Origin + "/" + c.Name }

// Sort orders components in Discover's deterministic order: type by type
// in Types order, own first, then upstream origins sorted, then names
// sorted within each origin.
func Sort(list []Component) {
	rank := func(c Component) (int, bool, string, string) {
		return slices.Index(Types, c.Type), c.Origin != OriginOwn, c.Origin, c.Name
	}
	slices.SortStableFunc(list, func(a, b Component) int {
		at, ao, aorig, aname := rank(a)
		bt, bo, borig, bname := rank(b)
		if at != bt {
			return at - bt
		}
		if ao != bo {
			if ao {
				return 1
			}
			return -1
		}
		if c := strings.Compare(aorig, borig); c != 0 {
			return c
		}
		return strings.Compare(aname, bname)
	})
}

// Discover lists components under <repo>/<type dir> (origin "own") and
// <repo>/upstream/<source>/<type dir>, in deterministic order: type by
// type in Types order; within a type own first, then upstream sources
// sorted, names sorted within each origin.
//
// A skill or a hook is a directory; an agent definition is a regular
// <name>.md file directly in agents/. Anything else in those directories (a
// .gitkeep, a stray file, a subdirectory of agents/) is not a component
// and is skipped, so no gate sees it.
func Discover(repoRoot string) ([]Component, error) {
	var sources []string
	entries, err := os.ReadDir(filepath.Join(repoRoot, "upstream"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			sources = append(sources, e.Name())
		}
	}
	var out []Component
	for _, t := range Types {
		found, err := discoverIn(t, OriginOwn, filepath.Join(repoRoot, t.Dir()))
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		for _, src := range sources {
			found, err := discoverIn(t, src, filepath.Join(repoRoot, "upstream", src, t.Dir()))
			if err != nil {
				return nil, err
			}
			out = append(out, found...)
		}
	}
	return out, nil
}

func discoverIn(t Type, origin, dir string) ([]Component, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Component
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		switch {
		case (t == Skill || t == Hook) && e.IsDir():
			out = append(out, Component{Type: t, Name: e.Name(), Origin: origin, Path: path})
		case t == Agent && e.Type().IsRegular() && filepath.Ext(e.Name()) == ".md":
			out = append(out, Component{Type: t, Name: strings.TrimSuffix(e.Name(), ".md"), Origin: origin, Path: path})
		}
	}
	return out, nil
}

// yamlWord is a plain scalar that a YAML 1.1 loader reads as a boolean
// or null. yaml.v3 keeps yes, no, on and off as strings, a runtime's
// loader may not.
var yamlWord = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|null)$`)

// CheckInstalledName reports why name cannot be an override's installed
// name, or nil. An installed name becomes a destination path segment
// and, unquoted, the frontmatter name of the renamed component, so it
// must be one plain path segment that every YAML loader reads back as
// the same string.
func CheckInstalledName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf(`installed name %q is not a plain name (letters, digits, ".", "_", "-"; starting with a letter, digit or "_")`, name)
	}
	var v any
	err := yaml.Unmarshal([]byte(name), &v)
	if _, isString := v.(string); err != nil || !isString || yamlWord.MatchString(name) {
		return fmt.Errorf("installed name %q reads as a YAML boolean, null, number or date, not a name", name)
	}
	return nil
}

// OverrideError is what is wrong with an override in install.yml. The checks
// report it, and it stops the plan too.
type OverrideError struct{ Err error }

func (e OverrideError) Error() string { return e.Err.Error() }
func (e OverrideError) Unwrap() error { return e.Err }

// UnknownError: the config needs a component that it does not have: a name in
// install.yml, one that a hook requires, or any that is left to select. A source
// that is not fetched yet can have it.
type UnknownError struct{ Err error }

func (e UnknownError) Error() string { return e.Err.Error() }
func (e UnknownError) Unwrap() error { return e.Err }

// OriginError is what is wrong with a component of Origin as it is here. After a
// fetch it can be another.
type OriginError struct {
	Origin string
	Err    error
}

func (e OriginError) Error() string { return e.Err.Error() }
func (e OriginError) Unwrap() error { return e.Err }

// Resolve sets each component's installed name: the declared override
// for its origin/name key, or its own name. Every override key must
// match at least one discovered component; a stale or misspelled key
// fails, and so does an override to a name CheckInstalledName refuses.
// Duplicate installed names are left for the collision gate and plan
// validation to report.
func Resolve(list []Component, overrides map[string]string) ([]Component, error) {
	byKey := map[string][]int{}
	out := slices.Clone(list)
	for i := range out {
		out[i].Installed = out[i].Name
		byKey[out[i].Key()] = append(byKey[out[i].Key()], i)
	}
	for _, key := range slices.Sorted(maps.Keys(overrides)) {
		idx, ok := byKey[key]
		if !ok {
			return nil, OverrideError{UnknownError{fmt.Errorf("override key %q matches no discovered component (want origin/name)", key)}}
		}
		if err := CheckInstalledName(overrides[key]); err != nil {
			return nil, OverrideError{fmt.Errorf("override %s: %w", textfmt.EscapeLine(key), err)}
		}
		for _, i := range idx {
			out[i].Installed = overrides[key]
		}
	}
	return out, nil
}

// Select returns the resolved components of type t that the include
// list l names. "all" selects every one in resolved order, minus any
// whose installed name exclude lists; a literal list selects in list
// order, every component of type t whose installed name matches. An
// empty list selects nothing.
func Select(resolved []Component, t Type, l manifest.IncludeList) ([]Component, error) {
	key := t.Dir()
	if l.Preset != "" {
		key += " (preset " + l.Preset + ")"
	}
	if len(l.Exclude) > 0 && !l.All {
		return nil, fmt.Errorf("%s: exclude applies only to %q; a literal list excludes by omission", key, "all")
	}
	var ofType []Component
	for _, c := range resolved {
		if c.Type == t {
			ofType = append(ofType, c)
		}
	}
	var selected []Component
	if l.All {
		excluded := map[string]bool{}
		for _, name := range l.Exclude {
			if excluded[name] {
				return nil, fmt.Errorf("%s: exclude repeats %q", key, name)
			}
			if !slices.ContainsFunc(ofType, func(c Component) bool { return c.Installed == name }) {
				return nil, UnknownError{fmt.Errorf("%s: exclude names unknown %s %q", key, t, name)}
			}
			excluded[name] = true
		}
		for _, c := range ofType {
			if !excluded[c.Installed] {
				selected = append(selected, c)
			}
		}
	} else {
		for _, name := range l.Names {
			found := false
			for _, c := range ofType {
				if c.Installed == name {
					selected = append(selected, c)
					found = true
				}
			}
			if !found && strings.HasPrefix(name, "preset:") {
				return nil, fmt.Errorf("%s: include list names unknown %s %q; a preset stands alone, not inside a list", key, t, name)
			}
			if !found {
				return nil, UnknownError{fmt.Errorf("%s: include list names unknown %s %q", key, t, name)}
			}
		}
	}
	// a bare "all" over an empty directory is fine: dotcrate init scaffolds it
	if len(selected) == 0 && (len(l.Names) > 0 || len(l.Exclude) > 0) {
		return nil, UnknownError{fmt.Errorf("%s: include list selects zero components", key)}
	}
	return selected, nil
}
