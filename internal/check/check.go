// Package check runs DotCrate's read-only gates: it fails loud and
// mutates nothing. Injection heuristics, static analysis, and oversized
// files warn; every other finding errors. Human diff review of upstream/ remains the
// actual security gate above all of these.
package check

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/vet"
)

// Finding levels: errors fail `dotcrate check`, warnings are reported only.
const (
	LevelError   = "error"
	LevelWarning = "warning"
)

// Gate names, as they appear in findings.
const (
	GateStructural = "structural"
	GateJunk       = "junk"
	GateCollision  = "collision"
	GateOverride   = "override"
	GateStatic     = "static"
	GateInjection  = "injection"
	GateLock       = "lock"
	GatePlan       = "plan"
	GateVetted     = "vetted"
)

// Finding is one machine-readable gate result.
type Finding struct {
	Gate    string // one of the Gate constants
	Level   string // LevelError or LevelWarning
	Path    string
	Message string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s|%s|%s|%s", f.Level, f.Gate, f.Path, f.Message)
}

func errorf(gate, path, format string, args ...any) Finding {
	return Finding{Gate: gate, Level: LevelError, Path: path, Message: fmt.Sprintf(format, args...)}
}

func warnf(gate, path, format string, args ...any) Finding {
	return Finding{Gate: gate, Level: LevelWarning, Path: path, Message: fmt.Sprintf(format, args...)}
}

// Run executes every gate over own and vendored components plus the
// composed plan: Content, then Config. The returned error is
// operational (unreadable repo), never a gate verdict.
func Run(cfg plan.Config, home string) ([]Finding, error) {
	content, err := Content(cfg.RepoRoot)
	if err != nil {
		return nil, err
	}
	config, err := Config(cfg, home)
	if err != nil {
		return nil, err
	}
	return append(content, config...), nil
}

// ForInstall runs the gates install runs: Config, then the content
// gates over each component install.yml selects for some runtime. A
// component nothing selects never installs, so its findings stay in
// Run (dotcrate check) and block no install.
func ForInstall(cfg plan.Config, home string) ([]Finding, error) {
	findings, err := Config(cfg, home)
	if err != nil {
		return nil, err
	}
	selected, err := vet.Selected(cfg)
	if err != nil {
		if slices.ContainsFunc(findings, func(f Finding) bool { return f.Level == LevelError }) {
			return findings, nil // the config gates already say why selection fails
		}
		return nil, err
	}
	discovered, err := cfg.Discover()
	if err != nil {
		return nil, err
	}
	agentFiles := agentPaths(discovered)
	var content []Finding
	for _, c := range selected {
		f, err := componentFindings(c, agentFiles)
		if err != nil {
			return nil, err
		}
		content = append(content, f...)
	}
	return append(content, findings...), nil
}

// Content runs the gates that read component files (junk, structural,
// static flags, injection). They depend only on the files under
// repoRoot, never on install.yml, so an interface staging manifest edits
// can reuse their findings until the files change.
func Content(repoRoot string) ([]Finding, error) {
	discovered, err := components.Discover(repoRoot)
	if err != nil {
		return nil, err
	}
	agentFiles := agentPaths(discovered)
	var findings []Finding
	for _, c := range discovered {
		f, err := componentFindings(c, agentFiles)
		if err != nil {
			return nil, err
		}
		findings = append(findings, f...)
	}
	return findings, nil
}

func componentFindings(c components.Component, agentFiles map[string]bool) ([]Finding, error) {
	files, findings, err := collectFiles(c)
	if err != nil {
		return nil, err
	}
	f, err := structural(c, files, agentFiles)
	if err != nil {
		return nil, err
	}
	findings = append(findings, f...)
	findings = append(findings, staticFlags(files)...)
	f, err = injection(files)
	if err != nil {
		return nil, err
	}
	return append(findings, f...), nil
}

// Component runs the content gates (junk, structural, static flags,
// injection) on one component, as Content does for every one; dotcrate review
// shows them beside the component's diff.
func Component(cfg plan.Config, c components.Component) ([]Finding, error) {
	discovered, err := cfg.Discover()
	if err != nil {
		return nil, err
	}
	return componentFindings(c, agentPaths(discovered))
}

// agentPaths are the paths an agent definition's relative links may lead
// to. Own definitions share one directory once they are in the config, so
// one that is only planned there (plan.Config.Added) counts in every own
// definition's directory, and they in its.
func agentPaths(discovered []components.Component) map[string]bool {
	out := map[string]bool{}
	dirs := map[string]bool{}
	for _, c := range discovered {
		if c.Type == components.Agent {
			out[c.Path] = true
			if c.Origin == components.OriginOwn {
				dirs[filepath.Dir(c.Path)] = true
			}
		}
	}
	for _, c := range discovered {
		if c.Type == components.Agent && c.Origin == components.OriginOwn {
			for dir := range dirs {
				out[filepath.Join(dir, filepath.Base(c.Path))] = true
			}
		}
	}
	return out
}

// Config runs the gates that read the manifests: collision, no-op
// overrides, lock coherence, and plan validation.
func Config(cfg plan.Config, home string) ([]Finding, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	discovered, err := cfg.Discover()
	if err != nil {
		return nil, err
	}
	findings := collision(discovered, inst.Overrides)
	findings = append(findings, noOpOverrides(inst.Overrides)...)
	findings = append(findings, lockCoherence(cfg.RepoRoot)...)
	findings = append(findings, planValidation(cfg, home)...)
	findings = append(findings, vetted(cfg)...)
	return findings, nil
}

// junk gate: anything bigger is flagged for a human eye. It warns rather
// than blocks: large data files (font indexes, fixtures) are legitimate.
const maxBlobSize = 1 << 20

// collectFiles walks one component (a skill's directory, or an agent
// definition's single file), returning its regular files and the junk
// findings (binaries, node_modules, oversized blobs, non-regular
// entries). A node_modules subtree is reported once and skipped.
func collectFiles(c components.Component) ([]string, []Finding, error) {
	var files []string
	var junk []Finding
	err := filepath.WalkDir(c.Path, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" {
				junk = append(junk, errorf(GateJunk, path, "node_modules directory"))
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			junk = append(junk, errorf(GateJunk, path, "unexpected file type %v", d.Type()))
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		head, herr := readHead(path)
		if herr != nil {
			return herr
		}
		bin := bytes.IndexByte(head, 0) >= 0
		switch {
		case bin && c.Type == components.Hook && isNativeExecutable(head):
			// dotcrate writes no executable bit, so nothing could run it (ADR 0017)
			junk = append(junk, errorf(GateJunk, path, "native executable in a hook component; dotcrate installs files without an executable bit, so a hook runs its scripts through an interpreter named in its command"))
		case info.Size() > maxBlobSize:
			junk = append(junk, warnf(GateJunk, path, "oversized blob (%d bytes)", info.Size()))
		case bin:
			// hooks often ship binaries: review it (dotcrate review shows its size
			// and SHA-256), it does not block
			junk = append(junk, warnf(GateJunk, path, "binary file; review it before you approve the component"))
		}
		files = append(files, path)
		return nil
	})
	return files, junk, err
}

// headSize is how much of a file the binary and executable checks read.
const headSize = 8000

func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, headSize)
	n, rerr := io.ReadFull(f, buf)
	_ = f.Close() // read-only handle
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return nil, rerr
	}
	return buf[:n], nil
}

// nativeMagic are the leading bytes of native executables: ELF, Mach-O
// (32- and 64-bit, both byte orders) and PE (MZ). A Mach-O universal
// binary shares 0xCAFEBABE with a Java class file; isNativeExecutable
// tells them apart.
var nativeMagic = [][]byte{
	{0x7f, 'E', 'L', 'F'},
	{0xfe, 0xed, 0xfa, 0xce}, {0xce, 0xfa, 0xed, 0xfe},
	{0xfe, 0xed, 0xfa, 0xcf}, {0xcf, 0xfa, 0xed, 0xfe},
	{'M', 'Z'},
}

// isNativeExecutable reports whether a binary file's head is a native
// executable. 0xCAFEBABE counts only when the next four bytes, read as
// a big-endian count, are below 45: a universal binary's architecture
// count is small, a Java class file's version is 45 or more, and Java
// runs through its interpreter.
func isNativeExecutable(head []byte) bool {
	for _, m := range nativeMagic {
		if bytes.HasPrefix(head, m) {
			return true
		}
	}
	// 0xCAFEBABF is the 64-bit universal header, which Java does not share
	if bytes.HasPrefix(head, []byte{0xca, 0xfe, 0xba, 0xbf}) {
		return true
	}
	if len(head) >= 8 && bytes.HasPrefix(head, []byte{0xca, 0xfe, 0xba, 0xbe}) {
		return binary.BigEndian.Uint32(head[4:8]) < 45
	}
	return false
}

var linkRe = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)

// structural gate: a skill has SKILL.md, a hook HOOK.md, and an agent
// definition is itself the frontmatter file; that file's frontmatter
// parses with name and description (a hook's with description only; an
// agent definition's name equal to its file stem),
// and no markdown file has a broken relative link. A skill installs its
// whole directory, so a link resolves to any file in it; an agent
// definition installs alone, so a link resolves only to another
// discovered agent definition (agentFiles).
func structural(c components.Component, files []string, agentFiles map[string]bool) ([]Finding, error) {
	main, root := c.Path, filepath.Dir(c.Path)
	resolves := func(target string) bool { return agentFiles[target] }
	keys := []string{"name", "description"}
	if c.Type == components.Skill || c.Type == components.Hook {
		file := "SKILL.md"
		if c.Type == components.Hook {
			// a hook's directory is its name, and HOOK.md has no name key
			file, keys = "HOOK.md", []string{"description"}
		}
		main, root = filepath.Join(c.Path, file), c.Path
		resolves = func(target string) bool { _, err := os.Stat(target); return err == nil }
		if !slices.Contains(files, main) {
			return []Finding{errorf(GateStructural, c.Path, "%s missing", file)}, nil
		}
	}
	if !slices.Contains(files, main) {
		// a non-regular agent definition is never discovered; the junk
		// gate reports unreadable content
		return nil, nil
	}
	var out []Finding
	data, err := os.ReadFile(main)
	if err != nil {
		return nil, err
	}
	if fm, ferr := components.ParseFrontmatter(data); ferr != nil {
		out = append(out, errorf(GateStructural, main, "frontmatter: %v", ferr))
	} else {
		for _, key := range keys {
			if v, _ := fm[key].(string); strings.TrimSpace(v) == "" {
				out = append(out, errorf(GateStructural, main, "frontmatter lacks %s", key))
			}
		}
		// the installed file stem and the name the runtime reads stay
		// one name, so the collision gate covers frontmatter names too
		if v, _ := fm["name"].(string); c.Type == components.Agent && strings.TrimSpace(v) != "" && v != c.Name {
			out = append(out, errorf(GateStructural, main, "frontmatter name %q differs from file stem %q", v, c.Name))
		}
	}
	for _, file := range files {
		if filepath.Ext(file) != ".md" {
			continue
		}
		f, err := brokenLinks(root, file, resolves)
		if err != nil {
			return nil, err
		}
		out = append(out, f...)
	}
	return out, nil
}

func brokenLinks(root, file string, resolves func(string) bool) ([]Finding, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var out []Finding
	fenced := false
	for _, line := range strings.Split(string(data), "\n") {
		// Links inside fenced code blocks are examples, not references.
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
			fields := strings.Fields(m[1])
			if len(fields) == 0 {
				continue // a blank target names no file, like [x]()
			}
			href := strings.Trim(fields[0], "<>")
			href, _, _ = strings.Cut(href, "#")
			if href == "" || href == "url" || href == "uri" ||
				(strings.HasPrefix(href, "{") && strings.HasSuffix(href, "}")) ||
				strings.Contains(href, "://") ||
				strings.HasPrefix(href, "mailto:") || filepath.IsAbs(href) {
				continue
			}
			target := filepath.Join(filepath.Dir(file), href)
			if !within(root, target) {
				// Links escaping the component's root (e.g. upstream repo root links like ../../README.md)
				// cannot resolve once the component is installed alone and are ignored by the local integrity check.
				continue
			}
			if !resolves(target) {
				out = append(out, errorf(GateStructural, file, "broken relative link %q", m[1]))
			}
		}
	}
	return out, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// static gate: code files are flagged for human review, scoped to what
// scanners see; a warning, never a block.
func staticFlags(files []string) []Finding {
	var out []Finding
	for _, f := range files {
		switch filepath.Ext(f) {
		case ".py", ".sh", ".js":
			out = append(out, warnf(GateStatic, f, "code file flagged for review"))
		}
	}
	return out
}

// injection gate: cheap, known-incomplete heuristics over markdown.
// Warnings, not blocks — human diff review of upstream/ is the gate.
var injectionPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	{"curl piped to shell", regexp.MustCompile(`(?i)curl[^|\n]*\|\s*(ba|z|da)?sh\b`)},
	{"base64 decode", regexp.MustCompile(`base64\s+(-d|--decode)\b`)},
	{"eval", regexp.MustCompile(`(?i)\beval\b`)},
	{"ignore previous instructions", regexp.MustCompile(`(?i)ignore\s+previous\s+instructions`)},
}

func injection(files []string) ([]Finding, error) {
	var out []Finding
	for _, file := range files {
		if filepath.Ext(file) != ".md" {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, p := range injectionPatterns {
				if p.re.MatchString(line) {
					out = append(out, warnf(GateInjection, file, "line %d: %s", i+1, p.name))
				}
			}
		}
	}
	return out, nil
}

// Collisions is the collision gate over discovered components and the
// overrides of install.yml, for a caller that builds a component list no
// directory holds (a staged update's candidate config).
func Collisions(discovered []components.Component, overrides map[string]string) []Finding {
	return collision(discovered, overrides)
}

// collision gate: installed names must be unique per component type
// across own and all sources; only a declared override resolves a clash.
// A skill and an agent definition may share a name: they install into
// different directories.
func collision(discovered []components.Component, overrides map[string]string) []Finding {
	resolved, err := components.Resolve(discovered, overrides)
	if err != nil {
		return []Finding{errorf(GateCollision, "install.yml", "%v", err)}
	}
	var out []Finding
	for _, c := range resolved {
		if c.Type == components.Hook && c.Installed != c.Name {
			out = append(out, errorf(GateCollision, "install.yml",
				"override %s renames hook %s to %s; hooks cannot be renamed, and an override key renames every component type sharing its origin/name",
				c.Key(), c.Name, c.Installed))
		}
	}
	for _, t := range components.Types {
		byName := map[string][]string{}
		for _, c := range resolved {
			if c.Type == t {
				byName[c.Installed] = append(byName[c.Installed], c.Key())
			}
		}
		for _, name := range slices.Sorted(maps.Keys(byName)) {
			if providers := byName[name]; len(providers) > 1 {
				fix := "resolve with a declared override"
				if t == components.Hook {
					fix = "hooks cannot be renamed: drop one from discovery, for example by narrowing its source's includePaths"
				}
				out = append(out, errorf(GateCollision, name,
					"%s installed name claimed by %s; %s", t, strings.Join(providers, " and "), fix))
			}
		}
	}
	return out
}

// override gate: install.yml records departures, not restatements. An
// override to the name the component already ships under changes nothing.
func noOpOverrides(overrides map[string]string) []Finding {
	var out []Finding
	for _, key := range slices.Sorted(maps.Keys(overrides)) {
		// keys are origin/name and name is a directory name or file stem,
		// so the last slash separates them
		if name := key[strings.LastIndex(key, "/")+1:]; overrides[key] == name {
			out = append(out, errorf(GateOverride, "install.yml",
				"override %s renames to its shipped name %q; delete it", key, name))
		}
	}
	return out
}

// lock coherence gate: upstream/, sources.yml, and dotcrate.lock must
// name exactly the same sources.
func lockCoherence(repoRoot string) []Finding {
	vend, err := upstreamDirs(repoRoot)
	if err != nil {
		return []Finding{errorf(GateLock, "upstream", "%v", err)}
	}
	srcs, err := manifest.LoadSourceNames(repoRoot)
	if err != nil {
		return []Finding{errorf(GateLock, "sources.yml", "%v", err)}
	}
	locks, err := manifest.LoadLockNames(repoRoot)
	if err != nil {
		return []Finding{errorf(GateLock, manifest.LockName, "%v", err)}
	}
	present := map[string][3]bool{}
	for i, names := range [][]string{vend, srcs, locks} {
		for _, n := range names {
			p := present[n]
			p[i] = true
			present[n] = p
		}
	}
	var out []Finding
	labels := [3]string{"upstream/", "sources.yml", manifest.LockName}
	for _, name := range slices.Sorted(maps.Keys(present)) {
		p := present[name]
		var have, missing []string
		for i, ok := range p {
			if ok {
				have = append(have, labels[i])
			} else {
				missing = append(missing, labels[i])
			}
		}
		if len(missing) > 0 {
			out = append(out, errorf(GateLock, name, "named in %s but missing from %s",
				strings.Join(have, " and "), strings.Join(missing, " and ")))
		}
	}
	return out
}

func upstreamDirs(repoRoot string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "upstream"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// plan validation gate: the composed plan is a check subject even when
// nothing installs.
func planValidation(cfg plan.Config, home string) []Finding {
	records, err := plan.Compose(cfg, home)
	if err != nil {
		return []Finding{errorf(GatePlan, "compose", "%v", err)}
	}
	if err := core.ValidateInstall(cfg, home, records); err != nil {
		return []Finding{errorf(GatePlan, "validate", "%v", err)}
	}
	return nil
}

// vetted gate (ADR 0012): warns about each selected vendored component
// the ledger does not approve, so the operator learns of it before
// install refuses. A component that cannot be approved at all, and a
// ledger that does not parse, block: install and dotcrate review refuse them too.
// A plan error is left to the plan gate.
func vetted(cfg plan.Config) []Finding {
	if _, err := vet.Selected(cfg); err != nil {
		return nil
	}
	pending, err := vet.Pending(cfg)
	if err != nil {
		path := cfg.RepoRoot
		if _, lerr := vet.Load(cfg.RepoRoot); lerr != nil {
			path = vet.LedgerPath(cfg.RepoRoot)
		}
		return []Finding{errorf(GateVetted, path, "%v", err)}
	}
	var out []Finding
	for _, it := range pending {
		if it.Err != nil {
			out = append(out, errorf(GateVetted, it.Component.Path, "%s cannot be approved: %v", textfmt.EscapeLine(it.Key()), it.Err))
			continue
		}
		out = append(out, warnf(GateVetted, it.Component.Path, "%s is not approved; install refuses it until dotcrate review approves it", textfmt.EscapeLine(it.Key())))
	}
	return out
}
