// Package manifest reads DotCrate's declared configuration: install.yml
// (what goes into which runtime, under what name) and the vendir-native
// sources.yml / dotcrate.lock (what comes from where, at which ref).
package manifest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// IncludeList is a runtime's selection of one component type: the
// explicit "all" wildcard, optionally minus the post-override installed
// names in Exclude, or a literal list of installed names. The zero value
// (key absent) selects nothing. components.Select applies it.
//
// Preset is set when install.yml writes preset:<name> in place of the
// list. Parsing fills All, Names and Exclude from that preset, so only
// the manifest writer and explanations look at the name (ADR 0022).
type IncludeList struct {
	All     bool
	Names   []string
	Exclude []string
	Preset  string
	// Awaits are the names that a source can have which is still to be fetched, or
	// with AwaitsAll the only names that do not wait for it: the list leaves them
	// out, or a component that is here has them. Only plan.Config.Before sets them.
	Awaits    []string
	AwaitsAll bool
}

// Awaited reports whether the list selects a component name of a source that is
// still to be fetched.
func (l IncludeList) Awaited(name string) bool { return l.AwaitsAll != slices.Contains(l.Awaits, name) }

// AwaitsAny reports whether the list can select anything of such a source.
func (l IncludeList) AwaitsAny() bool { return l.AwaitsAll || len(l.Awaits) > 0 }

// Selected reports whether the list asks for the type at all: an empty
// literal list or an absent key does not.
func (l IncludeList) Selected() bool { return l.All || len(l.Names) > 0 || len(l.Exclude) > 0 }

// Clone returns a deep copy of l.
func (l IncludeList) Clone() IncludeList {
	l.Names, l.Exclude, l.Awaits = slices.Clone(l.Names), slices.Clone(l.Exclude), slices.Clone(l.Awaits)
	return l
}

// UnmarshalYAML accepts the scalar "all", a reference preset:<name>
// (which ParseInstall resolves), a sequence of names, or the mapping {all: true, exclude: [names]}. The mapping requires all: true
// so a literal list can never carry an exclude.
func (l *IncludeList) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		if value.Value == "all" {
			l.All = true
			return nil
		}
		if name, ok := strings.CutPrefix(value.Value, presetPrefix); ok {
			if name == "" {
				return errors.New("preset: names no preset; write preset:<name>")
			}
			l.Preset = name
			return nil
		}
		return fmt.Errorf("include list scalar must be %q or preset:<name>, got %q", "all", value.Value)
	case yaml.SequenceNode:
		return value.Decode(&l.Names)
	case yaml.MappingNode:
		var m struct {
			All     bool     `yaml:"all"`
			Exclude []string `yaml:"exclude"`
		}
		for i := 0; i < len(value.Content); i += 2 {
			k := value.Content[i].Value
			if k == "preset" {
				return errors.New("a preset stands alone: write preset:<name>, without a space or an exclude")
			}
			if k != "all" && k != "exclude" {
				return fmt.Errorf("include list mapping: unknown key %q (want all, exclude)", k)
			}
		}
		if err := value.Decode(&m); err != nil {
			return fmt.Errorf("include list mapping: %w", err)
		}
		if !m.All {
			return errors.New("include list mapping must set all: true; list names instead of excluding from nothing")
		}
		l.All, l.Exclude = true, m.Exclude
		return nil
	default:
		return errors.New("include list must be \"all\", preset:<name>, a sequence of names, or {all: true, exclude: [...]}")
	}
}

// Runtime is one runtime's include lists, one per component type, and
// optionally Settings, a config-relative fragment holding the keys of
// the runtime's settings file the config owns, and Instructions, the
// config-relative files composed, in order, into the runtime's
// instruction file.
type Runtime struct {
	Skills       IncludeList `yaml:"skills"`
	Agents       IncludeList `yaml:"agents"`
	Hooks        IncludeList `yaml:"hooks"`
	Settings     string      `yaml:"settings"`
	Instructions FileList    `yaml:"instructions"`
}

// FileList is one config-relative path or a sequence of them, in the
// order they compose.
type FileList []string

// UnmarshalYAML accepts a scalar (one file) or a sequence of non-empty
// paths.
func (f *FileList) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		if value.Value == "" {
			*f = nil
			return nil
		}
		*f = FileList{value.Value}
		return nil
	case yaml.SequenceNode:
		var paths []string
		if err := value.Decode(&paths); err != nil {
			return fmt.Errorf("file list: %w", err)
		}
		for _, p := range paths {
			if p == "" {
				return errors.New("file list holds an empty path")
			}
		}
		*f = paths
		return nil
	}
	return errors.New("want a file path or a sequence of file paths")
}

// Clone returns a deep copy of r.
func (r Runtime) Clone() Runtime {
	out := r
	out.Instructions = slices.Clone(r.Instructions)
	for _, key := range listKeys {
		l, _ := r.List(key)
		out.SetList(key, l.Clone())
	}
	return out
}

// listKeys are the include list keys of a runtime, in written order.
var listKeys = []string{"skills", "agents", "hooks"}

// List returns the include list under key, a component type's
// install.yml key ("skills", "agents", "hooks"); ok is false for any
// other key.
func (r Runtime) List(key string) (l IncludeList, ok bool) {
	switch key {
	case "skills":
		return r.Skills, true
	case "agents":
		return r.Agents, true
	case "hooks":
		return r.Hooks, true
	}
	return IncludeList{}, false
}

// SetList replaces the include list under key, reporting false (and
// changing nothing) for a key List does not know.
func (r *Runtime) SetList(key string, l IncludeList) bool {
	switch key {
	case "skills":
		r.Skills = l
	case "agents":
		r.Agents = l
	case "hooks":
		r.Hooks = l
	default:
		return false
	}
	return true
}

// Install is install.yml. Overrides map "origin/name" (origin is "own"
// or a sources.yml source name) to the installed name; renames are
// declared here, never ad-hoc.
//
// Presets are named skill lists. A runtime list that refers to one holds
// a copy of it: change a preset through SetPreset, which updates both.
type Install struct {
	Runtimes  map[string]Runtime `yaml:"runtimes"`
	Overrides map[string]string  `yaml:"overrides"`
	Presets   Presets            `yaml:"presets"`
	// Awaits are the overrides of the sources that are still to be fetched. Only
	// plan.Config.Before sets them.
	Awaits map[string]string `yaml:"-"`
}

// LoadInstall reads install.yml; a missing file is an empty manifest.
func LoadInstall(repoRoot string) (Install, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, "install.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		return Install{}, nil
	}
	if err != nil {
		return Install{}, err
	}
	return ParseInstall(data)
}

// ParseInstall parses install.yml bytes.
func ParseInstall(data []byte) (Install, error) {
	var in Install
	if err := yaml.Unmarshal(data, &in); err != nil {
		return Install{}, fmt.Errorf("install.yml: %w", err)
	}
	if err := in.resolvePresets(); err != nil {
		return Install{}, fmt.Errorf("install.yml: %w", err)
	}
	return in, nil
}

// vendirFile is the shape shared by sources.yml (vendir Config) and
// dotcrate.lock (vendir LockConfig), reduced to what the gates need.
type vendirFile struct {
	Directories []struct {
		Path     string `yaml:"path"`
		Contents []struct {
			Path string `yaml:"path"`
			Git  *struct {
				SHA string `yaml:"sha"`
			} `yaml:"git"`
		} `yaml:"contents"`
	} `yaml:"directories"`
}

// asLocked is a path of sources.yml as vendir writes it into the lock, so that
// one name finds both. The file keeps its own spelling.
func asLocked(p string) string {
	if p == "" { // vendir refuses that, and Clean makes it a dot
		return p
	}
	return path.Clean(p)
}

// isUpstream reports whether dir, the path of a directory in sources.yml or in
// the lock, is the one with the sources.
func isUpstream(dir string) bool { return asLocked(dir) == "upstream" }

func sourceNames(repoRoot, file string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v vendirFile
	if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	var out []string
	for _, d := range v.Directories {
		if !isUpstream(d.Path) {
			continue
		}
		for _, c := range d.Contents {
			// A nested content path (e.g. "<source>/skills", used with
			// vendir newRootPath to re-root deep upstream layouts) still
			// belongs to the top-level source dir: its first segment.
			at := c.Path
			if file != "sources.yml" {
				at = portablePath(at)
			}
			if name, _, _ := strings.Cut(asLocked(at), "/"); !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

// LoadSourceNames returns the source names sources.yml declares under
// the upstream directory, each one once; a missing file declares nothing.
func LoadSourceNames(repoRoot string) ([]string, error) {
	return sourceNames(repoRoot, "sources.yml")
}

// LoadLockNames returns the source names dotcrate.lock pins; a missing
// file pins nothing.
func LoadLockNames(repoRoot string) ([]string, error) {
	return sourceNames(repoRoot, LockName)
}

// LoadLockPins returns the commit each dotcrate.lock content path pins,
// keyed by that path with slashes, also when v0.1.0 wrote the lock on
// Windows, with backslashes; a missing file pins nothing.
func LoadLockPins(repoRoot string) (map[string]string, error) {
	data, err := os.ReadFile(LockPath(repoRoot))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pins := map[string]string{}
	if err := parseLockPins(data, pins); err != nil {
		return nil, err
	}
	return pins, nil
}

// MarkUnpinned sets Unpinned of each source that dotcrate.lock lacks.
func MarkUnpinned(repoRoot string, sources []Source) error {
	data, err := os.ReadFile(LockPath(repoRoot))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	locked, err := LockEntries(data)
	if err != nil {
		return err
	}
	for i, s := range sources {
		sources[i].Unpinned = !locked["upstream/"+s.ContentPath]
	}
	return nil
}

// LockEntries are the paths that a lock file has an entry for, as directory/content
// path. That is more than its pins: what is no git repository has no commit.
func LockEntries(data []byte) (map[string]bool, error) {
	var v vendirFile
	if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", LockName, err)
	}
	out := map[string]bool{}
	for _, d := range v.Directories {
		for _, c := range d.Contents {
			out[portablePath(d.Path+"/"+c.Path)] = true
		}
	}
	return out, nil
}

// parseLockPins adds each content path dotcrate.lock pins to pins,
// keyed directory/content path.
func parseLockPins(data []byte, pins map[string]string) error {
	var v vendirFile
	if err := yaml.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("%s: %w", LockName, err)
	}
	for _, d := range v.Directories {
		for _, c := range d.Contents {
			if c.Git != nil {
				pins[portablePath(d.Path+"/"+c.Path)] = c.Git.SHA
			}
		}
	}
	return nil
}
