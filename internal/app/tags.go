package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// Tags are the operator's own words for finding components (ADR 0023).
// They live in tags.yml beside the manifests. Nothing but the views
// below reads them: a plan, a digest, an approval and a selection never
// depend on a tag, and a tags.yml that cannot be read blocks nothing.
const tagsFile = "tags.yml"

const (
	maxTag     = 40 // characters of one tag
	maxTags    = 20 // tags of one component
	tagsHeader = "# tags.yml — your own tags for finding components. They select and install nothing.\n"
)

// maxTagsFile bounds tags.yml, so a file that is no list of tags cannot
// hold up the page.
const maxTagsFile = 256 << 10

// ErrTagsChanged: SetTags refuses because the component's tags changed on
// disk since the session showed them. The session shows the new ones now.
var ErrTagsChanged = errors.New("the tags of this component changed in " + tagsFile + " since they were shown, so nothing was saved")

// TagsView is what tags.yml holds.
type TagsView struct {
	ByID    map[string][]string // sorted tags by component ID; a component without tags has no entry
	Stale   []StaleTags         // entries whose component is gone or renamed, sorted by ID
	Problem string              // why tags.yml cannot be read; no component has tags then
}

// StaleTags is an entry of tags.yml that names no component.
type StaleTags struct {
	ID   string
	Tags []string
}

// tagsRead is one reading of tags.yml.
type tagsRead struct {
	byID map[string][]string
	err  error
}

// Tags reports the tags. Only this call and SetTags read tags.yml, so a
// verb that shows no tags never opens it. The answer stays the same until
// the session reads the component files again. It needs no lock: SetTags
// replaces the file whole.
func (s *Session) Tags() TagsView {
	if s.tags == nil {
		data, err := readTagsFile(s.tagsPath())
		r := tagsRead{err: err}
		if err == nil {
			r.byID, r.err = parseTags(data)
		}
		s.tags = &r
	}
	if s.tags.err != nil {
		return TagsView{Problem: s.tags.err.Error()}
	}
	v := TagsView{ByID: map[string][]string{}}
	known := map[string]bool{}
	for _, c := range s.resolved {
		known[componentID(c)] = true
	}
	for id, tags := range s.tags.byID {
		switch {
		case len(tags) == 0:
		case known[id]:
			v.ByID[id] = slices.Clone(tags)
		default:
			v.Stale = append(v.Stale, StaleTags{ID: id, Tags: slices.Clone(tags)})
		}
	}
	slices.SortFunc(v.Stale, func(a, b StaleTags) int { return strings.Compare(a.ID, b.ID) })
	return v
}

// SetTags replaces the tags of the component with this ID and writes
// tags.yml at once: it is not a staged edit. No tags removes the entry,
// which is the only change a stale entry takes. It refuses with
// ErrTagsChanged when the entry on disk is not the one Tags showed.
func (s *Session) SetTags(id string, tags []string) error {
	want, err := cleanTags(tags)
	if err != nil {
		return err
	}
	return s.withLock(flock.Acquire, func() error {
		orig, err := readTagsFile(s.tagsPath())
		var have map[string][]string
		if err == nil {
			have, err = parseTags(orig)
		}
		shown := s.tags
		s.tags = &tagsRead{byID: have, err: err}
		if err != nil {
			return fmt.Errorf("%w; correct the file first", err)
		}
		if len(want) > 0 && !s.discovered(id) {
			return fmt.Errorf("no component %q", id)
		}
		if slices.Equal(have[id], want) {
			return nil
		}
		if shown != nil && !slices.Equal(have[id], shown.byID[id]) {
			return ErrTagsChanged
		}
		next, err := editTags(orig, id, want)
		if err != nil {
			return err
		}
		if len(next) > maxTagsFile {
			return errTagsSize
		}
		if have, err = parseTags(next); err != nil {
			return err
		}
		if err := atomicWrite(s.tagsPath(), next); err != nil {
			return err
		}
		s.tags = &tagsRead{byID: have}
		return nil
	})
}

func (s *Session) tagsPath() string { return filepath.Join(s.repo, tagsFile) }

var errTagsSize = fmt.Errorf("%s is larger than %d KiB", tagsFile, maxTagsFile>>10)

// readTagsFile reads tags.yml, or the file it links to; an absent one is
// empty. It never waits for a FIFO and reads no device.
func readTagsFile(path string) ([]byte, error) {
	f, err := core.OpenRead(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", tagsFile)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxTagsFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTagsFile {
		return nil, errTagsSize
	}
	return data, nil
}

func (s *Session) discovered(id string) bool {
	for _, c := range s.resolved {
		if componentID(c) == id {
			return true
		}
	}
	return false
}

// endMarker finds a document end marker with anything but space after it.
// The decoder skips a comment there, so it does not report one.
var endMarker = regexp.MustCompile(`(?m)^\.\.\.(?:[ \t]*\r?\n)+[ \t]*[^\s]|^\.\.\.[ \t]+[^\s]`)

// parseTags returns the cleaned tags by component ID.
func parseTags(data []byte) (map[string][]string, error) {
	var file struct {
		Tags map[string][]string `yaml:"tags"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&file); err != nil && err != io.EOF {
		return nil, fmt.Errorf("%s: %w", tagsFile, err)
	}
	// an edit would drop what follows, and nothing reads it
	if err := dec.Decode(new(yaml.Node)); err != io.EOF || endMarker.Match(data) {
		return nil, fmt.Errorf("%s: there is content after the first YAML document (after a line --- or ...)", tagsFile)
	}
	out := make(map[string][]string, len(file.Tags))
	for id, tags := range file.Tags {
		clean, err := cleanTags(tags)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", tagsFile, textfmt.EscapeLine(id), err)
		}
		out[id] = clean
	}
	return out, nil
}

// cleanTags gives tags the one form they are compared in: lower case,
// without surrounding space, sorted, each once.
func cleanTags(tags []string) ([]string, error) {
	out := []string{}
	for _, t := range tags {
		valid := utf8.ValidString(t) // ToLower would replace the bytes that are not
		t = strings.ToLower(strings.TrimSpace(t))
		switch {
		case t == "":
			return nil, errors.New("a tag is empty")
		case !valid || utf8.RuneCountInString(t) > maxTag:
			return nil, fmt.Errorf("tag %q is longer than %d characters or not valid UTF-8", t, maxTag)
		case strings.ContainsFunc(t, func(r rune) bool { return r == ',' || !unicode.IsPrint(r) }):
			return nil, fmt.Errorf("tag %q has a comma or a character that does not print", t)
		case textfmt.EscapeLine(t) != t:
			// a page shows it escaped and would save the escape
			return nil, fmt.Errorf("tag %q has a hidden character, as some emoji do: leave that character out", textfmt.EscapeLine(t))
		}
		out = append(out, t)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > maxTags {
		return nil, fmt.Errorf("a component takes at most %d tags", maxTags)
	}
	return out, nil
}

// editTags sets one entry in the bytes of tags.yml. It keeps the other
// entries, the line endings and the comments, except one beside a tag that
// goes. A file whose other entries would change (an alias that loses its
// anchor) is refused.
func editTags(orig []byte, id string, tags []string) ([]byte, error) {
	want, err := parseTags(orig)
	if err != nil {
		return nil, err
	}
	crlf := bytes.Contains(orig, []byte("\r\n"))
	orig = bytes.ReplaceAll(orig, []byte("\r\n"), []byte("\n"))
	var doc yaml.Node
	if err := yaml.Unmarshal(orig, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		// absent, empty or only comments
		if len(bytes.TrimSpace(orig)) == 0 {
			orig = []byte(tagsHeader)
		}
		doc = yaml.Node{}
		if err := yaml.Unmarshal(append(bytes.TrimRight(orig, "\n"), "\ntags: {}\n"...), &doc); err != nil {
			return nil, err
		}
	}
	entries := mapValue(doc.Content[0], "tags")
	if entries.Kind != yaml.MappingNode {
		*entries = yaml.Node{Kind: yaml.MappingNode}
	}
	entries.Style = 0
	if len(tags) == 0 {
		delete(want, id)
		removeEntry(entries, id)
	} else {
		want[id] = tags
		setList(mapValue(entries, id), tags)
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	err = enc.Encode(&doc)
	if err := errors.Join(err, enc.Close()); err != nil {
		return nil, err
	}
	got, err := parseTags(out.Bytes())
	if err != nil || !sameTags(got, want) {
		return nil, fmt.Errorf("%s cannot be edited without changing other entries; edit it by hand", tagsFile)
	}
	if crlf {
		return bytes.ReplaceAll(out.Bytes(), []byte("\n"), []byte("\r\n")), nil
	}
	return out.Bytes(), nil
}

// removeEntry drops id and hands the comment above it to the next entry,
// or puts it below the last one.
func removeEntry(entries *yaml.Node, id string) {
	for i := 0; i+1 < len(entries.Content); i += 2 {
		key := entries.Content[i]
		if key.Value != id {
			continue
		}
		entries.Content = slices.Delete(entries.Content, i, i+2)
		switch {
		case i < len(entries.Content):
			next := entries.Content[i]
			next.HeadComment = joinComments(key.HeadComment, next.HeadComment)
		case i > 0:
			prev := entries.Content[i-2]
			prev.FootComment = joinComments(prev.FootComment, key.HeadComment)
		}
		return
	}
}

func joinComments(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "\n" + b
}

// setList makes list hold tags. A tag that stays keeps its node, and so
// the comments beside it.
func setList(list *yaml.Node, tags []string) {
	if list.Kind != yaml.SequenceNode {
		*list = yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, LineComment: list.LineComment}
	}
	old := map[string]*yaml.Node{}
	for _, n := range list.Content {
		if clean, err := cleanTags([]string{n.Value}); err == nil && n.Kind == yaml.ScalarNode {
			old[clean[0]] = n
		}
	}
	list.Content = nil
	for _, t := range tags {
		n := old[t]
		if n == nil {
			n = &yaml.Node{}
			n.SetString(t)
		}
		list.Content = append(list.Content, n)
	}
}

func sameTags(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for id, tags := range a {
		other, ok := b[id]
		if !ok || !slices.Equal(tags, other) {
			return false
		}
	}
	return true
}

// mapValue returns the value of key in m, added when absent.
func mapValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	var k yaml.Node
	k.SetString(key)
	v := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
	m.Content = append(m.Content, &k, v)
	return v
}
