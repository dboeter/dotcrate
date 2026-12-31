// Package adapters holds one planner per runtime plus the documented
// shared plan. Adapters own their runtime's paths and component
// selection; they plan and never mutate.
package adapters

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

func init() {
	core.RegisterRenderer("skill-name", renderSkillName)
	core.RegisterRenderer("agent-name", renderAgentName)
}

// Runtime is a runtime install.yml can target. Marker is a path under
// HOME whose presence shows the runtime is installed on this machine.
// Types are the component types its adapter has a destination for.
type Runtime struct {
	Name   string
	Marker string
	Types  []components.Type

	destinations func(home string) destinations
}

// Installed reports whether the runtime's marker exists under home.
func (r Runtime) Installed(home string) bool {
	_, err := os.Stat(filepath.Join(home, r.Marker))
	return err == nil
}

// plan's planner registry can't list runtimes: it also holds the shared
// plan and any test-only planners.
var runtimes []Runtime

// registerRuntime registers a runtime's planner. Its component types are
// the ones dests has a root for.
func registerRuntime(name, marker string, dests func(home string) destinations, fn plan.PlannerFunc) {
	plan.RegisterPlanner(name, fn)
	var types []components.Type
	roots := dests("").roots
	for _, t := range components.Types {
		if _, ok := roots[t]; ok {
			types = append(types, t)
		}
	}
	runtimes = append(runtimes, Runtime{Name: name, Marker: marker, Types: types, destinations: dests})
}

// Supports reports whether the runtime's adapter places components of t.
func (r Runtime) Supports(t components.Type) bool { return slices.Contains(r.Types, t) }

// Runtimes returns every registered runtime, sorted by name.
func Runtimes() []Runtime {
	return slices.SortedFunc(slices.Values(runtimes), func(a, b Runtime) int {
		return strings.Compare(a.Name, b.Name)
	})
}

// includeList is the runtime's install.yml list for component type t.
func includeList(rt manifest.Runtime, t components.Type) manifest.IncludeList {
	l, ok := rt.List(t.Dir())
	if !ok {
		panic("no install.yml key for component type " + string(t))
	}
	return l
}

// destinations are where a runtime's adapter places things under home.
// roots maps each component type the runtime supports to its directory;
// selecting any other type fails the plan. settings is the JSON settings
// file dotcrate can merge into and instructions the runtime's instruction
// file; empty means the runtime has none, and naming a file for it fails.
type destinations struct {
	roots    map[components.Type]string
	settings string
	// settingsFormat is the settings file's merge format; empty means JSON.
	settingsFormat string
	// machineKeys are top-level settings keys the runtime writes per
	// machine (trust, approvals, bookkeeping); a fragment owning one
	// fails the plan.
	machineKeys  []string
	instructions string
	hooks        *hookFormat // the runtime's hook format, when roots has hooks
	hooksFile    string      // the JSON file the hook registration merges into; empty means settings
	// instructionsRenderer renders the instruction file; empty means identity.
	instructionsRenderer string
	// instructionsTranslated: that renderer can change the text, not only
	// check it.
	instructionsTranslated bool
	// instructionsSupersede: the runtime loads every file beside the
	// instruction file too, so one an earlier install placed under another
	// name must not stay (plan.Record.Supersedes).
	instructionsSupersede bool
	// agentFile is an agent definition's path under roots[Agent] for its
	// installed name, and agentRenderer the renderer that translates it;
	// empty means <installed>.md, by identity unless an override renamed it.
	agentFile     func(installed string) string
	agentRenderer string
	// agentTranslate is what agentRenderer does, on bytes.
	agentTranslate agentTranslator
	// unsupported are paths the runtime reads and dotcrate does not manage;
	// no plan touches them, the inventory names them (locations.go).
	unsupported []unsupportedFile
}

// planTypes returns one render record per file of every component the
// runtime's include lists select, type by type in components.Types
// order. Skills place every file under roots[Skill]/<installed>/ by
// identity, except the SKILL.md of a skill an override renamed; an agent
// definition places its one file as roots[Agent]/<installed>.md, by
// identity unless an override renamed it, or where agentFile says through
// agentRenderer. The runtime's instructions file follows as one render
// record, by identity unless instructionsRenderer names another. Its settings fragment becomes one
// merge record, and the hook registration a second, last, so every hook
// file is placed before any write to the settings file.
func planTypes(cfg plan.Config, owner string, d destinations) ([]plan.Record, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	rt, ok := inst.Runtimes[owner]
	if !ok {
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
	var records []plan.Record
	for _, t := range components.Types {
		list := includeList(rt, t)
		if !list.Selected() && len(list.Awaits) == 0 {
			continue
		}
		root, ok := d.roots[t]
		if !ok {
			return nil, fmt.Errorf("install.yml selects %s for runtime %s, which has no destination for %ss; remove its %s entry",
				t.Dir(), owner, t, t.Dir())
		}
		selected, err := components.Select(resolved, t, list)
		if err != nil {
			return nil, err
		}
		var typed []plan.Record
		for _, c := range selected {
			r, err := componentRecords(cfg, c, owner, root, d)
			if err != nil {
				return nil, err
			}
			typed = append(typed, r...)
		}
		if len(list.Names) > 0 && len(typed) == 0 {
			return nil, fmt.Errorf("%s: non-empty include list produced zero records", t.Dir())
		}
		records = append(records, typed...)
	}
	if len(rt.Instructions) > 0 {
		r, err := instructionsRecord(cfg, owner, rt.Instructions, d)
		if err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if rt.Settings != "" {
		src, err := configFile(cfg, owner, "settings", rt.Settings, d.settings != "", "settings file")
		if err != nil {
			return nil, err
		}
		r := plan.Record{
			Kind:        plan.KindMerge,
			Owner:       owner,
			Source:      src,
			Destination: d.settings,
			Argument:    core.FormatJSON,
		}
		if d.settingsFormat != "" {
			r.Argument = d.settingsFormat
		}
		if err := checkMachineKeys(cfg, r, d.machineKeys); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if d.hooks != nil {
		frag, err := hookFragment(cfg, *d.hooks, d.roots[components.Hook])
		if err != nil {
			return nil, textfmt.OneLine(err)
		}
		if frag != nil {
			dest := d.hooksFile
			if dest == "" {
				dest = d.settings
			}
			// source is the config: the renderer reads its hook components
			records = append(records, plan.Record{
				Kind:        plan.KindMerge,
				Owner:       owner,
				Source:      cfg.RepoRoot,
				Destination: dest,
				Argument:    core.FormatJSON,
				Renderer:    d.hooks.renderer,
			})
		}
	}
	return records, nil
}

// instructionsRecord is the render record of a runtime's instruction
// file. One source file keeps the plain record: its path is the source,
// rendered by identity or the runtime's instructions renderer. Several
// compose, in the listed order, through the runtime's composing renderer
// (registerInstructions), whose source is the config. Every file must be
// a regular file in the config and not vendored; a typo fails here,
// before any mutation.
func instructionsRecord(cfg plan.Config, owner string, files []string, d destinations) (plan.Record, error) {
	var srcs []string
	for _, rel := range files {
		src, err := configFile(cfg, owner, "instructions", rel, d.instructions != "", "instruction file")
		if err != nil {
			return plan.Record{}, err
		}
		if fi, err := os.Stat(src); err != nil || !fi.Mode().IsRegular() {
			return plan.Record{}, fmt.Errorf("instructions %q for runtime %s is not a file in the config", rel, owner)
		}
		if slices.Contains(srcs, src) {
			return plan.Record{}, fmt.Errorf("instructions for runtime %s list %q twice", owner, rel)
		}
		srcs = append(srcs, src)
	}
	r := plan.Record{
		Kind:        plan.KindRender,
		Owner:       owner,
		Source:      srcs[0],
		Destination: d.instructions,
		Argument:    core.PolicyManaged,
		Renderer:    "identity",
		Supersedes:  d.instructionsSupersede,
	}
	if d.instructionsRenderer != "" {
		r.Renderer = d.instructionsRenderer
	}
	if len(srcs) > 1 {
		r.Source, r.Renderer = cfg.RepoRoot, composedRenderer(owner)
	}
	if r.Renderer != "identity" {
		if err := checkRender(cfg, r); err != nil {
			return plan.Record{}, err
		}
	}
	return r, nil
}

// composedRenderer names the renderer that composes owner's instruction
// files.
func composedRenderer(owner string) string { return owner + "-instructions" }

// registerInstructions registers the renderer that composes runtime's
// instruction files from its install.yml list, in order: each file's
// bytes, ended by a newline, with one blank line between files; an
// empty file adds nothing. post,
// when set, finishes the composed text as the runtime's single-file
// renderer would (agy's rule frontmatter and limit).
func registerInstructions(runtime string, post func([]byte) ([]byte, error)) {
	core.RegisterRenderer(composedRenderer(runtime), func(cfg plan.Config, _, _ string) ([]byte, error) {
		inst, err := cfg.LoadInstall()
		if err != nil {
			return nil, err
		}
		files := inst.Runtimes[runtime].Instructions
		if len(files) < 2 {
			return nil, fmt.Errorf("install.yml lists fewer than two instruction files for runtime %s", runtime)
		}
		var out []byte
		for _, rel := range files {
			src, err := configFile(cfg, runtime, "instructions", rel, true, "instruction file")
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(src)
			if err != nil {
				return nil, err
			}
			if len(data) == 0 {
				continue // an empty file adds no text and no blank line
			}
			if len(out) > 0 {
				out = append(out, '\n')
			}
			out = append(out, data...)
			if len(data) > 0 && data[len(data)-1] != '\n' {
				out = append(out, '\n')
			}
		}
		if post != nil {
			return post(out)
		}
		return out, nil
	})
}

// checkMachineKeys refuses a settings fragment that owns a key the
// runtime keeps per machine: sharing it would overwrite another
// machine's trust or approvals. A fragment that does not parse is left
// to core's validation, which names the problem.
func checkMachineKeys(cfg plan.Config, r plan.Record, machine []string) error {
	if len(machine) == 0 {
		return nil
	}
	paths, err := core.OwnedPaths(cfg, r)
	if err != nil {
		return nil
	}
	for _, p := range paths {
		top := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 2)[0]
		if slices.Contains(machine, top) {
			return fmt.Errorf("settings %s for runtime %s owns %s, but %s holds what %s writes per machine; remove it from the fragment",
				r.Source, r.Owner, p, top, r.Owner)
		}
	}
	return nil
}

// configFile resolves a runtime's install.yml file key (settings,
// instructions) to an absolute source path. It fails when the runtime
// has no destination for it (hasDest false: a planner error) or the path
// leaves the config.
func configFile(cfg plan.Config, owner, key, rel string, hasDest bool, what string) (string, error) {
	if !hasDest {
		return "", fmt.Errorf("install.yml sets %s for runtime %s, which has no %s; remove its %s entry", key, owner, what, key)
	}
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", fmt.Errorf("%s %q for runtime %s must be a relative path inside the config", key, rel, owner)
	}
	src := filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel))
	if vendoredFile(cfg.RepoRoot, src) {
		return "", fmt.Errorf("%s %q for runtime %s is a vendored file under upstream/: dotcrate review approves whole components, not single files, so nothing approves it; copy it into the config, read it, and point %s at the copy",
			key, rel, owner, key)
	}
	return src, nil
}

// vendoredFile reports whether src lies under the config's upstream/,
// as written or once symlinks resolve. A settings or instructions file
// there would reach a runtime without the approval gate (ADR 0012).
// Directories compare by identity, not by name, so a case-insensitive
// file system cannot hide upstream/ behind another spelling.
func vendoredFile(repoRoot, src string) bool {
	up := filepath.Join(repoRoot, "upstream")
	if inside(up, src) {
		return true
	}
	upInfo, err := os.Stat(up)
	if err != nil {
		return false // no upstream/: nothing is vendored
	}
	paths := []string{src, resolveLinks(src)}
	if real, err := filepath.EvalSymlinks(src); err == nil {
		paths = append(paths, real)
	}
	for _, p := range paths {
		if inside(up, p) {
			return true
		}
		for dir := filepath.Dir(p); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if fi, err := os.Stat(dir); err == nil && os.SameFile(fi, upInfo) {
				return true
			}
		}
	}
	return false
}

// resolveLinks follows every link along p, one component at a time,
// with os.Readlink. Unlike filepath.EvalSymlinks it also follows a
// Windows junction, so a junction to a directory below upstream/
// cannot hide a vendored file. A missing component ends the walk.
func resolveLinks(p string) string {
	vol := filepath.VolumeName(p)
	rest := strings.Split(filepath.ToSlash(p[len(vol):]), "/")
	cur := vol + string(filepath.Separator)
	for hops := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if name == "" || name == "." {
			continue
		}
		next := filepath.Join(cur, name)
		t, err := os.Readlink(next)
		if err != nil || t == "" || hops >= 40 {
			cur = next // not a link, missing, or a link loop
			continue
		}
		hops++
		tv := filepath.VolumeName(t)
		switch {
		case filepath.IsAbs(t):
		case tv != "" || os.IsPathSeparator(t[0]):
			// Windows: root-relative (\x) starts at cur's drive root;
			// drive-relative (C:x) is taken from C:'s root, the strict
			// reading for this check
			if tv == "" {
				tv = filepath.VolumeName(cur)
				t = tv + t
			}
		default:
			t = filepath.Join(cur, t)
			tv = filepath.VolumeName(t)
		}
		rest = append(strings.Split(filepath.ToSlash(t[len(tv):]), "/"), rest...)
		cur = tv + string(filepath.Separator)
	}
	return cur
}

func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && filepath.IsLocal(rel)
}

func componentRecords(cfg plan.Config, c components.Component, owner, root string, d destinations) ([]plan.Record, error) {
	from := plan.Attribution{Type: c.Type.Dir(), Origin: c.Origin, Component: c.Name, Installed: c.Installed}
	if c.Type == components.Agent {
		r := plan.Record{
			Kind:        plan.KindRender,
			Owner:       owner,
			Source:      c.Path,
			Destination: filepath.Join(root, c.Installed+".md"),
			Argument:    core.PolicyManaged,
			Renderer:    "identity",
			From:        from,
		}
		switch {
		case d.agentRenderer != "":
			r.Destination = filepath.Join(root, d.agentFile(c.Installed))
			r.Renderer = d.agentRenderer
			if err := checkRender(cfg, r); err != nil {
				return nil, err
			}
		case c.Installed != c.Name:
			r.Renderer = "agent-name"
		}
		return []plan.Record{r}, nil
	}
	// a skill or a hook: the whole directory
	files, err := skillFiles(c.Path)
	if err != nil {
		return nil, err
	}
	var records []plan.Record
	for _, rel := range files {
		renderer := "identity"
		if c.Type == components.Skill && rel == "SKILL.md" && c.Installed != c.Name {
			renderer = "skill-name"
		}
		records = append(records, plan.Record{
			Kind:        plan.KindRender,
			Owner:       owner,
			Source:      filepath.Join(c.Path, rel),
			Destination: filepath.Join(root, c.Installed, rel),
			Argument:    core.PolicyManaged,
			Renderer:    renderer,
			From:        from,
		})
	}
	return records, nil
}

// checkRender runs a record's renderer at plan time and discards the
// bytes, so a translation or limit that fails does so before mutation.
// Renderers have no side effects.
func checkRender(cfg plan.Config, r plan.Record) error {
	if _, err := core.Render(cfg, r); err != nil {
		return textfmt.OneLine(fmt.Errorf("%s for runtime %s: %w", r.Source, r.Owner, err))
	}
	return nil
}

// skillFiles lists a skill's regular files relative to dir, in WalkDir's
// deterministic lexical order. Non-regular entries are not planned; the
// junk gate reports them.
func skillFiles(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Type().IsRegular() {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			out = append(out, rel)
		}
		return nil
	})
	return out, err
}

// renderSkillName renders a renamed skill's SKILL.md with its frontmatter
// name set to the installed name (the destination's directory), so the
// runtime does not see two skills under the shipped name.
func renderSkillName(_ plan.Config, source, destination string) ([]byte, error) {
	return renderFrontmatterName(source, filepath.Base(filepath.Dir(destination)))
}

// renderAgentName renders a renamed agent definition with its frontmatter
// name set to the installed name: the destination's file stem, since an
// agent definition has no directory of its own.
func renderAgentName(_ plan.Config, source, destination string) ([]byte, error) {
	return renderFrontmatterName(source, strings.TrimSuffix(filepath.Base(destination), ".md"))
}

// renderFrontmatterName rewrites the frontmatter name line of source to
// name. Only that line changes; every other byte, line endings included,
// passes through.
func renderFrontmatterName(source, name string) ([]byte, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	out, err := SetFrontmatterName(data, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return out, nil
}

// SetFrontmatterName returns data with its frontmatter name line set to
// name, every other byte unchanged. The renamed-component renderers use
// it, and the facade's adopt uses it to undo their rename.
func SetFrontmatterName(data []byte, name string) ([]byte, error) {
	lines := strings.SplitAfter(string(data), "\n")
	if strings.TrimRight(lines[0], "\r\n") != "---" {
		return nil, errors.New("no frontmatter")
	}
	for i := 1; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r\n")
		if line == "---" {
			break
		}
		if strings.HasPrefix(line, "name:") {
			lines[i] = "name: " + name + lines[i][len(line):]
			return []byte(strings.Join(lines, "")), nil
		}
	}
	return nil, errors.New("frontmatter has no name")
}
