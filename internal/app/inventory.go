package app

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/vet"
)

// InventoryState is what the inventory could establish about a location,
// a component or a file. Everything but FoundOK and FoundAbsent comes
// with a Reason.
type InventoryState string

const (
	// FoundOK: read in full, in a form DotCrate manages.
	FoundOK InventoryState = "ok"
	// FoundAbsent: nothing is there. Only a location reads absent.
	FoundAbsent InventoryState = "absent"
	// FoundLinked: a symlink (or a Windows junction) stands at the path
	// or, for a location, at a directory above it. It was not followed.
	FoundLinked InventoryState = "linked"
	// FoundUnreadable: it exists, but reading it failed.
	FoundUnreadable InventoryState = "unreadable"
	// FoundUnsupported: it is not in a form DotCrate manages.
	FoundUnsupported InventoryState = "unsupported"
	// FoundExcluded: its name says credentials, caches, sessions, history
	// or tool-managed files, so it was not opened.
	FoundExcluded InventoryState = "excluded"
	// FoundTooLarge: over one of the inventory's limits (inventoryLimits),
	// so it was not taken in. Never a matter of one file's size, except
	// for a settings file, which must be parsed.
	FoundTooLarge InventoryState = "too-large"
	// FoundIncomplete: a component that was read except for some entries,
	// which its Files name. Only a component reads incomplete.
	FoundIncomplete InventoryState = "incomplete"
)

// Ownership says whether DotCrate placed something, as far as its
// install records prove it.
type Ownership string

const (
	// OwnerManaged: DotCrate placed it and it is unchanged since.
	OwnerManaged = Ownership(core.OwnershipManaged)
	// OwnerUnmanaged: DotCrate has no record of placing it.
	OwnerUnmanaged = Ownership(core.OwnershipUnmanaged)
	// OwnerUncertain: it is a link, was not read, changed since DotCrate
	// placed it, lost a file or key DotCrate placed, or the install
	// records cannot be read.
	OwnerUncertain = Ownership(core.OwnershipUncertain)
	// OwnerMixed: DotCrate placed part of it.
	OwnerMixed Ownership = "mixed"
)

// InventoryView is what stands at the runtimes' known configuration
// paths under Home.
type InventoryView struct {
	Home string
	// RecordsError is why DotCrate's install records could not be read;
	// every Ownership is then OwnerUncertain.
	RecordsError string
	Runtimes     []InventoryRuntime // sorted by name
	// Common is the skills directory that several runtimes read and that
	// DotCrate never installs into (adapters.CommonSkills).
	Common InventoryLocation
}

// CommonPlace is what an import calls the common skills directory, where
// it names a runtime for any other copy.
const CommonPlace = "common"

// places are the runtimes and, last, the common skills directory, unless
// the scan was for another kind of component.
func (v InventoryView) places() []InventoryRuntime {
	if v.Common.Kind == "" {
		return v.Runtimes
	}
	return append(slices.Clip(v.Runtimes), InventoryRuntime{Name: CommonPlace, Locations: []InventoryLocation{v.Common}})
}

// InventoryRuntime is one runtime's locations.
type InventoryRuntime struct {
	Name string
	// Installed: its marker exists under Home, or a link stands on the
	// marker's path. Locations are reported either way.
	Installed bool
	Locations []InventoryLocation
}

// InventoryLocation is one known path. Kind is a ComponentType
// ("skills", "agents", "hooks"), or "instructions", "settings",
// "hook-registration" or "commands".
type InventoryLocation struct {
	Kind   string
	Path   string
	State  InventoryState
	Reason string
	Link   string // FoundLinked: the link, at Path or above it
	Target string // FoundLinked: where Link points, as written
	// Translated: the runtime keeps these components, or this instruction
	// file, in another form than a config does, so importing one needs a
	// conversion.
	Translated bool
	Items      []InventoryItem // in name order; empty unless State is FoundOK

	entry string // adapters.Location.Entry
}

// InventoryItem is one component, or the one file of a location that is
// a file.
type InventoryItem struct {
	Name string // the installed name
	Path string
	// Spelled is the entry's real name when it differs from the one asked
	// for only in upper and lower case.
	Spelled         string
	State           InventoryState
	Reason          string
	Target          string // FoundLinked: where it points, as written
	Ownership       Ownership
	OwnershipReason string
	// Digest covers the paths and content of all files, computed as an
	// approval digest is. Empty unless State is FoundOK.
	Digest string
	Files  []InventoryFile // in path order; empty when the item was not opened
	Keys   []InventoryKey  // a settings or registration file's keys
}

// InventoryFile is one entry of a component. A directory has one only
// when it was not read.
type InventoryFile struct {
	Path      string // slash-separated, relative to the component; a single-file component's file name
	State     InventoryState
	Reason    string
	Target    string // FoundLinked: where it points, as written
	Ownership Ownership
	Size      int64 // FoundOK only, as are Mode and SHA256
	Mode      fs.FileMode
	SHA256    string
}

// InventoryKey is one path of a settings file. The inventory never
// returns a value, since settings may hold secrets.
type InventoryKey struct {
	Pointer   string // JSON Pointer
	Owner     string // the runtime DotCrate wrote it for; empty when unmanaged
	Ownership Ownership
	Machine   bool // the runtime keeps it per machine; a config may not own it
}

// Inventory reports what stands at every runtime's known configuration
// paths under home, and what DotCrate placed there. It needs no config.
//
// It only reads: it writes nothing, takes no lock (that would create the
// lock file), runs nothing it finds and follows no symlink below home,
// except to DotCrate's own install records, which core reads that way.
// It looks only at the paths the adapters name, never at a runtime's
// whole directory. What it cannot read it reports and goes on. The
// result is a snapshot: whoever acts on it compares the digests again.
//
// Files are hashed as a stream, so a large one costs time and no memory,
// and ctx is checked between chunks. inventoryLimits bounds the rest.
// Parsing one settings file does not stop for ctx.
//
// The error is for a home that is no directory and for an ended ctx.
func Inventory(ctx context.Context, home string) (InventoryView, error) {
	return inventoryWithin(ctx, home, defaultLimits)
}

var defaultLimits = inventoryLimits{
	settings: 1 << 20, toml: 256 << 10, location: 10_000, component: 10_000, total: 100_000,
}

// inventoryLimits bound what one inventory holds in memory. Whatever is
// over a limit is reported FoundTooLarge.
type inventoryLimits struct {
	settings  int64 // bytes of a settings file, which is parsed
	toml      int64 // the same for TOML, whose parse time grows with the square of the number of tables
	location  int   // entries directly in a location
	component int   // files and directories in one component
	total     int   // files and directories in all components together
}

func inventoryWithin(ctx context.Context, home string, limits inventoryLimits) (InventoryView, error) {
	return inventoryOf(ctx, home, limits, nil)
}

func inventoryOf(ctx context.Context, home string, limits inventoryLimits, only *onlyName) (InventoryView, error) {
	home = filepath.Clean(home)
	if !filepath.IsAbs(home) {
		return InventoryView{}, fmt.Errorf("home %q is not an absolute path", home)
	}
	if fi, err := os.Stat(home); err != nil {
		return InventoryView{}, err
	} else if !fi.IsDir() {
		return InventoryView{}, fmt.Errorf("home %s is not a directory", home)
	}
	s := &scanner{ctx: ctx, home: home, limits: limits, only: only, buf: make([]byte, 64<<10)}
	view := InventoryView{Home: home}
	s.owned, s.recordsErr = core.ReadOwned(home)
	if s.recordsErr != nil {
		view.RecordsError = s.recordsErr.Error()
	}
	for _, rt := range adapters.Runtimes() {
		marker := s.locate(filepath.Join(home, rt.Marker))
		out := InventoryRuntime{Name: rt.Name, Installed: marker.state == FoundOK || marker.state == FoundLinked}
		for _, l := range rt.Locations(home) {
			if s.only != nil && l.Kind != s.only.kind {
				continue
			}
			out.Locations = append(out.Locations, s.location(l))
		}
		if err := ctx.Err(); err != nil {
			return InventoryView{}, err
		}
		view.Runtimes = append(view.Runtimes, out)
	}
	if common := adapters.CommonSkills(home); s.only == nil || s.only.kind == common.Kind {
		view.Common = s.location(common)
	}
	if err := ctx.Err(); err != nil {
		return InventoryView{}, err
	}
	return view, nil
}

type scanner struct {
	ctx        context.Context
	home       string
	owned      core.Owned
	recordsErr error
	limits     inventoryLimits
	only       *onlyName // nil scans every component
	taken      int       // entries of all components so far
	buf        []byte    // the one read buffer
}

// onlyName limits a scan to the components of one kind with one name. The
// locations are still listed and checked in full.
type onlyName struct {
	kind adapters.LocationKind
	name string
}

// place is what stands at a path, found without following a link.
type place struct {
	state        InventoryState // FoundOK, FoundAbsent, FoundLinked, FoundUnreadable or FoundUnsupported
	reason       string
	link, target string
	info         fs.FileInfo
}

// locate checks every step from home down to p, so a linked parent
// directory is found before anything behind it is touched. home itself
// may be a link, as core allows.
func (s *scanner) locate(p string) place {
	rel, err := filepath.Rel(s.home, p)
	if err != nil {
		return place{state: FoundUnreadable, reason: err.Error()}
	}
	segs := strings.Split(rel, string(filepath.Separator))
	cur := s.home
	for i, seg := range segs {
		cur = filepath.Join(cur, seg)
		at := lstat(cur)
		if at.state != FoundOK {
			return at
		}
		if i == len(segs)-1 {
			return at
		}
		if !at.info.IsDir() {
			return place{state: FoundUnsupported, reason: cur + " is not a directory"}
		}
	}
	return place{state: FoundAbsent}
}

// lstat is what stands at p alone.
func lstat(p string) place {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return place{state: FoundAbsent}
	}
	if err != nil {
		return place{state: FoundUnreadable, reason: err.Error()}
	}
	// Go gives a Windows junction ModeIrregular, not ModeSymlink
	if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		target, err := os.Readlink(p)
		if err == nil || fi.Mode()&fs.ModeSymlink != 0 {
			return place{state: FoundLinked, reason: p + " is a link and was not followed", link: p, target: target}
		}
	}
	return place{state: FoundOK, info: fi}
}

// openSame opens p and checks that it is still the file or directory
// info describes, and that p still leads there without a link, so a link
// put at p or at a directory above it in between is not read.
func (s *scanner) openSame(p string, info fs.FileInfo) (*os.File, error) {
	f, err := core.OpenRead(p) // p may have become a FIFO since
	if err != nil {
		return nil, err
	}
	now, err := f.Stat()
	// the type too: a new FIFO can reuse the inode of a removed file
	if err == nil && (!os.SameFile(info, now) || info.Mode().Type() != now.Mode().Type() || !s.still(p, now)) {
		err = fmt.Errorf("%s was replaced while it was read", p)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// still reports whether p leads to the file info describes, with no link
// from home down.
func (s *scanner) still(p string, info fs.FileInfo) bool {
	at := s.locate(p)
	return at.state == FoundOK && os.SameFile(at.info, info)
}

// errTooMany is readDir's answer for a directory over the limit.
var errTooMany = errors.New("too many entries")

// readDir lists p's entry names, sorted, or fails with errTooMany when
// there are more than limit. On another error it still returns the names
// it got.
func (s *scanner) readDir(p string, info fs.FileInfo, limit int) ([]string, error) {
	f, err := s.openSame(p, info)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var names []string
	for {
		if err := s.ctx.Err(); err != nil {
			return nil, err
		}
		batch, err := f.Readdirnames(1024)
		names = append(names, batch...)
		if len(names) > limit {
			return nil, errTooMany
		}
		if err != nil {
			slices.Sort(names)
			if err == io.EOF {
				err = nil
			}
			return names, err
		}
	}
}

// stream copies the regular file at p to w in chunks and fails unless it
// is exactly the size info says: the digest needs the size first, and a
// file that grows must not be read forever.
func (s *scanner) stream(w io.Writer, p string, info fs.FileInfo) error {
	f, err := s.openSame(p, info)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var n int64
	for n <= info.Size() {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		k, err := f.Read(s.buf)
		n += int64(k)
		if _, werr := w.Write(s.buf[:k]); werr != nil {
			return werr
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if n != info.Size() {
		return fmt.Errorf("%s changed while it was read", p)
	}
	return nil
}

// toolDirs are directories tools manage inside a component's directory:
// caches, installed dependencies, and git's, whose config may hold a
// credential.
var toolDirs = []string{".git", "node_modules", "__pycache__", ".venv"}

// excluded returns why p is left unopened, or "".
func (s *scanner) excluded(p string) string {
	if base := strings.ToLower(filepath.Base(p)); slices.Contains(toolDirs, base) {
		return fmt.Sprintf("%q holds files a tool manages", base)
	}
	return core.SecretShaped(s.home, p)
}

const recordsUnread = "DotCrate's install records cannot be read"

// unread is the ownership of p when its content was not compared.
func (s *scanner) unread(p string) (Ownership, string) {
	switch {
	case s.recordsErr != nil:
		return OwnerUncertain, recordsUnread
	case len(s.owned.Placed(p)) > 0:
		return OwnerUncertain, "DotCrate placed files here, but the content was not compared with its records"
	}
	return OwnerUnmanaged, ""
}

func (s *scanner) fileOwner(p, sum string) (Ownership, string) {
	if s.recordsErr != nil {
		return OwnerUncertain, recordsUnread
	}
	o, why := s.owned.File(p, sum)
	return Ownership(o), why
}

const linkOwner = "DotCrate places no links, so another tool or the user manages this one"

func (s *scanner) location(l adapters.Location) InventoryLocation {
	at := s.locate(l.Path)
	out := InventoryLocation{
		Kind: string(l.Kind), Path: l.Path, Translated: l.Translated, entry: l.Entry,
		State: at.state, Reason: at.reason, Link: at.link, Target: at.target,
	}
	switch {
	case at.state != FoundOK:
	case l.Unsupported != "":
		out.State, out.Reason = FoundUnsupported, l.Unsupported
	case !l.Directory():
		if !at.info.Mode().IsRegular() {
			out.State, out.Reason = FoundUnsupported, l.Path+" is not a regular file"
			break
		}
		it := s.single(l, filepath.Base(l.Path), l.Path, at.info)
		out.Items = []InventoryItem{it}
	case !at.info.IsDir():
		out.State, out.Reason = FoundUnsupported, l.Path+" is not a directory"
	default:
		names, err := s.readDir(l.Path, at.info, s.limits.location)
		if errors.Is(err, errTooMany) {
			out.State, out.Reason = FoundTooLarge, fmt.Sprintf("%s holds more than %d entries", l.Path, s.limits.location)
			break
		}
		if err != nil {
			out.State, out.Reason = FoundUnreadable, err.Error()
			break
		}
		for _, n := range names {
			if s.ctx.Err() != nil {
				break // Inventory returns the error
			}
			if s.only != nil && n != l.EntryBase(s.only.name) {
				// a file system that ignores case leads both names to one entry
				want := l.EntryBase(s.only.name)
				if strings.EqualFold(n, want) && !slices.Contains(names, want) && sameEntry(filepath.Join(l.Path, n), filepath.Join(l.Path, want)) {
					it := s.entry(l, want)
					it.Spelled = n
					out.Items = append(out.Items, it)
				}
				continue
			}
			out.Items = append(out.Items, s.entry(l, n))
		}
		if !s.still(l.Path, at.info) { // what was looked at may lie elsewhere
			out.State, out.Reason, out.Items = FoundUnreadable, l.Path+" was replaced while it was read", nil
		}
	}
	return out
}

func sameEntry(a, b string) bool {
	fa, aerr := os.Lstat(a)
	fb, berr := os.Lstat(b)
	return aerr == nil && berr == nil && os.SameFile(fa, fb)
}

// entry reads one entry of a location that is a directory of components.
func (s *scanner) entry(l adapters.Location, base string) InventoryItem {
	p := filepath.Join(l.Path, base)
	name, file, shaped := l.EntryName(base)
	if !shaped {
		name = base
	}
	it := InventoryItem{Name: name, Path: p}
	closed := func(state InventoryState, reason string) InventoryItem {
		it.State, it.Reason = state, reason
		it.Ownership, it.OwnershipReason = s.unread(p)
		return it
	}
	if why := s.excluded(p); why != "" {
		return closed(FoundExcluded, why)
	}
	at := lstat(p)
	switch at.state {
	case FoundOK:
	case FoundLinked:
		it.State, it.Reason, it.Target = FoundLinked, at.reason, at.target
		it.Ownership, it.OwnershipReason = OwnerUncertain, linkOwner
		return it
	case FoundAbsent:
		return closed(FoundUnreadable, "it disappeared while the directory was read")
	default:
		return closed(at.state, at.reason)
	}
	switch {
	case !shaped, file == "" && !at.info.Mode().IsRegular():
		return closed(FoundUnsupported, "not a "+strings.TrimPrefix(l.Entry, "*")+" file")
	case file == "":
		return s.single(l, name, p, at.info)
	case !at.info.IsDir():
		return closed(FoundUnsupported, "not a directory holding "+file)
	}
	switch main := lstat(filepath.Join(p, file)); main.state {
	case FoundAbsent:
		return closed(FoundUnsupported, "the directory holds no "+file)
	case FoundUnreadable:
		return closed(FoundUnreadable, main.reason)
	case FoundOK:
		if !main.info.Mode().IsRegular() {
			return closed(FoundUnsupported, file+" is not a regular file")
		}
	}
	return s.tree(it, at.info)
}

// single reads a component or location that is one regular file.
func (s *scanner) single(l adapters.Location, name, p string, info fs.FileInfo) InventoryItem {
	it := InventoryItem{Name: name, Path: p, State: FoundOK}
	digest := vet.NewDigester()
	var content bytes.Buffer // a settings file within the limit
	var keep io.Writer = digest
	limit := s.limits.settings
	if l.Format == core.FormatTOML {
		limit = s.limits.toml
	}
	parse := l.Format != "" && info.Size() <= limit
	if parse {
		keep = io.MultiWriter(digest, &content)
	}
	digest.Next(filepath.Base(p), info.Size())
	f := s.file(keep, p, filepath.Base(p), info)
	it.Files = []InventoryFile{f}
	if f.State != FoundOK {
		it.State, it.Reason, it.Files = f.State, f.Reason, nil
		it.Ownership, it.OwnershipReason = s.unread(p)
		return it
	}
	it.Digest = digest.Sum()
	if l.Format == "" {
		it.Ownership, it.OwnershipReason = s.fileOwner(p, f.SHA256)
		return it
	}
	unparsed := func(state InventoryState, reason string) InventoryItem {
		it.State, it.Reason, it.Digest = state, reason, ""
		it.Ownership, it.OwnershipReason = s.unread(p)
		it.Files[0].Ownership = it.Ownership
		return it
	}
	if !parse {
		return unparsed(FoundTooLarge, fmt.Sprintf("a settings file over %d bytes is not parsed", limit))
	}
	keys, gone, err := s.owned.Keys(p, content.Bytes(), l.Format)
	if err != nil {
		return unparsed(FoundUnsupported, "DotCrate cannot merge into it: "+err.Error())
	}
	owners := map[Ownership]bool{}
	for _, k := range keys {
		top, _, _ := strings.Cut(strings.TrimPrefix(k.Pointer, "/"), "/")
		key := InventoryKey{Pointer: k.Pointer, Owner: k.Owner, Ownership: Ownership(k.Ownership), Machine: slices.Contains(l.MachineKeys, top)}
		if s.recordsErr != nil {
			key.Ownership = OwnerUncertain
		}
		owners[key.Ownership] = true
		it.Keys = append(it.Keys, key)
	}
	it.Ownership = combine(owners)
	switch {
	case s.recordsErr != nil:
		it.Ownership, it.OwnershipReason = OwnerUncertain, recordsUnread
	case len(gone) > 0:
		it.Ownership, it.OwnershipReason = OwnerUncertain, "DotCrate wrote the key "+gone[0]+", which is gone"
	case it.Ownership == OwnerUncertain:
		it.OwnershipReason = "a key DotCrate wrote changed since"
	}
	it.Files[0].Ownership = it.Ownership
	return it
}

// file hashes one regular file and copies its content to w.
func (s *scanner) file(w io.Writer, p, rel string, info fs.FileInfo) InventoryFile {
	f := InventoryFile{Path: rel, State: FoundOK}
	h := sha256.New()
	if err := s.stream(io.MultiWriter(h, w), p, info); err != nil {
		f.State, f.Reason = FoundUnreadable, err.Error()
		f.Ownership, _ = s.unread(p)
		return f
	}
	f.Size, f.Mode, f.SHA256 = info.Size(), info.Mode(), hex.EncodeToString(h.Sum(nil))
	f.Ownership, _ = s.fileOwner(p, f.SHA256)
	return f
}

// tree reads a component that is a directory: first every entry's name
// and kind, then the files in the order the digest needs.
func (s *scanner) tree(it InventoryItem, info fs.FileInfo) InventoryItem {
	type found struct {
		InventoryFile
		path string
		info fs.FileInfo // a regular file still to read
	}
	var all []found
	seen := map[string]bool{}
	limit, why := s.limits.component, "the component holds"
	if left := s.limits.total - s.taken; left < limit {
		limit, why = s.limits.total, "the components so far hold"
	}
	room := func() int { return min(s.limits.component-len(seen), s.limits.total-s.taken-len(seen)) }
	var walk func(dir, rel string, info fs.FileInfo) error
	walk = func(dir, rel string, info fs.FileInfo) error {
		add := func(p, r string, f InventoryFile) {
			f.Path = r
			if f.Ownership == "" {
				f.Ownership, _ = s.unread(p)
			}
			all = append(all, found{InventoryFile: f, path: p})
		}
		names, err := s.readDir(dir, info, room())
		if errors.Is(err, errTooMany) {
			return err
		}
		if err != nil {
			add(dir, cmp.Or(rel, "."), InventoryFile{State: FoundUnreadable, Reason: err.Error()})
		}
		// every name counts before any subdirectory is opened
		for _, n := range names {
			seen[filepath.Join(dir, n)] = true
		}
		for _, n := range names {
			if err := s.ctx.Err(); err != nil {
				return err
			}
			p, r := filepath.Join(dir, n), path.Join(rel, n)
			if why := s.excluded(p); why != "" {
				add(p, r, InventoryFile{State: FoundExcluded, Reason: why})
				continue
			}
			switch at := lstat(p); {
			case at.state == FoundAbsent:
				add(p, r, InventoryFile{State: FoundUnreadable, Reason: "it disappeared while the directory was read"})
			case at.state == FoundLinked:
				add(p, r, InventoryFile{State: FoundLinked, Reason: at.reason, Target: at.target, Ownership: OwnerUncertain})
			case at.state != FoundOK:
				add(p, r, InventoryFile{State: at.state, Reason: at.reason})
			case at.info.IsDir():
				if err := walk(p, r, at.info); err != nil {
					return err
				}
			case at.info.Mode().IsRegular():
				all = append(all, found{InventoryFile: InventoryFile{Path: r}, path: p, info: at.info})
			default:
				add(p, r, InventoryFile{State: FoundUnsupported, Reason: "neither a file nor a directory"})
			}
		}
		return nil
	}
	if err := walk(it.Path, "", info); err != nil {
		it.State, it.Reason = FoundTooLarge, fmt.Sprintf("%s more than %d files and directories", why, limit)
		if !errors.Is(err, errTooMany) {
			it.State, it.Reason = FoundUnreadable, err.Error() // ctx ended
		}
		it.Ownership, it.OwnershipReason = s.unread(it.Path)
		return it
	}
	s.taken += len(seen)
	slices.SortStableFunc(all, func(a, b found) int { return strings.Compare(a.Path, b.Path) })
	digest := vet.NewDigester()
	for _, f := range all {
		if f.info != nil {
			digest.Next(f.Path, f.info.Size())
			f.InventoryFile = s.file(digest, f.path, f.Path, f.info)
		}
		it.Files = append(it.Files, f.InventoryFile)
		if s.ctx.Err() != nil {
			break // Inventory returns the error
		}
	}

	owners := map[Ownership]bool{}
	var left []InventoryFile
	for _, f := range it.Files {
		owners[f.Ownership] = true
		if f.State != FoundOK {
			left = append(left, f)
		}
	}
	it.State = FoundOK
	if len(left) > 0 {
		it.State = FoundIncomplete
		it.Reason = fmt.Sprintf("%d of its entries could not be taken in, first %s: %s", len(left), left[0].Path, left[0].Reason)
	} else {
		it.Digest = digest.Sum()
	}
	it.Ownership = combine(owners)
	switch {
	case s.recordsErr != nil:
		it.OwnershipReason = recordsUnread
	case it.Ownership == OwnerUncertain && len(left) == 0:
		it.OwnershipReason = "DotCrate placed it, and a file in it changed since"
	case it.Ownership == OwnerUncertain:
		it.OwnershipReason = "an entry is a link, was not read, or changed since DotCrate placed it"
	default:
		for _, p := range s.owned.Placed(it.Path) {
			if !seen[p] {
				it.Ownership, it.OwnershipReason = OwnerUncertain, "DotCrate placed "+p+", which is gone"
				break
			}
		}
	}
	return it
}

// combine is the ownership of a whole from its parts'.
func combine(parts map[Ownership]bool) Ownership {
	switch {
	case parts[OwnerUncertain]:
		return OwnerUncertain
	case parts[OwnerManaged] && parts[OwnerUnmanaged]:
		return OwnerMixed
	case parts[OwnerManaged]:
		return OwnerManaged
	}
	return OwnerUnmanaged
}
