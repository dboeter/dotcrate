package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/flock"
)

// Search reads the component files anew on every call and keeps no
// index, so it cannot return a hit that an edit, an add or an update
// removed. The limits below bound one call (docs/architecture/facade.md,
// Search).

// SearchField says what part of a component a match is in.
type SearchField string

const (
	SearchName        SearchField = "name"        // the shipped or the installed name
	SearchDescription SearchField = "description" // the frontmatter description
	SearchText        SearchField = "text"        // a line of a text file
)

// SearchView is the result of one search: the components that match, in
// discovery order. Truncated says a limit cut the search, so there can
// be matches it does not list.
type SearchView struct {
	Query     string // as searched, without surrounding space
	Hits      []SearchHit
	Truncated bool
	Skipped   SearchSkipped
}

// SearchHit is one matching component. ID is ComponentView.ID; a
// component that appeared on disk since the session last read the config
// has an ID that Components does not list until Refresh. More says the
// component has more text matches than Matches holds.
type SearchHit struct {
	ID        string
	Type      ComponentType
	Origin    string
	Name      string // as shipped
	Installed string // after the staged overrides
	Matches   []SearchMatch
	More      bool
}

// SearchMatch is one place in a component. A name match has no file: File
// and Path are empty and Line is 0. Excerpt is the matching line, or the
// name, cut to a part around the match; it is raw, so an interface
// escapes it.
type SearchMatch struct {
	Field   SearchField
	File    string // slash-separated, relative to the component; an agent definition's file name
	Path    string // absolute, as File takes it
	Line    int    // 1-based
	Excerpt string
}

// SearchSkipped counts what the search did not read, up to the point
// where a limit stopped it.
type SearchSkipped struct {
	Binary     int // files with a NUL byte
	Large      int // files over the size limit
	NonRegular int // symlinks, junctions, sockets and the like: never followed or opened
	Unreadable int // files, directories or components that could not be read, or changed while being read
	Outside    int // components whose files resolve outside the config directory
}

// searchLimits bounds one search.
type searchLimits struct {
	query            int // bytes of the query
	head             int // bytes of a component's main file read for its description
	file             int // bytes of one text file
	componentBytes   int // bytes read per component
	componentEntries int // directory entries visited per component
	componentMatches int // text matches returned per component
	bytes            int // the same three over the whole search
	entries          int
	matches          int
	time             time.Duration // for the text matches: a slow search keeps other calls and writers waiting
}

var defaultSearchLimits = searchLimits{
	query: 256, head: 64 << 10, file: 1 << 20,
	componentBytes: 8 << 20, componentEntries: 2_000, componentMatches: 10,
	bytes: 64 << 20, entries: 20_000, matches: 500, time: 5 * time.Second,
}

const excerptContext = 60 // runes kept on each side of a match

// Search finds query in the names, the descriptions and the text files
// of every discovered component, selected or not. It matches the query
// literally, ignoring case, within one line. It holds the repo lock
// shared, reads only regular files inside a component's own root, and
// never follows a link. Names and descriptions of all components come
// first, so the limits cut only text matches.
func (s *Session) Search(ctx context.Context, query string) (SearchView, error) {
	return s.search(ctx, query, defaultSearchLimits)
}

func (s *Session) search(ctx context.Context, query string, lim searchLimits) (SearchView, error) {
	query = strings.TrimSpace(query)
	switch {
	case query == "":
		return SearchView{}, errors.New("the search text is empty")
	case len(query) > lim.query:
		return SearchView{}, fmt.Errorf("the search text is longer than %d bytes", lim.query)
	case !utf8.ValidString(query) || strings.ContainsAny(query, "\r\n\x00"):
		return SearchView{}, errors.New("the search text must be one line of valid UTF-8")
	}
	match, err := foldQuery(query)
	if err != nil {
		return SearchView{}, err
	}
	sc := &searcher{ctx: ctx, match: match, lim: lim}
	err = s.withLock(flock.AcquireShared, func() error { return sc.run(s.repo, s.draft.Overrides) })
	if err != nil {
		return SearchView{}, err
	}
	sc.out.Query = query
	return sc.out, nil
}

// searcher is the state of one search.
type searcher struct {
	ctx   context.Context
	match folded
	lim   searchLimits
	out   SearchView

	*configRoot

	bytes, entries, matches int       // used so far
	deadline                time.Time // of the text matches
}

// errSearchFull ends the search: a limit of the whole search is reached.
var errSearchFull = errors.New("search limit reached")

func (sc *searcher) run(repo string, overrides map[string]string) error {
	found, err := components.Discover(repo)
	if err != nil {
		return err
	}
	resolved, err := components.Resolve(found, overrides)
	if err != nil {
		// as recompute lists them: an override that does not resolve is the
		// plan's problem, not the search's
		if resolved, err = components.Resolve(found, nil); err != nil {
			return err
		}
	}
	if sc.configRoot, err = openConfig(repo); err != nil {
		return err
	}
	defer sc.close()

	hits := make([]SearchHit, len(resolved))
	described := make([]int, len(resolved)) // the line of each description match
	readable := make([]bool, len(resolved))
	for i, c := range resolved {
		if err := sc.ctx.Err(); err != nil {
			return err
		}
		hits[i] = SearchHit{ID: componentID(c), Type: typeOf(c.Type), Origin: c.Origin, Name: c.Name, Installed: c.Installed}
		for _, name := range []string{c.Name, c.Installed} {
			if loc := sc.match.re.FindStringIndex(name); loc != nil {
				hits[i].Matches = append(hits[i].Matches, SearchMatch{Field: SearchName, Excerpt: excerpt(name, loc)})
				break
			}
		}
		t, err := sc.open(c)
		if err != nil {
			sc.skip(err)
			continue
		}
		readable[i] = true
		if m, ok := sc.describe(t); ok {
			hits[i].Matches = append(hits[i].Matches, m)
			described[i] = m.Line
		}
		_ = t.root.Close()
	}
	sc.deadline = time.Now().Add(sc.lim.time)
	for i, c := range resolved {
		if !readable[i] {
			continue
		}
		t, err := sc.open(c)
		if err != nil {
			sc.skip(err)
			continue
		}
		t.hit, t.described = &hits[i], described[i]
		err = sc.component(t)
		_ = t.root.Close()
		if errors.Is(err, errSearchFull) {
			sc.out.Truncated = true
			break
		}
		if err != nil {
			return err
		}
	}
	for _, h := range hits {
		if len(h.Matches) > 0 {
			sc.out.Hits = append(sc.out.Hits, h)
		}
	}
	return nil
}

// target is one component opened for reading. For a skill or a hook,
// root is its directory; for an agent definition root is the directory
// that holds it, and main is the only name read there.
type target struct {
	root      *os.Root
	dir       string // root's path, as discovery named it
	main      string
	single    bool
	hit       *SearchHit
	mainInfo  os.FileInfo
	described int // the line of main already reported as the description

	bytes, entries, matches int // used so far
}

var (
	errNonRegular = errors.New("not a regular file")
	errOutside    = errors.New("outside the config directory")
	errLarge      = errors.New("over the size limit")
	errBinary     = errors.New("binary")
)

func (sc *searcher) skip(err error) {
	n := &sc.out.Skipped.Unreadable
	switch {
	case errors.Is(err, errBinary):
		n = &sc.out.Skipped.Binary
	case errors.Is(err, errLarge):
		n = &sc.out.Skipped.Large
	case errors.Is(err, errNonRegular):
		n = &sc.out.Skipped.NonRegular
	case errors.Is(err, errOutside):
		n = &sc.out.Skipped.Outside
	}
	*n++
}

// configRoot opens components inside one config directory, for a reader
// that must not leave it.
type configRoot struct {
	dir  *os.Root // the config directory, resolved
	real string   // its path
}

func openConfig(repo string) (*configRoot, error) {
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(real)
	if err != nil {
		return nil, err
	}
	return &configRoot{dir: dir, real: real}, nil
}

func (r *configRoot) close() { _ = r.dir.Close() }

// open opens the component's root. A type directory may be a link inside
// the config (skills/ in a dotfiles setup); one that leads out of it is
// refused, as Session.File refuses its files. os.Root then keeps every
// later read inside, also when a directory is replaced by a link
// meanwhile.
func (r *configRoot) open(c components.Component) (*target, error) {
	parent, err := filepath.EvalSymlinks(filepath.Dir(c.Path))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(r.real, parent)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errOutside
	}
	in, err := r.dir.OpenRoot(rel)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(c.Path)
	if c.Type == components.Agent {
		return &target{root: in, dir: filepath.Dir(c.Path), main: base, single: true}, nil
	}
	defer func() { _ = in.Close() }()
	want, err := in.Lstat(base)
	if err != nil {
		return nil, err
	}
	if want.Mode().Type() != os.ModeDir {
		return nil, errNonRegular
	}
	root, err := in.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	if got, err := root.Stat("."); err != nil || !os.SameFile(want, got) {
		_ = root.Close()
		return nil, errors.Join(errors.New("replaced while being read"), err)
	}
	main := "SKILL.md"
	if c.Type == components.Hook {
		main = "HOOK.md"
	}
	return &target{root: root, dir: c.Path, main: main}, nil
}

// openRead opens name for reading. A FIFO that replaced the file since
// its check must not block the open; the caller checks what it opened.
func openRead(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|openNonblock, 0)
}

// openAs opens name when it is of the wanted type itself, not a link to
// one, and is still the same file once open.
func openAs(root *os.Root, name string, typ os.FileMode) (*os.File, os.FileInfo, error) {
	want, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if want.Mode().Type() != typ {
		return nil, nil, errNonRegular
	}
	f, err := openRead(root, name)
	if err != nil {
		return nil, nil, err
	}
	if got, err := f.Stat(); err != nil || !os.SameFile(want, got) {
		_ = f.Close()
		return nil, nil, errors.Join(errors.New("replaced while being read"), err)
	}
	return f, want, nil
}

// description reads the component's description from the first head bytes
// of its main file, and returns those bytes with it. The description can
// run over several lines: Text holds it as one. ok is false when the file
// has none or cannot be read.
func (t *target) description(head int) (d components.Description, data []byte, ok bool) {
	f, _, err := openAs(t.root, t.main, 0)
	if err != nil {
		return d, nil, false
	}
	defer func() { _ = f.Close() }()
	data, err = io.ReadAll(io.LimitReader(f, int64(head)))
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return d, nil, false
	}
	if d, ok = components.DescriptionOf(data); !ok {
		return d, nil, false
	}
	d.Text = strings.Join(strings.Fields(d.Text), " ")
	return d, data, true
}

// describe matches the component's description. The text pass reports a
// file it cannot read.
func (sc *searcher) describe(t *target) (SearchMatch, bool) {
	d, data, ok := t.description(sc.lim.head)
	if !ok {
		return SearchMatch{}, false
	}
	// name the line that holds the match, or the key's when none does
	text := d.Text
	loc := sc.match.re.FindStringIndex(text)
	if loc == nil {
		return SearchMatch{}, false
	}
	m := SearchMatch{
		Field: SearchDescription, File: t.main, Path: filepath.Join(t.dir, t.main),
		Line: d.First, Excerpt: excerpt(text, loc),
	}
	lines := strings.Split(string(data), "\n")
	for n := d.First; n <= min(d.Last, len(lines)); n++ {
		line := lines[n-1]
		if n == d.First {
			_, line, _ = strings.Cut(line, ":") // not the key itself
		}
		if sc.match.re.MatchString(line) {
			m.Line = n
			break
		}
	}
	return m, true
}

// errComponentFull ends one component: a limit per component is reached.
var errComponentFull = errors.New("component limit reached")

// component searches the component's files: the main file first, so a
// limit never hides it behind its neighbours, then the rest by path.
func (sc *searcher) component(t *target) error {
	t.mainInfo, _ = t.root.Lstat(t.main)
	err := sc.visit(t, t.main)
	if err == nil && !t.single {
		err = sc.walk(t, ".")
	}
	if errors.Is(err, errComponentFull) {
		sc.out.Truncated = true
		return nil
	}
	return err
}

// proceed returns why the search must stop here, or nil.
func (sc *searcher) proceed() error {
	if err := sc.ctx.Err(); err != nil {
		return err
	}
	if !time.Now().Before(sc.deadline) {
		return errSearchFull
	}
	return nil
}

// walk visits every entry under dir, by name. It reads no more names
// than the limits allow.
func (sc *searcher) walk(t *target, dir string) error {
	f, _, err := openAs(t.root, dir, os.ModeDir)
	if err != nil {
		sc.skip(err)
		return nil
	}
	left := min(sc.lim.componentEntries-t.entries, sc.lim.entries-sc.entries)
	names, err := f.Readdirnames(left + 1)
	_ = f.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		sc.skip(err)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := sc.proceed(); err != nil {
			return err
		}
		if t.entries++; t.entries > sc.lim.componentEntries {
			return errComponentFull
		}
		if sc.entries++; sc.entries > sc.lim.entries {
			return errSearchFull
		}
		rel := path.Join(dir, name)
		fi, err := t.root.Lstat(rel)
		switch {
		case err == nil && t.mainInfo != nil && strings.EqualFold(rel, t.main) && os.SameFile(fi, t.mainInfo):
			// searched already; a case-insensitive file system can list it as skill.md
		case errors.Is(err, fs.ErrNotExist): // gone: nothing to search
		case err != nil:
			sc.skip(err)
		case fi.Mode().Type() == os.ModeDir:
			if err := sc.walk(t, rel); err != nil {
				return err
			}
		default:
			if err := sc.visit(t, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

// visit searches one file. A file it cannot search is counted, not an
// error; an error ends the component or the search.
func (sc *searcher) visit(t *target, name string) error {
	if err := sc.proceed(); err != nil {
		return err
	}
	data, err := sc.read(t, name)
	if errors.Is(err, errComponentFull) || errors.Is(err, errSearchFull) {
		return err
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil // gone, or a component without its main file: nothing to search
	}
	if err != nil {
		sc.skip(err)
		return nil
	}
	find := sc.match.in(data)
	line := 1
	for pos := 0; ; {
		from, to, ok := find(pos)
		if !ok {
			return nil
		}
		// the query holds no line break, so a match lies in one line
		start := pos + bytes.LastIndexByte(data[pos:from], '\n') + 1
		line += bytes.Count(data[pos:start], []byte("\n"))
		end, last := len(data), true
		if i := bytes.IndexByte(data[to:], '\n'); i >= 0 {
			end, last = to+i, false
		}
		if name != t.main || line != t.described {
			if t.matches == sc.lim.componentMatches {
				t.hit.More = true
				return errComponentFull
			}
			if sc.matches == sc.lim.matches {
				t.hit.More = true
				return errSearchFull
			}
			t.matches++
			sc.matches++
			t.hit.Matches = append(t.hit.Matches, SearchMatch{
				Field: SearchText, File: name, Path: filepath.Join(t.dir, filepath.FromSlash(name)), Line: line,
				Excerpt: excerpt(strings.TrimSuffix(string(data[start:end]), "\r"), []int{from - start, to - start}),
			})
		}
		if last {
			return nil
		}
		pos, line = end+1, line+1
	}
}

// read returns a text file's bytes, or why it is not searched.
func (sc *searcher) read(t *target, name string) ([]byte, error) {
	f, fi, err := openAs(t.root, name, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	size := fi.Size()
	if size > int64(sc.lim.file) {
		return nil, errLarge
	}
	if size > int64(sc.lim.componentBytes-t.bytes) {
		return nil, errComponentFull
	}
	if size > int64(sc.lim.bytes-sc.bytes) {
		return nil, errSearchFull
	}
	// a file that grew since is cut off one byte over the limit
	data := bytes.NewBuffer(make([]byte, 0, size+bytes.MinRead))
	if _, err := data.ReadFrom(io.LimitReader(f, int64(sc.lim.file)+1)); err != nil {
		return nil, err
	}
	t.bytes += data.Len()
	sc.bytes += data.Len()
	if data.Len() > sc.lim.file {
		return nil, errLarge
	}
	if bytes.IndexByte(data.Bytes(), 0) >= 0 {
		return nil, errBinary
	}
	return data.Bytes(), nil
}

// excerpt cuts line to the match at loc and excerptContext runes on each
// side, with an ellipsis where it cut.
func excerpt(line string, loc []int) string {
	start, end := loc[0], loc[1]
	for range excerptContext {
		_, n := utf8.DecodeLastRuneInString(line[:start])
		start -= n
		_, n = utf8.DecodeRuneInString(line[end:])
		end += n
	}
	out := strings.TrimSpace(line[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(line) {
		out += "…"
	}
	return out
}
