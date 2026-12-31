package adapters

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
)

// hookFormat is what an adapter that takes hooks knows of its runtime's
// hook format: the runtime's name (the HOOK.md block key and the
// install.yml runtime), its documented event names and handler types,
// and the renderer that builds its registration (ADR 0009, ADR 0011).
// It is one runtime's own list, never a mapping between runtimes.
type hookFormat struct {
	runtime  string
	renderer string
	events   []string
	handlers []string
	// grouped: the registration is {<hook name>: {event: entries}}, one
	// named group per hook component, not {"hooks": {event: entries}}.
	grouped bool
	// flat events take handlers as their entries, with no matcher and no
	// hooks list; every other event takes {matcher, hooks: [handlers]}.
	flat []string
	// typeOptional: a handler without a type is a command handler.
	typeOptional bool
}

// hookDirToken is the one thing dotcrate changes in a block: the absolute
// path of the component's installed directory, with forward slashes.
const hookDirToken = "{dir}"

// dirPath is a {dir} path as the plan checks it: from {dir} to the next
// whitespace or quote.
var dirPath = regexp.MustCompile(`\{dir\}([^\s"']*)`)

// hookComponent is a parsed HOOK.md. blocks maps a runtime name to its
// block, the value of that runtime's hooks key; none makes a library.
type hookComponent struct {
	c        components.Component
	requires []string
	blocks   map[string]any
}

func (h hookComponent) library() bool { return len(h.blocks) == 0 }

// HookError is what is wrong in the HOOK.md of a hook component.
type HookError struct {
	Name, File string
	Err        error
}

func (e *HookError) Error() string { return "hook " + e.Name + ": " + e.Err.Error() }
func (e *HookError) Unwrap() error { return e.Err }

func hookError(c components.Component, format string, args ...any) error {
	return &HookError{c.Name, filepath.Join(c.Path, "HOOK.md"), fmt.Errorf(format, args...)}
}

// parseHook reads a hook component's HOOK.md frontmatter. It holds
// description, requires, and one block per runtime dotcrate names; any other
// key fails, so a typo cannot turn a guard into a file nobody calls.
func parseHook(c components.Component) (hookComponent, error) {
	h := hookComponent{c: c, blocks: map[string]any{}}
	file := filepath.Join(c.Path, "HOOK.md")
	data, err := os.ReadFile(file)
	if err != nil {
		return h, hookError(c, "%w", err)
	}
	fm, err := components.ParseFrontmatter(data)
	if err != nil {
		return h, hookError(c, "%s: frontmatter: %w", file, err)
	}
	for _, k := range slices.Sorted(maps.Keys(fm)) {
		v := fm[k]
		switch {
		case k == "description":
		case k == "requires":
			list, ok := v.([]any)
			if !ok {
				return h, hookError(c, "requires must be a list of component names")
			}
			for _, e := range list {
				s, ok := e.(string)
				if !ok {
					return h, hookError(c, "requires must be a list of component names")
				}
				h.requires = append(h.requires, s)
			}
		case k == "name":
			return h, hookError(c, "HOOK.md has a name key; the directory is the name, remove it")
		case runtimeNamed(k):
			h.blocks[k] = v
		default:
			return h, hookError(c, "HOOK.md has unknown key %q (want description, requires, or a runtime name: %s)",
				k, strings.Join(runtimeNames(), ", "))
		}
	}
	return h, nil
}

// requirementsMet fails when runtime does not select a hook that h requires,
// and awaited does not have it.
func (h hookComponent) requirementsMet(selected map[string]hookComponent, awaited func(lib string) bool, runtime string) error {
	for _, lib := range h.requires {
		if _, ok := selected[lib]; !ok && !awaited(lib) {
			return fmt.Errorf("hook %s requires %s, which is not selected for runtime %s; add it to the hooks list", h.c.Name, lib, runtime)
		}
	}
	return nil
}

// awaited reports whether list selects the hook lib and no component has that
// name, but a source can that cfg is without. A name that list leaves out waits
// in Awaits too.
func awaited(cfg plan.Config, list manifest.IncludeList, resolved []components.Component, lib string) bool {
	known := slices.ContainsFunc(resolved, func(c components.Component) bool { return c.Type == components.Hook && c.Name == lib })
	return len(cfg.Without) > 0 && !known && slices.Contains(list.Awaits, lib) != list.All
}

// HookEvents names the events for which the hook with its HOOK.md at path is
// installed, as far as that file says so.
func HookEvents(home, path string) []string {
	at, ok := PlaceOf(home, path)
	if !ok {
		return nil
	}
	h, err := parseHook(components.Component{Name: at.Name, Path: filepath.Dir(path)})
	if err != nil {
		return nil
	}
	block, _ := h.blocks[at.Runtime].(map[string]any)
	return slices.Sorted(maps.Keys(block))
}

func runtimeNames() []string {
	var out []string
	for _, rt := range Runtimes() {
		out = append(out, rt.Name)
	}
	return out
}

func runtimeNamed(name string) bool { return slices.Contains(runtimeNames(), name) }

// hookFragment builds the runtime's registration from the blocks of every
// hook component its include list selects: {"hooks": {event: entries}},
// each event's entries in component name order, {dir} replaced with
// hooksDir/<name>; for a grouped format, {<name>: {event: entries}}. It returns nil when no selected hook has a block for
// the runtime (only libraries, or nothing). The planner calls it to fail
// before mutation and to decide whether to emit the merge record; the
// runtime's renderer calls it for the bytes, so both see one rule.
func hookFragment(cfg plan.Config, f hookFormat, hooksDir string) ([]byte, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	list := inst.Runtimes[f.runtime].Hooks
	if !list.Selected() {
		return nil, nil
	}
	discovered, err := cfg.Discover()
	if err != nil {
		return nil, err
	}
	resolved, err := components.Resolve(discovered, inst.Overrides)
	if err != nil {
		return nil, err
	}
	selected, err := components.Select(resolved, components.Hook, list)
	if err != nil {
		return nil, err
	}
	byName := map[string]hookComponent{}
	for _, c := range selected {
		if c.Installed != c.Name {
			return nil, components.OverrideError{Err: fmt.Errorf("hook %s cannot be renamed (an override renames %s to %s; an override key renames every component type sharing its origin/name): a library's sibling path names its directory; remove the override",
				c.Name, c.Key(), c.Installed)}
		}
		h, err := parseHook(c)
		if err != nil {
			return nil, err
		}
		byName[c.Name] = h
	}
	events := map[string][]any{}
	groups := map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		h := byName[name]
		if err := h.requirementsMet(byName, func(lib string) bool { return awaited(cfg, list, resolved, lib) }, f.runtime); err != nil {
			return nil, err
		}
		if h.library() {
			continue
		}
		block, ok := h.blocks[f.runtime]
		if !ok {
			return nil, fmt.Errorf("hook %s has no %s: block, so its author has not checked it against %s; exclude it for %s or add a block",
				name, f.runtime, f.runtime, f.runtime)
		}
		dir := filepath.ToSlash(filepath.Join(hooksDir, name))
		into := events
		if f.grouped {
			into = map[string][]any{}
			groups[name] = into
		}
		if err := addBlock(f, h, byName, block, dir, into); err != nil {
			return nil, hookError(h.c, "%s block: %w", f.runtime, err)
		}
	}
	if f.grouped {
		if len(groups) == 0 {
			return nil, nil
		}
		return json.Marshal(groups)
	}
	if len(events) == 0 {
		return nil, nil
	}
	return json.Marshal(map[string]any{"hooks": events})
}

// addBlock checks one block against the runtime's format and the files
// the plan places, and appends its entries, {dir} replaced, to events.
func addBlock(f hookFormat, h hookComponent, byName map[string]hookComponent, block any, dir string, events map[string][]any) error {
	m, ok := block.(map[string]any)
	if !ok || len(m) == 0 {
		// an empty block would install a guard nothing calls
		return errors.New("must map at least one event name to a list of entries")
	}
	for _, event := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(f.events, event) {
			return fmt.Errorf("unknown %s event %q", f.runtime, event)
		}
		entries, ok := m[event].([]any)
		if !ok || len(entries) == 0 {
			return fmt.Errorf("%s must be a non-empty list of entries", event)
		}
		for _, e := range entries {
			entry, ok := e.(map[string]any)
			flat := slices.Contains(f.flat, event)
			switch {
			case flat && (!ok || entry["hooks"] != nil || entry["matcher"] != nil):
				return fmt.Errorf("%s takes handlers directly, with no matcher and no hooks list", event)
			case flat:
				if err := checkHandler(f, h, byName, event, entry); err != nil {
					return err
				}
			case !ok:
				return fmt.Errorf("%s: an entry must be a mapping with a hooks list", event)
			default:
				handlers, ok := entry["hooks"].([]any)
				if !ok || len(handlers) == 0 {
					return fmt.Errorf("%s: an entry must hold a non-empty hooks list", event)
				}
				for _, hd := range handlers {
					if err := checkHandler(f, h, byName, event, hd); err != nil {
						return err
					}
				}
			}
			v, err := jsonValue(entry, dir)
			if err != nil {
				return fmt.Errorf("%s: %w", event, err)
			}
			events[event] = append(events[event], v)
		}
	}
	return nil
}

// checkHandler plans only type: command handlers, and checks every {dir}
// path in the command and its args against the files the plan places.
func checkHandler(f hookFormat, h hookComponent, byName map[string]hookComponent, event string, hd any) error {
	m, ok := hd.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: a handler must be a mapping", event)
	}
	typ, _ := m["type"].(string)
	if _, set := m["type"]; !set && f.typeOptional {
		typ = "command"
	}
	switch {
	case !slices.Contains(f.handlers, typ):
		return fmt.Errorf("%s: unknown %s handler type %q", event, f.runtime, typ)
	case typ != "command":
		return fmt.Errorf("%s: handler type %q: only type: command handlers are planned", event, typ)
	}
	command, _ := m["command"].(string)
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("%s: a command handler needs a command", event)
	}
	if strings.HasPrefix(strings.TrimLeftFunc(command, func(r rune) bool { return unicode.IsSpace(r) || r == '"' || r == '\'' }), hookDirToken) {
		return fmt.Errorf("%s: a command starts with {dir}; dotcrate installs no executable bit, so name its interpreter: bash \"{dir}/script.sh\"", event)
	}
	strs := []string{command}
	if args, ok := m["args"].([]any); ok {
		for _, a := range args {
			if s, ok := a.(string); ok {
				strs = append(strs, s)
			}
		}
	}
	for _, s := range strs {
		for _, match := range dirPath.FindAllStringSubmatch(s, -1) {
			if err := checkDirPath(h, byName, match[1]); err != nil {
				return fmt.Errorf("%s: %s: %w", event, match[0], err)
			}
		}
	}
	return nil
}

// checkDirPath checks one path after {dir}. Bare {dir} names the
// component's directory. Otherwise it is /<file>, a regular file the
// component places, or /../<library>/<file>, one a library in requires
// places. Each segment must be a plain name: dotcrate installs no empty
// directory and no symlink, so a path through either would not resolve
// once installed.
func checkDirPath(h hookComponent, byName map[string]hookComponent, p string) error {
	if p == "" {
		return nil
	}
	rel, ok := strings.CutPrefix(p, "/")
	if !ok {
		return errors.New("a path after {dir} starts with /")
	}
	owner := h
	if after, isLib := strings.CutPrefix(rel, "../"); isLib {
		lib, rest, _ := strings.Cut(after, "/")
		if lib == "" || !slices.Contains(h.requires, lib) {
			return fmt.Errorf("names library %q, which requires: does not list", lib)
		}
		if owner, ok = byName[lib]; !ok { // its source is not fetched yet
			return nil
		}
		rel = rest
	}
	segs := strings.Split(rel, "/")
	dir := owner.c.Path
	for i, s := range segs {
		if s == "" || s == "." || s == ".." {
			return fmt.Errorf("names no file of %s: each path segment must be a plain name", owner.c.Name)
		}
		dir = filepath.Join(dir, s)
		fi, err := os.Lstat(dir)
		last := i == len(segs)-1
		if err != nil || (last && !fi.Mode().IsRegular()) || (!last && !fi.IsDir()) {
			return fmt.Errorf("%s places no file %s", owner.c.Name, rel)
		}
	}
	return nil
}

// jsonValue converts a decoded YAML value to one JSON encodes as the
// same value, replacing {dir} in every string. A value JSON cannot hold
// as written (a non-string key, a date) fails rather than change.
func jsonValue(v any, dir string) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			c, err := jsonValue(e, dir)
			if err != nil {
				return nil, err
			}
			out[k] = c
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			c, err := jsonValue(e, dir)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	case string:
		return strings.ReplaceAll(x, hookDirToken, dir), nil
	case int, int64, uint64, float64, bool, nil:
		return x, nil
	default:
		return nil, fmt.Errorf("a value of type %T has no JSON form; quote it", v)
	}
}
