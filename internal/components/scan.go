package components

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// Candidate is a component found in a tree that is not vendored yet: a
// remote repository's checkout, scanned before anything is written.
type Candidate struct {
	Type        Type
	Name        string // what discovery will call it once vendored
	Path        string // slash-separated, relative to the tree: a skill's directory ("." for a tree that is one skill), an agent definition's file
	Description string // frontmatter description, if any
	Preview     string // the skill's SKILL.md or the agent definition, cut at previewMax bytes
	Problem     string // why vendoring it would fail a gate; empty when it can be picked
}

const previewMax = 64 << 10

// Scan lists the candidates under root at any depth: a skill is a
// directory holding a regular SKILL.md (a skill's subtree is part of it,
// never a separate candidate); an agent definition is a regular .md file
// directly in a directory named agents; a hook component is a directory
// holding a regular HOOK.md and no SKILL.md. rootName names a tree that
// is itself one skill and whose frontmatter gives no usable name. .git
// is skipped and symlinks are never followed, so nothing outside root is
// read. Candidates come skills first, then agent definitions, then hook
// components, by path.
func Scan(root, rootName string) ([]Candidate, error) {
	var out []Candidate
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir() && d.Name() == ".git":
			return fs.SkipDir
		case d.IsDir():
			main := filepath.Join(p, "SKILL.md")
			fi, err := os.Lstat(main)
			if err != nil || !fi.Mode().IsRegular() {
				if hook := filepath.Join(p, "HOOK.md"); rel != "." && isRegular(hook) {
					c, err := hookCandidate(path.Base(rel), rel, hook)
					if err != nil {
						return err
					}
					out = append(out, c)
					return fs.SkipDir
				}
				return nil
			}
			c, err := candidate(Skill, path.Base(rel), rel, main)
			if err != nil {
				return err
			}
			if rel == "." {
				c.Name = rootName
				if n, ok := c.frontmatterName(); ok && validName.MatchString(n) {
					c.Name = n
				}
			}
			out = append(out, c)
			return fs.SkipDir
		case d.Type().IsRegular() && path.Ext(rel) == ".md" && path.Base(path.Dir(rel)) == Agent.Dir():
			c, err := candidate(Agent, strings.TrimSuffix(path.Base(rel), ".md"), rel, p)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b Candidate) int {
		if a.Type != b.Type {
			return slices.Index(Types, a.Type) - slices.Index(Types, b.Type)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

func candidate(t Type, name, rel, file string) (Candidate, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Candidate{}, err
	}
	c := Candidate{Type: t, Name: name, Path: rel, Preview: string(data[:min(len(data), previewMax)])}
	fm, err := ParseFrontmatter(data)
	if err != nil {
		c.Problem = fmt.Sprintf("frontmatter: %v; dotcrate check would reject it", err)
		return c, nil
	}
	c.Description, _ = fm["description"].(string)
	for _, key := range []string{"name", "description"} {
		if v, _ := fm[key].(string); strings.TrimSpace(v) == "" {
			c.Problem = fmt.Sprintf("frontmatter lacks %s; dotcrate check would reject it", key)
			return c, nil
		}
	}
	if n, _ := fm["name"].(string); t == Agent && n != name {
		c.Problem = fmt.Sprintf("frontmatter name %q differs from file stem %q; it cannot be vendored", n, name)
	}
	return c, nil
}

func isRegular(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsRegular()
}

// hookCandidate reads a hook component's HOOK.md. Its frontmatter needs a
// description and must not carry name (the directory is the name), as
// the structural gate and the planner require.
func hookCandidate(name, rel, file string) (Candidate, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Candidate{}, err
	}
	c := Candidate{Type: Hook, Name: name, Path: rel, Preview: string(data[:min(len(data), previewMax)])}
	fm, err := ParseFrontmatter(data)
	switch {
	case err != nil:
		c.Problem = fmt.Sprintf("HOOK.md frontmatter: %v; dotcrate check would reject it", err)
	case fm["name"] != nil:
		c.Problem = "HOOK.md sets name, but a hook's directory is its name; dotcrate would refuse it"
	default:
		c.Description, _ = fm["description"].(string)
		if strings.TrimSpace(c.Description) == "" {
			c.Problem = "HOOK.md frontmatter lacks description; dotcrate check would reject it"
		}
	}
	return c, nil
}

func (c Candidate) frontmatterName() (string, bool) {
	fm, err := ParseFrontmatter([]byte(c.Preview))
	if err != nil {
		return "", false
	}
	n, ok := fm["name"].(string)
	return n, ok
}

// ParseFrontmatter parses the YAML between a file's leading --- lines.
func ParseFrontmatter(data []byte) (map[string]any, error) {
	// CRLF files are legitimate skill content; normalize before parsing.
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	rest, ok := strings.CutPrefix(string(data), "---\n")
	if !ok {
		return nil, errors.New("missing opening delimiter")
	}
	body, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return nil, errors.New("missing closing delimiter")
	}
	var m map[string]any
	if err := yaml.Unmarshal([]byte(body), &m); err != nil {
		return nil, err
	}
	return m, nil
}

// validName is a source name, and a component name or path segment
// written into an includePaths glob: no glob or brace metacharacter, no
// separator, no whitespace, nothing that reads as a flag. It is also
// the shape of an override's installed name (CheckInstalledName).
var (
	validSource = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	validName   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// SourceName suggests a source name for a git URL: owner-repo, lower
// case, .git dropped, anything outside [a-z0-9._-] turned into "-". The
// result is always a name Contents accepts; "source" stands in for a URL
// that leaves nothing.
func SourceName(url string) string {
	url = strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	segs := strings.FieldsFunc(url, func(r rune) bool { return r == '/' || r == ':' })
	if len(segs) > 2 {
		segs = segs[len(segs)-2:]
	}
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return '-'
	}, strings.Join(segs, "-"))
	name = strings.TrimRight(strings.TrimLeft(name, "-._"), "-.")
	if name == "" {
		return "source"
	}
	return name
}

// group is the picks of one type that share a parent directory.
type group struct {
	t      Type
	parent string // "." for skill directories at the top of the tree
	names  []string
	paths  []string
}

// Contents turns picked candidates into sources.yml content entries
// under source, at url and ref, laid out so that strict discovery finds
// each pick at upstream/<source>/<type dir>/ under its candidate name:
//
//   - picks directly in skills/ and agents/ at the top: one entry, path
//     <source>, includePaths naming each;
//   - otherwise one entry per type, path <source>/<type dir>, with
//     newRootPath re-rooting the picks' parent directory (none for skill
//     directories at the top of the tree, whose parent is the root);
//   - a type picked from several parent directories: one source per
//     parent, <source>-<parent without the type directory>, since one
//     source holds one directory per type;
//   - a tree that is one skill: path <source>/skills/<name>, .git
//     excluded.
//
// It refuses no picks, a flagged candidate, an invalid source name, a
// name or path vendir's globs would misread, and two picks of one type
// that would land under one name. It also returns the source each pick
// lands in, by candidate path.
func Contents(source, url, ref string, picks []Candidate) ([]manifest.Content, map[string]string, error) {
	if len(picks) == 0 {
		return nil, nil, errors.New("pick at least one component")
	}
	if !validSource.MatchString(source) {
		return nil, nil, fmt.Errorf("source name %q: want lower case letters, digits, '.', '_' or '-', starting with a letter or digit", source)
	}
	sourceOf := map[string]string{}
	seen := map[string]bool{}
	groups := map[[2]string]*group{}
	for _, c := range picks {
		if err := CheckPick(c); err != nil {
			return nil, nil, err
		}
		key := string(c.Type) + "/" + c.Name
		if seen[key] {
			return nil, nil, fmt.Errorf("two picked %ss are both named %q; pick one", c.Type, c.Name)
		}
		seen[key] = true
		if c.Path == "." {
			if len(picks) > 1 {
				return nil, nil, errors.New("the tree is one skill; it cannot be picked with others")
			}
			sourceOf[c.Path] = source
			return []manifest.Content{{Path: source + "/skills/" + c.Name, URL: url, Ref: ref, ExcludePaths: []string{".git/**"}}}, sourceOf, nil
		}
		parent := path.Dir(c.Path)
		g := groups[[2]string{string(c.Type), parent}]
		if g == nil {
			g = &group{t: c.Type, parent: parent}
			groups[[2]string{string(c.Type), parent}] = g
		}
		g.names = append(g.names, c.Name)
		g.paths = append(g.paths, c.Path)
	}
	var ordered []*group
	for _, k := range slices.SortedFunc(maps.Keys(groups), func(a, b [2]string) int {
		if a[0] != b[0] {
			return slices.Index(Types, Type(a[0])) - slices.Index(Types, Type(b[0]))
		}
		return strings.Compare(a[1], b[1])
	}) {
		ordered = append(ordered, groups[k])
	}
	perType := map[Type]int{}
	topOnly := true
	for _, g := range ordered {
		perType[g.t]++
		topOnly = topOnly && g.parent == g.t.Dir()
	}
	if topOnly {
		e := manifest.Content{Path: source, URL: url, Ref: ref}
		for _, g := range ordered {
			e.IncludePaths = append(e.IncludePaths, include(g))
			for _, p := range g.paths {
				sourceOf[p] = source
			}
		}
		return []manifest.Content{e}, sourceOf, nil
	}
	var out []manifest.Content
	names := map[string]bool{}
	for _, g := range ordered {
		name := source
		if perType[g.t] > 1 {
			name = suffixed(source, g)
		}
		p := name + "/" + g.t.Dir()
		if names[p] {
			return nil, nil, fmt.Errorf("%ss from %s and another directory would share source %s; add them separately", g.t, g.parent, name)
		}
		names[p] = true
		root := g.parent
		if root == "." {
			root = "" // skill directories at the top land as they are
		}
		out = append(out, manifest.Content{Path: p, URL: url, Ref: ref, NewRootPath: root, IncludePaths: []string{include(g)}})
		for _, path := range g.paths {
			sourceOf[path] = name
		}
	}
	return out, sourceOf, nil
}

// suffixed names the source for one of several parents of a type:
// source plus the parent's segments other than the type directory
// (skills/engineering → source-engineering, plugins/x/skills →
// source-plugins-x); a parent that is just the type directory keeps
// source.
func suffixed(source string, g *group) string {
	var segs []string
	for _, seg := range strings.Split(g.parent, "/") {
		if seg != g.t.Dir() && seg != "." {
			segs = append(segs, strings.ToLower(seg))
		}
	}
	if len(segs) == 0 {
		return source
	}
	return source + "-" + strings.Join(segs, "-")
}

// Hosts sorts picks into those an existing content entry can take with
// one more includePaths glob (keyed by the entry's content path, in
// pick order) and the rest. An entry hosts a pick when the pick would
// land where strict discovery finds it: an entry with newRootPath R and
// a content path ending in the pick's type dir hosts picks whose parent
// is R; a top-level entry (content path = source, no newRootPath) hosts
// picks directly in the top-level type dir. An entry without
// includePaths takes everything and hosts nothing; one with excludePaths
// hosts nothing either, since an exclude may drop the very pick. The
// caller passes only entries at the commit the picks were browsed at.
// hostOf maps each hosted pick's path to its entry's content path.
func Hosts(picks []Candidate, entries []manifest.Source) (hosted map[string][]string, hostOf map[string]string, rest []Candidate, err error) {
	hosted, hostOf = map[string][]string{}, map[string]string{}
	for _, c := range picks {
		if err := CheckPick(c); err != nil {
			return nil, nil, nil, err
		}
		host := ""
		if c.Path != "." {
			parent := path.Dir(c.Path)
			for _, e := range entries {
				if len(e.IncludePaths) == 0 || len(e.ExcludePaths) > 0 {
					continue
				}
				nested := e.NewRootPath != "" && e.NewRootPath == parent && strings.HasSuffix(e.ContentPath, "/"+c.Type.Dir())
				top := e.NewRootPath == "" && e.ContentPath == e.Name && parent == c.Type.Dir()
				topDirs := e.NewRootPath == "" && e.ContentPath == e.Name+"/"+c.Type.Dir() && parent == "."
				if nested || top || topDirs {
					host = e.ContentPath
					break
				}
			}
		}
		if host == "" {
			rest = append(rest, c)
			continue
		}
		hosted[host] = append(hosted[host], include(&group{t: c.Type, parent: path.Dir(c.Path), names: []string{c.Name}}))
		hostOf[c.Path] = host
	}
	return hosted, hostOf, rest, nil
}

// CheckPick refuses a flagged candidate and a name or path vendir's
// globs would misread.
func CheckPick(c Candidate) error {
	shown := textfmt.EscapeLine(c.Path)
	if c.Problem != "" {
		return fmt.Errorf("%s: %s", shown, textfmt.EscapeLine(c.Problem))
	}
	if !validName.MatchString(c.Name) {
		return fmt.Errorf("%s: name %q cannot be vendored (letters, digits, '.', '_', '-' only)", shown, c.Name)
	}
	if c.Path != "." {
		for _, seg := range strings.Split(c.Path, "/") {
			if !validName.MatchString(seg) {
				return fmt.Errorf("%s: path segment %q cannot be vendored (letters, digits, '.', '_', '-' only)", shown, seg)
			}
		}
	}
	return nil
}

// include is the glob naming a group's picks under its parent.
func include(g *group) string {
	names := slices.Sorted(slices.Values(g.names))
	alt := names[0]
	if len(names) > 1 {
		alt = "{" + strings.Join(names, ",") + "}"
	}
	prefix := g.parent + "/"
	if g.parent == "." {
		prefix = "" // vendir paths carry no ./
	}
	if g.t == Agent {
		return prefix + alt + ".md"
	}
	return prefix + alt + "/**"
}
