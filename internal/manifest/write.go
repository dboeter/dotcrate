package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// SaveInstall returns install.yml bytes for draft, edited into orig so
// that only changed nodes are rewritten: comments, key order, and the
// style of untouched entries survive. An unchanged draft returns orig
// byte for byte. A changed include list is written canonically (§2 of
// the TUI spec): scalar all, {all: true, exclude: [...]} with exclude
// sorted, or a flow sequence in draft order (a literal list's order is
// its plan order, so the caller decides it); an unselected list drops
// its key. A list that refers to a preset is written as the reference,
// and a changed preset is edited entry by entry (presets.go).
// Mappings that gain a key (overrides, runtimes) are re-sorted.
// Blank lines are not part of yaml.v3's node tree, so an edited file
// may lose some.
func SaveInstall(orig []byte, draft Install) ([]byte, error) {
	old, err := ParseInstall(orig)
	if err != nil {
		return nil, err
	}
	if err := draft.checkPresets(); err != nil {
		return nil, fmt.Errorf("install.yml: %w", err)
	}
	if installEqual(old, draft) {
		return orig, nil
	}
	doc, root, err := parseMappingDoc(orig, "install.yml")
	if err != nil {
		return nil, err
	}
	if !maps.Equal(old.Overrides, draft.Overrides) {
		writeOverrides(root, draft.Overrides)
	}
	writePresets(root, old, draft)
	writeRuntimes(root, old.Runtimes, draft.Runtimes)
	out, err := encode(doc)
	if err != nil {
		return nil, err
	}
	// a form the writers do not know must not lose an edit, or a key no
	// edit touched, without a word
	if back, err := ParseInstall(out); err != nil || !installEqual(back, draft) || !filesEqual(back.Runtimes, draft.Runtimes) {
		return nil, errors.New("install.yml: this edit cannot be written without losing part of the file (a YAML merge key, <<, can cause this); write the merged entries out first")
	}
	return out, nil
}

func writeOverrides(root *yaml.Node, overrides map[string]string) {
	ov := mapValue(root, "overrides")
	if len(overrides) == 0 {
		if ov != nil {
			replace(ov, nullNode())
		}
		return
	}
	if ov == nil || ov.Kind != yaml.MappingNode {
		fresh := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if ov == nil {
			mapAppend(root, "overrides", fresh)
		} else {
			replace(ov, fresh)
		}
		ov = mapValue(root, "overrides")
	}
	for i := 0; i < len(ov.Content); {
		if _, keep := overrides[ov.Content[i].Value]; !keep {
			ov.Content = slices.Delete(ov.Content, i, i+2)
			continue
		}
		i += 2
	}
	added := false
	for _, k := range slices.Sorted(maps.Keys(overrides)) {
		if v := mapValue(ov, k); v != nil {
			if v.Kind != yaml.ScalarNode || v.Value != overrides[k] {
				replace(v, scalar(overrides[k]))
			}
			continue
		}
		mapAppend(ov, k, scalar(overrides[k]))
		added = true
	}
	if added {
		sortMapping(ov)
	}
}

func writeRuntimes(root *yaml.Node, old, draft map[string]Runtime) {
	if runtimesEqual(old, draft) {
		return
	}
	rts := mapValue(root, "runtimes")
	if rts == nil || rts.Kind != yaml.MappingNode {
		if len(draft) == 0 {
			return
		}
		fresh := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if rts == nil {
			mapAppend(root, "runtimes", fresh)
		} else {
			replace(rts, fresh)
		}
		rts = mapValue(root, "runtimes")
	}
	for i := 0; i < len(rts.Content); {
		if _, keep := draft[rts.Content[i].Value]; !keep {
			rts.Content = slices.Delete(rts.Content, i, i+2)
			continue
		}
		i += 2
	}
	added := false
	for _, name := range slices.Sorted(maps.Keys(draft)) {
		rn := mapValue(rts, name)
		was, existed := old[name]
		if rn == nil {
			mapAppend(rts, name, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
			rn = mapValue(rts, name)
			added, existed = true, false
		} else if rn.Kind != yaml.MappingNode {
			replace(rn, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
			existed = false
		}
		now := draft[name]
		for _, key := range listKeys {
			w, _ := was.List(key)
			n, _ := now.List(key)
			if existed && listEqual(w, n) {
				continue
			}
			writeList(rn, key, n)
		}
		if len(rn.Content) == 0 {
			rn.Style = yaml.FlowStyle // an empty runtime is written {}
		} else if rn.Style == yaml.FlowStyle && !existed {
			rn.Style = 0
		}
	}
	if added {
		if rts.Style == yaml.FlowStyle {
			rts.Style = 0
		}
		sortMapping(rts)
	}
}

// writeList sets key in a runtime mapping to the canonical form of l.
func writeList(rt *yaml.Node, key string, l IncludeList) {
	var n *yaml.Node
	switch {
	case l.Preset != "":
		n = scalar(presetPrefix + l.Preset)
	case !l.All && l.Names == nil && len(l.Exclude) == 0:
		mapDelete(rt, key)
		return
	case l.All && len(l.Exclude) == 0:
		n = scalar("all")
	case l.All:
		n = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			scalar("all"), {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"},
			scalar("exclude"), flowSeq(sortedCopy(l.Exclude)),
		}}
	default:
		n = flowSeq(l.Names)
	}
	if v := mapValue(rt, key); v != nil {
		replace(v, n)
		return
	}
	mapAppend(rt, key, n)
}

// filesEqual compares the runtime keys no edit changes.
func filesEqual(a, b map[string]Runtime) bool {
	return maps.EqualFunc(a, b, func(x, y Runtime) bool {
		return x.Settings == y.Settings && slices.Equal(x.Instructions, y.Instructions)
	})
}

func installEqual(a, b Install) bool {
	return maps.Equal(a.Overrides, b.Overrides) && runtimesEqual(a.Runtimes, b.Runtimes) &&
		maps.EqualFunc(a.Presets, b.Presets, listEqual)
}

func runtimesEqual(a, b map[string]Runtime) bool {
	return maps.EqualFunc(a, b, func(x, y Runtime) bool {
		for _, key := range listKeys {
			xl, _ := x.List(key)
			yl, _ := y.List(key)
			if !listEqual(xl, yl) {
				return false
			}
		}
		return true
	})
}

// listEqual compares include lists as written: Names in order (it is
// the plan order) and nil apart from empty (absent key vs []), Exclude
// as a set. A reference differs from the same list written out.
func listEqual(a, b IncludeList) bool {
	return a.Preset == b.Preset && a.All == b.All && (a.Names == nil) == (b.Names == nil) && slices.Equal(a.Names, b.Names) &&
		slices.Equal(sortedCopy(a.Exclude), sortedCopy(b.Exclude))
}

// Source is one sources.yml content entry under the upstream directory.
// Name is the source: the first segment of ContentPath, which is also
// its directory under upstream/.
type Source struct {
	Name         string
	ContentPath  string
	URL          string
	Ref          string
	NewRootPath  string
	IncludePaths []string
	ExcludePaths []string
	Unpinned     bool // dotcrate.lock has no entry for it (MarkUnpinned)
}

// LoadSources reads sources.yml; a missing file declares nothing.
func LoadSources(repoRoot string) ([]Source, error) {
	data, err := readOptional(repoRoot, "sources.yml")
	if err != nil || data == nil {
		return nil, err
	}
	return ParseSources(data)
}

// ParseSources parses sources.yml bytes, in file order.
func ParseSources(data []byte) ([]Source, error) {
	var v struct {
		Directories []struct {
			Path     string `yaml:"path"`
			Contents []struct {
				Path string `yaml:"path"`
				Git  *struct {
					URL string `yaml:"url"`
					Ref string `yaml:"ref"`
				} `yaml:"git"`
				NewRootPath  string   `yaml:"newRootPath"`
				IncludePaths []string `yaml:"includePaths"`
				ExcludePaths []string `yaml:"excludePaths"`
			} `yaml:"contents"`
		} `yaml:"directories"`
	}
	if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("sources.yml: %w", err)
	}
	var out []Source
	for _, d := range v.Directories {
		if d.Path != "upstream" {
			continue
		}
		for _, c := range d.Contents {
			at := contentPath(c.Path)
			name, _, _ := strings.Cut(at, "/")
			s := Source{Name: name, ContentPath: at, NewRootPath: c.NewRootPath, IncludePaths: c.IncludePaths, ExcludePaths: c.ExcludePaths}
			if c.Git != nil {
				s.URL, s.Ref = c.Git.URL, c.Git.Ref
			}
			out = append(out, s)
		}
	}
	return out, nil
}

// SetSourceRefs returns sources.yml bytes with git.ref set for every
// content entry of each named source, edited into orig in place so
// comments and order survive. A ref already equal returns orig byte for
// byte; naming a source sources.yml does not declare fails.
func SetSourceRefs(orig []byte, refs map[string]string) ([]byte, error) {
	doc, root, err := parseMappingDoc(orig, "sources.yml")
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	changed := false
	for _, dir := range seqItems(mapValue(root, "directories")) {
		if p := mapValue(dir, "path"); p == nil || p.Value != "upstream" {
			continue
		}
		for _, c := range seqItems(mapValue(dir, "contents")) {
			p := mapValue(c, "path")
			if p == nil {
				continue
			}
			name, _, _ := strings.Cut(contentPath(p.Value), "/")
			ref, ok := refs[name]
			if !ok {
				continue
			}
			found[name] = true
			git := mapValue(c, "git")
			if git == nil || git.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("sources.yml: source %s has no git mapping", name)
			}
			switch r := mapValue(git, "ref"); {
			case r == nil:
				mapAppend(git, "ref", scalar(ref))
				changed = true
			case r.Value != ref:
				r.Value, r.Tag, r.Style = ref, "!!str", 0
				changed = true
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(refs)) {
		if !found[name] {
			return nil, fmt.Errorf("sources.yml declares no source %q", name)
		}
	}
	if !changed {
		return orig, nil
	}
	return encode(doc)
}

// MapGitURLs returns sources.yml bytes with each git content's url
// replaced by fn(url), in every directory. When fn changes nothing it
// returns orig byte for byte.
func MapGitURLs(orig []byte, fn func(url string) string) ([]byte, error) {
	doc, root, err := parseMappingDoc(orig, "sources.yml")
	if err != nil {
		return nil, err
	}
	changed := false
	for _, dir := range seqItems(mapValue(root, "directories")) {
		for _, c := range seqItems(mapValue(dir, "contents")) {
			git := mapValue(c, "git")
			if git == nil || git.Kind != yaml.MappingNode {
				continue
			}
			if u := mapValue(git, "url"); u != nil && u.Kind == yaml.ScalarNode {
				if next := fn(u.Value); next != u.Value {
					u.Value, u.Tag, u.Style = next, "!!str", 0
					changed = true
				}
			}
		}
	}
	if !changed {
		return orig, nil
	}
	return encode(doc)
}

// Content is one sources.yml content entry to add under the upstream
// directory: a vendir git content with its path relative to upstream/.
type Content struct {
	Path         string
	URL, Ref     string
	NewRootPath  string
	IncludePaths []string
	ExcludePaths []string
}

// AddContents returns sources.yml bytes with each content appended to
// the upstream directory, in order, edited into orig so comments and
// existing entries survive. Missing pieces (the file, apiVersion and
// kind, the upstream directory) are created. A content whose source
// (first path segment) sources.yml already declares is refused: more
// components from a declared source go into its entries
// (AddIncludePaths), not into new ones under its name.
func AddContents(orig []byte, contents []Content) ([]byte, error) {
	if len(contents) == 0 {
		return nil, errors.New("sources.yml: nothing to add")
	}
	doc, root, err := parseMappingDoc(orig, "sources.yml")
	if err != nil {
		return nil, err
	}
	existing, err := ParseSources(orig)
	if err != nil {
		return nil, err
	}
	for _, c := range contents {
		name, _, _ := strings.Cut(c.Path, "/")
		if slices.ContainsFunc(existing, func(s Source) bool { return s.Name == name }) {
			return nil, fmt.Errorf("sources.yml already declares source %q", name)
		}
	}
	if mapValue(root, "apiVersion") == nil {
		mapAppend(root, "apiVersion", scalar("vendir.k14s.io/v1alpha1"))
	}
	if mapValue(root, "kind") == nil {
		mapAppend(root, "kind", scalar("Config"))
	}
	list, err := upstreamContents(root, "sources.yml")
	if err != nil {
		return nil, err
	}
	for _, c := range contents {
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapAppend(n, "path", scalar(c.Path))
		git := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapAppend(git, "url", scalar(c.URL))
		mapAppend(git, "ref", scalar(c.Ref))
		mapAppend(n, "git", git)
		if c.NewRootPath != "" {
			mapAppend(n, "newRootPath", scalar(c.NewRootPath))
		}
		for _, l := range []struct {
			key   string
			paths []string
		}{{"includePaths", c.IncludePaths}, {"excludePaths", c.ExcludePaths}} {
			if len(l.paths) == 0 {
				continue
			}
			seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for _, p := range l.paths {
				seq.Content = append(seq.Content, scalar(p))
			}
			mapAppend(n, l.key, seq)
		}
		list.Content = append(list.Content, n)
	}
	return encode(doc)
}

// AddIncludePaths returns sources.yml bytes with globs appended to the
// includePaths of each named content entry (keyed by content path),
// edited in place so comments and order survive. An entry without
// includePaths takes everything, and a glob would narrow it, so it is
// refused, as is a content path sources.yml does not declare.
func AddIncludePaths(orig []byte, add map[string][]string) ([]byte, error) {
	if len(add) == 0 {
		return nil, errors.New("sources.yml: nothing to add")
	}
	doc, root, err := parseMappingDoc(orig, "sources.yml")
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, dir := range seqItems(mapValue(root, "directories")) {
		if p := mapValue(dir, "path"); p == nil || p.Value != "upstream" {
			continue
		}
		for _, c := range seqItems(mapValue(dir, "contents")) {
			p := mapValue(c, "path")
			if p == nil {
				continue
			}
			at := contentPath(p.Value)
			globs, ok := add[at]
			if !ok {
				continue
			}
			found[at] = true
			inc := mapValue(c, "includePaths")
			if inc == nil || inc.Kind != yaml.SequenceNode || len(inc.Content) == 0 {
				return nil, fmt.Errorf("sources.yml: %s has no includePaths, so it takes everything already", p.Value)
			}
			inc.Style = 0 // a flow list grows into block style
			for _, g := range globs {
				inc.Content = append(inc.Content, scalar(g))
			}
		}
	}
	for _, p := range slices.Sorted(maps.Keys(add)) {
		if !found[p] {
			return nil, fmt.Errorf("sources.yml declares no content path %q", p)
		}
	}
	return encode(doc)
}

// AddLockPins returns dotcrate.lock bytes with a git sha pinned for
// each content path (relative to upstream/), so vendir --locked fetches
// exactly that commit and every other pin stays as it was. Missing
// pieces are created; a path the lock already pins is refused. The
// result is re-encoded and its new entries carry only a sha: it is
// input for one vendir --locked sync, whose own lock replaces it
// (fetch.FetchAddedContext).
func AddLockPins(orig []byte, pins map[string]string) ([]byte, error) {
	if len(pins) == 0 {
		return nil, errors.New("nothing to pin")
	}
	doc, root, err := parseMappingDoc(orig, LockName)
	if err != nil {
		return nil, err
	}
	have := map[string]string{}
	if err := parseLockPins(orig, have); err != nil {
		return nil, err
	}
	for _, p := range slices.Sorted(maps.Keys(pins)) {
		if _, ok := have["upstream/"+p]; ok {
			return nil, fmt.Errorf(LockName+" already pins upstream/%s", p)
		}
	}
	if mapValue(root, "apiVersion") == nil {
		mapAppend(root, "apiVersion", scalar("vendir.k14s.io/v1alpha1"))
	}
	if mapValue(root, "kind") == nil {
		mapAppend(root, "kind", scalar("LockConfig"))
	}
	list, err := upstreamContents(root, LockName)
	if err != nil {
		return nil, err
	}
	for _, p := range slices.Sorted(maps.Keys(pins)) {
		git := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapAppend(git, "sha", scalar(pins[p]))
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapAppend(n, "git", git)
		mapAppend(n, "path", scalar(p))
		list.Content = append(list.Content, n)
	}
	return encode(doc)
}

// SetLockPins returns dotcrate.lock bytes with git.sha set for each
// content path (relative to upstream/) in pins, edited in place. Every
// path must already be pinned: this moves pins to commits a staged
// update fetched and someone reviewed, so vendir --locked fetches
// exactly those (it never resolves a ref). The other entries, and the
// rest of each moved entry, keep their nodes; vendir's own lock then
// replaces the file.
func SetLockPins(orig []byte, pins map[string]string) ([]byte, error) {
	if len(pins) == 0 {
		return nil, errors.New("nothing to pin")
	}
	doc, root, err := parseMappingDoc(orig, LockName)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, dir := range seqItems(mapValue(root, "directories")) {
		if p := mapValue(dir, "path"); p == nil || p.Value != "upstream" {
			continue
		}
		for _, c := range seqItems(mapValue(dir, "contents")) {
			p := mapValue(c, "path")
			if p == nil {
				continue
			}
			path := portablePath(p.Value)
			sha, ok := pins[path]
			if !ok {
				continue
			}
			git := mapValue(c, "git")
			if git == nil || git.Kind != yaml.MappingNode {
				return nil, fmt.Errorf(LockName+": upstream/%s has no git mapping", p.Value)
			}
			if n := mapValue(git, "sha"); n != nil {
				n.Value, n.Tag, n.Style = sha, "!!str", 0
			} else {
				mapAppend(git, "sha", scalar(sha))
			}
			found[path] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(pins)) {
		if !found[p] {
			return nil, fmt.Errorf(LockName+" does not pin upstream/%s", p)
		}
	}
	return encode(doc)
}

// upstreamContents returns the contents list of root's upstream
// directory, creating the directories list, the directory, and the
// contents list as needed.
func upstreamContents(root *yaml.Node, file string) (*yaml.Node, error) {
	dirs := seqValue(root, "directories")
	if dirs.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: directories is not a list", file)
	}
	var up *yaml.Node
	for _, d := range seqItems(dirs) {
		if p := mapValue(d, "path"); p != nil && p.Value == "upstream" {
			up = d
		}
	}
	if up == nil {
		up = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		mapAppend(up, "path", scalar("upstream"))
		dirs.Content = append(dirs.Content, up)
	}
	list := seqValue(up, "contents")
	if list.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: upstream contents is not a list", file)
	}
	return list, nil
}

// seqValue returns m's sequence under key, adding an empty one when the
// key is absent or null (a key whose entries are all commented out, as
// in dotcrate init's sources.yml); replace keeps the null's comments.
func seqValue(m *yaml.Node, key string) *yaml.Node {
	v := mapValue(m, key)
	switch {
	case v == nil:
		mapAppend(m, key, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
		return mapValue(m, key)
	case v.Kind == yaml.ScalarNode && v.Tag == "!!null":
		replace(v, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
	}
	return v
}

// parseMappingDoc parses orig into a document whose root is a mapping,
// creating both when orig holds no document.
func parseMappingDoc(orig []byte, file string) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(orig, &doc); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", file, err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode}
	}
	if len(doc.Content) == 0 {
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("%s: top level is not a mapping", file)
	}
	expandAliases(&doc)
	return &doc, root, nil
}

// expandAliases replaces every alias with a copy of its anchored node
// and drops the anchors. The writers edit nodes in place, so an anchored
// node edited for one entry would otherwise leak into every alias of it,
// or leave an alias whose anchor was replaced away. A saved manifest
// that used anchors therefore spells each shared value out.
func expandAliases(n *yaml.Node) {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		head, line, foot := n.HeadComment, n.LineComment, n.FootComment
		*n = *deepCopy(n.Alias)
		n.HeadComment, n.LineComment, n.FootComment = head, line, foot
	}
	n.Anchor = ""
	for _, c := range n.Content {
		expandAliases(c)
	}
}

func deepCopy(n *yaml.Node) *yaml.Node {
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, k := range n.Content {
		c.Content[i] = deepCopy(k)
	}
	return &c
}

func encode(doc *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if err := e.Encode(doc); err != nil {
		return nil, err
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mapAppend(m *yaml.Node, key string, v *yaml.Node) {
	m.Content = append(m.Content, scalar(key), v)
}

func mapDelete(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = slices.Delete(m.Content, i, i+2)
			return
		}
	}
}

// sortMapping orders a mapping's pairs by key, keeping each pair's
// comments with it.
func sortMapping(m *yaml.Node) {
	type pair struct{ k, v *yaml.Node }
	var pairs []pair
	for i := 0; i+1 < len(m.Content); i += 2 {
		pairs = append(pairs, pair{m.Content[i], m.Content[i+1]})
	}
	slices.SortStableFunc(pairs, func(a, b pair) int { return strings.Compare(a.k.Value, b.k.Value) })
	m.Content = m.Content[:0]
	for _, p := range pairs {
		m.Content = append(m.Content, p.k, p.v)
	}
}

// replace overwrites old's content with n in place, keeping old's
// comments so an edited value keeps its rationale.
func replace(old, n *yaml.Node) {
	head, line, foot := old.HeadComment, old.LineComment, old.FootComment
	*old = *n
	old.HeadComment, old.LineComment, old.FootComment = head, line, foot
}

func seqItems(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}

func scalar(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }

func nullNode() *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"} }

func flowSeq(names []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, s := range names {
		n.Content = append(n.Content, scalar(s))
	}
	return n
}

func sortedCopy(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// readOptional reads repoRoot/file; a missing file is nil, nil.
func readOptional(repoRoot, file string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}
