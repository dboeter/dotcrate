package manifest

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// presetPrefix starts a runtime's reference to a preset: preset:<name>.
const presetPrefix = "preset:"

var presetName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// Presets are install.yml's named skill lists (ADR 0022). Every list is
// an ordinary one: presets do not refer to each other.
type Presets map[string]IncludeList

// UnmarshalYAML decodes the presets mapping and refuses what a runtime's
// own list would let pass but a definition must not be: no value, a
// reference to another preset, or a name preset:<name> cannot hold.
func (p *Presets) UnmarshalYAML(value *yaml.Node) error {
	var lists map[string]IncludeList
	if err := value.Decode(&lists); err != nil {
		return fmt.Errorf("presets: %w", err)
	}
	// the decoder drops a key without a value, so look at the nodes
	for i := 0; i+1 < len(value.Content); i += 2 {
		if value.Content[i+1].ShortTag() == "!!null" {
			return fmt.Errorf("preset %q has no list; write [] to select nothing", value.Content[i].Value)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(lists)) {
		l := lists[name]
		if !presetName.MatchString(name) {
			return fmt.Errorf(`preset name %q is not a plain name (letters, digits, ".", "_", "-"; starting with a letter, digit or "_")`, name)
		}
		if l.Preset != "" || slices.ContainsFunc(l.Names, func(n string) bool { return strings.HasPrefix(n, presetPrefix) }) {
			return fmt.Errorf("preset %q refers to another preset; presets do not compose, so list the skills", name)
		}
	}
	*p = lists
	return nil
}

// resolvePresets replaces each reference by its preset's list, keeping
// the name. The first bad reference, by runtime name, fails.
func (in *Install) resolvePresets() error {
	for _, rt := range slices.Sorted(maps.Keys(in.Runtimes)) {
		r := in.Runtimes[rt]
		for _, key := range listKeys {
			l, _ := r.List(key)
			if l.Preset == "" {
				continue
			}
			if key != presetKey {
				return fmt.Errorf("runtime %s: %s: a preset holds skills only; write the list, not %s%s", rt, key, presetPrefix, l.Preset)
			}
			def, ok := in.Presets[l.Preset]
			if !ok {
				return fmt.Errorf("runtime %s: skills: no preset %q under presets: (defined: %s)", rt, l.Preset, in.presetNames())
			}
			r.SetList(key, def.named(l.Preset))
		}
		in.Runtimes[rt] = r
	}
	return nil
}

// presetKey is the one list key that can refer to a preset.
const presetKey = "skills"

func (in Install) presetNames() string {
	if len(in.Presets) == 0 {
		return "none"
	}
	return strings.Join(slices.Sorted(maps.Keys(in.Presets)), ", ")
}

// Why names the rule of install.yml by which l selects a component:
// "all", "list", or "preset:<name>".
func (l IncludeList) Why() string {
	switch {
	case l.Preset != "":
		return presetPrefix + l.Preset
	case l.All:
		return "all"
	}
	return "list"
}

// named is a copy of the definition l as a runtime that refers to it
// holds it.
func (l IncludeList) named(preset string) IncludeList {
	l = l.Clone()
	l.Preset = preset
	return l
}

// UsePreset makes runtime's skills a reference to the named preset.
func (in *Install) UsePreset(runtime, name string) error {
	def, ok := in.Presets[name]
	if !ok {
		return fmt.Errorf("no preset %q in install.yml (defined: %s)", name, in.presetNames())
	}
	r := in.Runtimes[runtime]
	r.SetList(presetKey, def.named(name))
	if in.Runtimes == nil {
		in.Runtimes = map[string]Runtime{}
	}
	in.Runtimes[runtime] = r
	return nil
}

// SetPreset replaces the named preset's list, in the definition and in
// every runtime that refers to it.
func (in *Install) SetPreset(name string, l IncludeList) {
	l.Preset = ""
	in.Presets[name] = l.Clone()
	for _, rt := range in.PresetRuntimes(name) {
		r := in.Runtimes[rt]
		r.SetList(presetKey, l.named(name))
		in.Runtimes[rt] = r
	}
}

// PresetRuntimes names the runtimes that refer to the named preset,
// sorted.
func (in Install) PresetRuntimes(name string) []string {
	out := []string{}
	for _, rt := range slices.Sorted(maps.Keys(in.Runtimes)) {
		if l, _ := in.Runtimes[rt].List(presetKey); l.Preset == name {
			out = append(out, rt)
		}
	}
	return out
}

// errDiverged is a bug in a caller: it changed the list of a runtime
// that refers to a preset, and writing the reference would drop that
// change without a word.
var errDiverged = errors.New("the list differs from the preset it refers to")

// checkPresets reports a draft whose references SaveInstall cannot write
// truthfully.
func (in Install) checkPresets() error {
	for _, rt := range slices.Sorted(maps.Keys(in.Runtimes)) {
		for _, key := range listKeys {
			l, _ := in.Runtimes[rt].List(key)
			if l.Preset == "" {
				continue
			}
			def, ok := in.Presets[l.Preset]
			if !ok || key != presetKey {
				return fmt.Errorf("runtime %s: %s refers to preset %q, which does not exist", rt, key, l.Preset)
			}
			if !listEqual(def.named(l.Preset), l) {
				return fmt.Errorf("runtime %s: preset %q: %w", rt, l.Preset, errDiverged)
			}
		}
	}
	return nil
}

// rename is an installed name an edit replaced by another.
type rename struct{ from, to string }

// renames lists the installed names that differ between two override maps.
func renames(old, draft map[string]string) []rename {
	name := func(overrides map[string]string, key string) string {
		if n, ok := overrides[key]; ok {
			return n
		}
		return key[strings.LastIndex(key, "/")+1:]
	}
	keys := maps.Clone(old)
	if keys == nil {
		keys = map[string]string{}
	}
	maps.Copy(keys, draft)
	var out []rename
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if from, to := name(old, key), name(draft, key); from != to {
			out = append(out, rename{from, to})
		}
	}
	return out
}

// writePresets edits the changed presets in place. It adds, removes and
// renames names in a list without touching the other entries, so the
// comments beside them survive. A preset that only a YAML merge key
// brings in gets an explicit entry, which wins over the merged one; when
// the whole presets mapping comes from one, each preset gets an entry,
// since an explicit presets: key hides the merged one.
func writePresets(root *yaml.Node, old, draft Install) {
	if maps.EqualFunc(old.Presets, draft.Presets, listEqual) {
		return
	}
	defs := mapValue(root, "presets")
	inherited := defs == nil
	if inherited {
		mapAppend(root, "presets", &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
		defs = mapValue(root, "presets")
	}
	renamed := renames(old.Overrides, draft.Overrides)
	for _, name := range slices.Sorted(maps.Keys(draft.Presets)) {
		l := draft.Presets[name]
		if listEqual(old.Presets[name], l) && !inherited {
			continue
		}
		n := mapValue(defs, name)
		switch {
		case n == nil:
			writeList(defs, name, l)
		case !l.All && n.Kind == yaml.SequenceNode:
			editNames(n, l.Names, renamed)
		case l.All && len(l.Exclude) > 0 && seqItems(mapValue(n, "exclude")) != nil:
			editNames(mapValue(n, "exclude"), l.Exclude, renamed)
		default:
			writeList(defs, name, l)
		}
	}
}

// editNames makes the sequence n hold names. Each name keeps the entry,
// and so the comments, it has under that name or had before a rename; a
// name that is new to the list gets a new entry.
func editNames(n *yaml.Node, names []string, renamed []rename) {
	left := slices.Clone(n.Content)
	take := func(match func(string) bool) *yaml.Node {
		i := slices.IndexFunc(left, func(c *yaml.Node) bool { return match(c.Value) })
		if i < 0 {
			return nil
		}
		found := left[i]
		left = slices.Delete(left, i, i+1)
		return found
	}
	var content []*yaml.Node
	for _, name := range names {
		// the rename first: two skills can swap names
		entry := take(func(v string) bool { return slices.Contains(renamed, rename{v, name}) })
		if entry == nil {
			entry = take(func(v string) bool { return v == name })
		}
		switch {
		case entry == nil:
			entry = scalar(name)
		case entry.Value != name:
			replace(entry, scalar(name))
		}
		content = append(content, entry)
	}
	n.Content = content
	if len(content) == 0 {
		n.Style = yaml.FlowStyle // an empty list is written []
	}
}
