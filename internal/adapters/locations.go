package adapters

import (
	"cmp"
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/manifest"
)

// LocationKind says what a runtime reads from a location.
type LocationKind string

const (
	LocationSkills       LocationKind = "skills"
	LocationAgents       LocationKind = "agents"
	LocationHooks        LocationKind = "hooks"
	LocationInstructions LocationKind = "instructions"
	LocationSettings     LocationKind = "settings"
	// LocationHookRegistration is a hook registration file of its own; a
	// runtime that registers hooks in its settings file has none.
	LocationHookRegistration LocationKind = "hook-registration"
	// LocationCommands has no component type: every one is Unsupported.
	LocationCommands LocationKind = "commands"
)

// Location is one known path where a runtime reads configuration. The
// list is closed: an inventory looks at these paths and nothing else in
// a runtime's directory, which also holds credentials, sessions and
// caches.
type Location struct {
	Kind LocationKind
	Path string
	// Entry is the shape of one component directly under Path, when Path
	// is a directory of components: "*/<file>" is a directory that holds
	// <file>, "*<ext>" a single file. Empty means Path is itself a file.
	Entry string
	// Format is the merge format of a settings or registration file
	// (core.FormatJSON or core.FormatTOML), empty for any other location.
	Format string
	// MachineKeys are top-level keys of the file the runtime keeps per
	// machine, which a config may not own.
	MachineKeys []string
	// Translated marks components, or an instruction file, the adapter
	// writes in the runtime's own form from the config's: copying one into
	// a config needs the reverse.
	Translated bool
	// Translate writes a config's agent definition in the runtime's form
	// for the file at path, as install would. Nil unless this is a
	// location of agent definitions that Translated marks.
	Translate func(data []byte, path string) ([]byte, error)
	// Unsupported says why DotCrate cannot manage what is here, empty
	// when it can.
	Unsupported string
}

// Directory reports whether the location holds components rather than
// being one file.
func (l Location) Directory() bool { return l.Entry != "" }

// unsupportedFile is a path the runtime reads and DotCrate does not
// manage, with the reason, so an inventory can name it.
type unsupportedFile struct {
	kind         LocationKind
	path, reason string
}

// componentFile is the file that makes a directory a component.
var componentFile = map[components.Type]string{
	components.Skill: "SKILL.md",
	components.Hook:  "HOOK.md",
}

var locationKinds = map[components.Type]LocationKind{
	components.Skill: LocationSkills,
	components.Agent: LocationAgents,
	components.Hook:  LocationHooks,
}

// Locations lists the known paths of the runtime under home, in a fixed
// order. It comes from the same destinations the planner uses, so a new
// adapter has an inventory without further code. It reads nothing.
func (r Runtime) Locations(home string) []Location {
	d := r.destinations(home)
	var out []Location
	for _, t := range components.Types {
		root, ok := d.roots[t]
		if !ok {
			continue
		}
		l := Location{Kind: locationKinds[t], Path: root, Entry: "*/" + componentFile[t]}
		if t == components.Agent {
			l.Entry = "*.md"
			if d.agentFile != nil {
				l.Entry = filepath.ToSlash(d.agentFile("*"))
			}
			l.Translated, l.Translate = d.agentRenderer != "", d.agentTranslate
		}
		out = append(out, l)
	}
	if d.instructions != "" {
		out = append(out, Location{Kind: LocationInstructions, Path: d.instructions, Translated: d.instructionsTranslated})
	}
	if d.settings != "" {
		l := Location{Kind: LocationSettings, Path: d.settings, Format: d.settingsFormat, MachineKeys: d.machineKeys}
		if l.Format == "" {
			l.Format = core.FormatJSON
		}
		out = append(out, l)
	}
	if d.hooksFile != "" && d.hooksFile != d.settings {
		out = append(out, Location{Kind: LocationHookRegistration, Path: d.hooksFile, Format: core.FormatJSON})
	}
	for _, u := range d.unsupported {
		out = append(out, Location{Kind: u.kind, Path: u.path, Unsupported: u.reason})
	}
	return out
}

// EntryName returns the component name of a directory entry called base,
// and the file that must exist inside it (empty when the entry is itself
// the file). ok is false when base cannot be a component here.
func (l Location) EntryName(base string) (name, file string, ok bool) {
	if _, file, dir := strings.Cut(l.Entry, "/"); dir {
		return base, file, true
	}
	name, ok = strings.CutSuffix(base, strings.TrimPrefix(l.Entry, "*"))
	return name, "", ok && name != ""
}

// EntryBase is the directory entry that holds the component called name:
// EntryName's reverse.
func (l Location) EntryBase(name string) string {
	dir, _, _ := strings.Cut(l.Entry, "/")
	return strings.Replace(dir, "*", name, 1)
}

// Place is what a destination is to the runtime that reads it. Name is
// the installed name of the component it belongs to, of type Type; both
// are empty for a file of the runtime itself, such as its settings.
// Hooks marks the one where its hooks are registered.
type Place struct {
	Runtime string
	Type    components.Type
	Name    string
	Hooks   bool
}

// PlaceOf returns the place of a destination under home. ok is false for
// a path no runtime reads. It decides by the path alone, so it also
// answers for a file no plan has any more.
func PlaceOf(home, path string) (p Place, ok bool) {
	for _, rt := range Runtimes() {
		for _, l := range rt.Locations(home) {
			if l.Unsupported != "" {
				continue
			}
			if !l.Directory() {
				if path == l.Path {
					d := rt.destinations(home)
					return Place{Runtime: rt.Name, Hooks: rt.Supports(components.Hook) && path == cmp.Or(d.hooksFile, d.settings)}, true
				}
				continue
			}
			rel, inside := strings.CutPrefix(path, l.Path+string(filepath.Separator))
			if !inside {
				continue
			}
			base, _, nested := strings.Cut(rel, string(filepath.Separator))
			name, file, shaped := l.EntryName(base)
			if !shaped || nested != (file != "") { // no component has this shape here
				continue
			}
			return Place{Runtime: rt.Name, Type: typeOfKind(l.Kind), Name: name}, true
		}
	}
	return Place{}, false
}

// AwaitsKeys reports whether a hook that a fetch can still bring has a key for
// the settings file at path, by the lists that plan.Config.Before leaves. Without
// that hook install gives up a file that nobody can read. With it, it refuses.
func AwaitsKeys(runtimes map[string]manifest.Runtime, home, path string) bool {
	at, _ := PlaceOf(home, path)
	hooks, _ := runtimes[at.Runtime].List(components.Hook.Dir())
	return at.Hooks && hooks.AwaitsAny()
}

func typeOfKind(kind LocationKind) components.Type {
	for t, k := range locationKinds {
		if k == kind {
			return t
		}
	}
	return ""
}

// CommonSkills is the skills directory that belongs to no one runtime:
// Codex, OpenCode and Pi read it beside their own, and other installers
// keep their copies there. DotCrate installs nothing into it, so it is no
// runtime's Location.
func CommonSkills(home string) Location {
	return Location{Kind: LocationSkills, Path: filepath.Join(home, ".agents", "skills"), Entry: "*/" + componentFile[components.Skill]}
}

// ConfigLocation is where a config keeps its own components of type t,
// in the form every import ends in.
func ConfigLocation(repoRoot string, t components.Type) Location {
	l := Location{Kind: locationKinds[t], Path: filepath.Join(repoRoot, t.Dir()), Entry: "*.md"}
	if file, dir := componentFile[t]; dir {
		l.Entry = "*/" + file
	}
	return l
}

// LostKeys compares an agent definition a runtime holds with the one
// install would write over it. lost names the keys that would be gone and
// changed those with another value ("the text" for what follows Markdown
// frontmatter), both sorted. It returns names and never a value. toml
// says which of the two forms both have.
func LostKeys(installed, written []byte, isTOML bool) (lost, changed []string, err error) {
	read := func(data []byte) (map[string]any, error) {
		doc := map[string]any{}
		if isTOML {
			if err := toml.Unmarshal(data, &doc); err != nil {
				return nil, errors.New("it is not valid TOML")
			}
			return doc, nil
		}
		head, _, body, err := splitFrontmatter(string(data))
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal([]byte(head), &doc); err != nil {
			return nil, errors.New("its frontmatter is not valid YAML")
		}
		if doc == nil {
			doc = map[string]any{}
		}
		doc["the text"] = body
		return doc, nil
	}
	have, err := read(installed)
	if err != nil {
		return nil, nil, err
	}
	want, err := read(written)
	if err != nil {
		return nil, nil, err
	}
	for _, k := range slices.Sorted(maps.Keys(have)) {
		switch v, ok := want[k]; {
		case !ok:
			lost = append(lost, k)
		case !reflect.DeepEqual(v, have[k]):
			changed = append(changed, k)
		}
	}
	return lost, changed, nil
}
