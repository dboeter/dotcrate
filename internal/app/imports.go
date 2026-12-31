package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

// ImportListing is what an import could start from: the components that
// stand in the runtimes' directories, grouped by type and name.
type ImportListing struct {
	// RecordsError is why DotCrate's install records could not be read;
	// nothing can be imported then, since no ownership is known.
	RecordsError string
	Components   []ImportComponent // in components.Types order, then by name
	// Managed names the components left out of Components because DotCrate
	// placed every copy of them and the copies are unchanged, as type/name.
	Managed []string
	// Notes are what stands there and is no component: it needs a step by
	// hand, or another installer manages it.
	Notes []ImportNote
	// Add is where to add the skills from that npx skills installed and the
	// config does not have yet.
	Add []ImportSource
	// Handover are the skills that the config has and npx skills manages
	// too. Two installers must not write to one path.
	Handover []ImportHandover
	// Waits is what makes install refuse to run also without the links of
	// npx skills. Until it is solved, a skill that leaves npx skills is
	// gone. Set only with a Handover.
	Waits []Need
	// NpxUnread are the directories where npx skills can delete a copy that
	// this listing did not compare. Set only with a Handover.
	NpxUnread []string
	// NpxError is why the list of npx skills could not be read.
	NpxError string
}

// ImportComponent is every copy of one component: one type and one name.
// Two copies are the same variant only when all their files are equal.
type ImportComponent struct {
	Type     ComponentType
	Name     string
	Copies   []ImportCopy // by runtime name
	Variants int          // how many different contents were read
	Config   *ImportConfig
	Npx      *NpxOrigin // set for a skill that npx skills lists as its own
}

// ImportCopy is one copy with where it came from.
type ImportCopy struct {
	Runtime string // or CommonPlace
	InventoryItem
	// SameAs is CommonPlace for a link that leads to the copy there. It then
	// has that copy's Variant.
	SameAs string
	// InTheWay: install refuses to run because of this link.
	InTheWay bool
	// Variant numbers the content, from 1 in runtime order. Equal trees
	// share a number, and so does a translated copy that is exactly what
	// install writes from that variant. 0: the content is unknown, or is
	// a translation of no variant.
	Variant int
	// Differs says, file by file, how the copy differs from the first one of
	// variant 1. A copy of variant 1 can differ in executable bits only.
	Differs    []string
	Translated bool
	// Lost and Changed name the keys of a translated copy that install
	// would drop or overwrite when it writes variant 1 there.
	Lost, Changed []string
	// TranslateError is why variant 1 cannot be written in this runtime's
	// form, or why the two could not be compared.
	TranslateError string
	// Owner explains Ownership in a sentence.
	Owner string
	// Blocked is why this copy cannot be imported; empty when it can.
	Blocked string
}

// ImportConfig is the component the config installs under the same name,
// or the one it vendored from where npx skills got the skill.
type ImportConfig struct {
	Name    string   // its installed name, when that is another
	Origin  string   // "own", or the source it is vendored from
	Variant int      // the variant it equals; 0 when it equals none
	Differs []string // from variant 1, or in executable bits from the variant it equals
	Reason  string   // why its files could not be compared

	files []InventoryFile
}

// ImportNote is one thing that an import does not cover.
type ImportNote struct {
	Runtime, Kind, Path, Text string
	Target                    string // where Path leads, when it is a link over a whole directory
	Unread                    bool   // nothing below Path was looked at
	InTheWay                  bool   // install refuses to run because of it
}

// Imports lists what an import could bring into the config. It follows no
// link, runs nothing it finds and changes nothing but the lock file.
func (s *Session) Imports(ctx context.Context) (ImportListing, error) {
	var out ImportListing
	err := s.withLock(flock.AcquireShared, func() (err error) {
		out, err = s.imports(ctx)
		return err
	})
	return out, err
}

func (s *Session) imports(ctx context.Context) (ImportListing, error) {
	view, err := inventoryOf(ctx, s.home, defaultLimits, nil)
	if err != nil {
		return ImportListing{}, err
	}
	out := ImportListing{RecordsError: view.RecordsError, Notes: importNotes(view)}
	for i, n := range out.Notes {
		if s.inTheWay(n.Path) {
			out.Notes[i].Text += inTheWayNote
			out.Notes[i].InTheWay = true
		}
	}
	listed, err := npxSkills(s.home)
	if err != nil {
		out.NpxError = err.Error()
	}
	skills := map[string]ImportComponent{}
	for _, c := range groupCopies(view) {
		if !slices.ContainsFunc(c.Copies, func(p ImportCopy) bool { return p.Ownership != OwnerManaged }) {
			out.Managed = append(out.Managed, string(c.Type)+"/"+c.Name)
			continue
		}
		if o, ok := listed[c.Name]; ok && c.Type == Skills {
			c.Npx = &o
		}
		if err := s.compareCopies(ctx, &c); err != nil {
			return ImportListing{}, err
		}
		out.Components = append(out.Components, c)
		if c.Type == Skills {
			skills[c.Name] = c
		}
	}
	var add []NpxOrigin
	var both []string
	for _, name := range slices.Sorted(maps.Keys(listed)) {
		c, stands := skills[name]
		mine, has := s.componentAs(components.Skill, name)
		if !has {
			mine, has = s.vendoredFrom(listed[name])
		}
		switch {
		case has:
			both = append(both, name)
			out.Handover = append(out.Handover, ImportHandover{Name: name, Differs: stands && c.holdsMore(), Unselected: !s.selected(mine)})
		case stands && listed[name].URL != "":
			add = append(add, listed[name])
		}
	}
	out.Add = sourcesOf(add)
	if len(both) > 0 {
		out.Waits = s.installWaits(skills, both)
		out.NpxUnread = npxUnread(view)
	}
	s.noteOtherLinks(&out)
	return out, nil
}

const inTheWayNote = "; in the way of dotcrate install, which needs a real directory here"

// noteOtherLinks adds a note for each link in the way of install that l does
// not name yet: one inside a component, or outside every runtime's
// directories. Install sends the user to the listing for any of them.
func (s *Session) noteOtherLinks(l *ImportListing) {
	named := map[string]bool{"": true}
	for _, n := range l.Notes {
		named[n.Path] = true
	}
	for _, c := range l.Components {
		for _, p := range c.Copies {
			named[p.Path] = true
		}
	}
	for _, v := range s.verdicts {
		if named[v.Link] {
			continue
		}
		named[v.Link] = true
		to, _ := os.Readlink(v.Link)
		l.Notes = append(l.Notes, ImportNote{Runtime: v.Owner, Path: v.Link, Text: "a link to " + to + inTheWayNote, Target: to, InTheWay: true})
	}
}

// holdsMore reports whether a copy that DotCrate did not place has a file
// that the config's component lacks or has with other content, or could
// not be compared with it. A link to a copy that was read is no copy.
func (c ImportComponent) holdsMore() bool {
	if c.Config == nil {
		return true
	}
	have := map[string]string{}
	for _, f := range c.Config.files {
		have[f.Path] = f.SHA256
	}
	return slices.ContainsFunc(c.Copies, func(p ImportCopy) bool {
		if p.SameAs != "" || p.Ownership == OwnerManaged {
			return false
		}
		return p.State != FoundOK || slices.ContainsFunc(p.Files, func(f InventoryFile) bool { return have[f.Path] != f.SHA256 })
	})
}

// componentKinds are the location kinds that hold components, in
// components.Types order.
var componentKinds = []ComponentType{Skills, Agents, Hooks}

// groupCopies groups the view's components by type and name and numbers
// their contents. It looks at nothing but the view, so equal views give
// equal groups.
func groupCopies(view InventoryView) []ImportComponent {
	var out []ImportComponent
	for _, kind := range componentKinds {
		byName := map[string]*ImportComponent{}
		for _, rt := range view.places() {
			for _, l := range rt.Locations {
				if l.Kind != string(kind) {
					continue
				}
				for _, it := range l.Items {
					if !l.component(it) {
						continue
					}
					c := byName[it.Name]
					if c == nil {
						c = &ImportComponent{Type: kind, Name: it.Name}
						byName[it.Name] = c
					}
					p := ImportCopy{Runtime: rt.Name, InventoryItem: it, Translated: l.Translated}
					p.Owner = owner(it)
					p.Blocked = blocked(kind, p)
					c.Copies = append(c.Copies, p)
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(byName)) {
			c := byName[name]
			number(c)
			out = append(out, *c)
		}
	}
	return out
}

// number gives equal trees one number and lists how the others differ
// from the first.
func number(c *ImportComponent) {
	seen := map[string]int{}
	var first []InventoryFile
	for i := range c.Copies {
		p := &c.Copies[i]
		if p.Digest == "" || p.Translated {
			continue
		}
		if seen[p.Digest] == 0 {
			c.Variants++
			seen[p.Digest] = c.Variants
		}
		p.Variant = seen[p.Digest]
		if first == nil {
			first = p.Files
			continue
		}
		p.Differs = differs(first, p.Files)
	}
}

// differs says per path how other differs from first. Both were read in
// full. The executable bit counts too: a digest leaves it out, so copies
// of one variant can differ in it.
func differs(first, other []InventoryFile) []string {
	firsts := map[string]InventoryFile{}
	for _, f := range first {
		firsts[f.Path] = f
	}
	var out []string
	for _, f := range other {
		was, ok := firsts[f.Path]
		delete(firsts, f.Path)
		switch {
		case !ok:
			out = append(out, f.Path+" is only here")
		case was.SHA256 != f.SHA256:
			out = append(out, f.Path+" differs")
		}
		if exec := f.Mode&0o111 != 0; ok && exec != (was.Mode&0o111 != 0) {
			if exec {
				out = append(out, f.Path+" is executable here")
			} else {
				out = append(out, f.Path+" is not executable here")
			}
		}
	}
	for p := range firsts {
		out = append(out, p+" is missing here")
	}
	slices.Sort(out)
	return out
}

// owner explains whose the copy is.
func owner(it InventoryItem) string {
	switch {
	case it.State == FoundLinked:
		return "another installer or the user: it is a link to " + it.Target + ", and DotCrate places no links"
	case it.Ownership == OwnerUnmanaged:
		return "the user or another tool: DotCrate has no record of placing it"
	case it.Ownership == OwnerManaged:
		return "DotCrate placed it, and it is unchanged"
	case it.Ownership == OwnerMixed:
		return "DotCrate placed some of its files, and has no record of the others"
	}
	return "unknown: " + it.OwnershipReason
}

// blocked is why p cannot be the source of an import.
func blocked(kind ComponentType, p ImportCopy) string {
	switch {
	case p.Spelled != "":
		return "it is called " + p.Spelled + " there; use that spelling"
	case p.State == FoundLinked:
		return "it is a link, and an import follows no link; put a real copy in its place first"
	case p.State != FoundOK:
		return p.Reason
	case p.Translated:
		return fmt.Sprintf("%s keeps %s in its own form, and DotCrate converts only from the form of a config; write %s/%s.md by hand", p.Runtime, kind, kind, p.Name)
	case p.Ownership == OwnerManaged:
		return "DotCrate placed it already, from this config or another"
	case p.Ownership != OwnerUnmanaged:
		return "it is not clear that DotCrate may take it: " + p.Owner
	}
	if err := components.CheckInstalledName(p.Name); err != nil {
		return err.Error()
	}
	return ""
}

// followCommon marks the links that lead to the copy in the common
// directory. It goes by the path that a link names and reads nothing
// through it.
func (c *ImportComponent) followCommon() {
	i := slices.IndexFunc(c.Copies, func(p ImportCopy) bool { return p.Runtime == CommonPlace && p.State != FoundLinked })
	if i < 0 {
		return
	}
	for n := range c.Copies {
		p := &c.Copies[n]
		if p.State != FoundLinked {
			continue
		}
		to := filepath.FromSlash(p.Target)
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(p.Path), to)
		}
		if filepath.Clean(to) == c.Copies[i].Path {
			p.SameAs, p.Variant = CommonPlace, c.Copies[i].Variant
			p.Blocked = "it is a link to the copy of " + CommonPlace + "; import that one"
		}
	}
}

// compareCopies fills in what needs more than the inventory: the config's own
// component of the same name, how a translated copy relates to the
// variants, and what a link leads to and stops.
func (s *Session) compareCopies(ctx context.Context, c *ImportComponent) error {
	first := slices.IndexFunc(c.Copies, func(p ImportCopy) bool { return p.Variant == 1 })
	var err error
	if c.Config, err = s.inConfig(ctx, c, first); err != nil {
		return err
	}
	if first >= 0 {
		s.compareTranslated(ctx, c)
	}
	for i := range c.Copies {
		p := &c.Copies[i]
		p.InTheWay = s.inTheWay(p.Path)
	}
	c.followCommon()
	return ctx.Err()
}

// inTheWay reports whether p is a link that install refuses to write through.
func (s *Session) inTheWay(p string) bool {
	return slices.ContainsFunc(s.verdicts, func(v core.Verdict) bool { return v.Link != "" && v.Link == p })
}

func (s *Session) compareTranslated(ctx context.Context, c *ImportComponent) {
	sc := s.reader(ctx)
	for i := range c.Copies {
		p := &c.Copies[i]
		if !p.Translated || p.State != FoundOK {
			continue
		}
		l, ok := locationOf(p.Runtime, adapters.LocationKind(c.Type), s.home)
		if !ok || l.Translate == nil {
			continue
		}
		for n := 1; n <= c.Variants && p.Variant == 0; n++ {
			from := c.Copies[slices.IndexFunc(c.Copies, func(q ImportCopy) bool { return q.Variant == n && !q.Translated })]
			lost, changed, why := sc.translated(l, from.InventoryItem, &p.InventoryItem)
			switch {
			case why == "" && lost == nil && changed == nil:
				p.Variant = n
				p.Lost, p.Changed, p.TranslateError = nil, nil, ""
			case n == 1:
				p.Lost, p.Changed, p.TranslateError = lost, changed, why
			}
		}
	}
}

// reader reads single files of s.home as the inventory does.
func (s *Session) reader(ctx context.Context) *scanner {
	return &scanner{ctx: ctx, home: s.home, limits: defaultLimits, buf: make([]byte, 64<<10)}
}

// locationOf is runtime's location of one kind.
func locationOf(runtime string, kind adapters.LocationKind, home string) (adapters.Location, bool) {
	for _, rt := range adapters.Runtimes() {
		if rt.Name != runtime {
			continue
		}
		for _, l := range rt.Locations(home) {
			if l.Kind == kind {
				return l, true
			}
		}
	}
	return adapters.Location{}, false
}

// definitionLimit bounds an agent definition read for a comparison.
const definitionLimit = 256 << 10

// again reads a single-file component the inventory described, and fails
// when it is no longer that file.
func (s *scanner) again(it InventoryItem) ([]byte, error) {
	if len(it.Files) != 1 || it.Files[0].State != FoundOK {
		return nil, fmt.Errorf("%s was not read", it.Path)
	}
	f := it.Files[0]
	p := it.Path
	if filepath.Base(p) != f.Path {
		p = filepath.Join(p, filepath.FromSlash(f.Path))
	}
	if f.Size > definitionLimit {
		return nil, fmt.Errorf("%s is over %d bytes, too large to compare", p, definitionLimit)
	}
	at := s.locate(p)
	if at.state != FoundOK || !at.info.Mode().IsRegular() || at.info.Size() != f.Size {
		return nil, fmt.Errorf("%s changed while it was read", p)
	}
	var data bytes.Buffer
	if err := s.stream(&data, p, at.info); err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data.Bytes()); hex.EncodeToString(sum[:]) != f.SHA256 {
		return nil, fmt.Errorf("%s changed while it was read", p)
	}
	return data.Bytes(), nil
}

// translated compares the agent definition at l with the one install
// would write there from from. Nothing returned means they are equal
// byte for byte. have nil only asks whether from can be translated.
func (s *scanner) translated(l adapters.Location, from InventoryItem, have *InventoryItem) (lost, changed []string, why string) {
	data, err := s.again(from)
	if err != nil {
		return nil, nil, err.Error()
	}
	dest := filepath.Join(l.Path, filepath.FromSlash(strings.Replace(l.Entry, "*", from.Name, 1)))
	want, err := l.Translate(data, dest)
	if err != nil {
		return nil, nil, "install would refuse it: " + err.Error()
	}
	if have == nil {
		return nil, nil, ""
	}
	if len(have.Files) != 1 {
		return nil, nil, have.Path + " holds more than the one file DotCrate writes"
	}
	cur, err := s.again(*have)
	if err != nil {
		return nil, nil, err.Error()
	}
	if bytes.Equal(cur, want) {
		return nil, nil, ""
	}
	lost, changed, err = adapters.LostKeys(cur, want, filepath.Ext(dest) == ".toml")
	if err != nil {
		return nil, nil, "it differs from what install would write, and " + err.Error()
	}
	if lost == nil && changed == nil {
		return nil, nil, "it holds the same keys and values in another layout; install would rewrite it"
	}
	return lost, changed, ""
}

// inConfig describes the component the config installs as c's type and
// name, or vendored from c's origin, or returns nil when there is none.
func (s *Session) inConfig(ctx context.Context, c *ImportComponent, first int) (*ImportConfig, error) {
	t, _ := c.Type.internal()
	found, ok := s.componentAs(t, c.Name)
	if !ok && c.Npx != nil {
		found, ok = s.vendoredFrom(*c.Npx)
	}
	if !ok {
		return nil, nil
	}
	cfg := &ImportConfig{Origin: found.Origin}
	if found.Installed != c.Name {
		cfg.Name = found.Installed
	}
	it, err := s.configItem(ctx, found)
	if err != nil {
		return nil, err
	}
	digest, files := it.Digest, it.Files
	cfg.Reason = it.Reason
	if found.Origin != components.OriginOwn {
		digest = s.vetted[componentID(found)].Digest
		if digest == "" {
			cfg.Reason = "its files could not be read"
		}
	}
	if it.State != FoundOK {
		files = nil // some have no hash
	}
	cfg.files = files
	for _, p := range c.Copies {
		if digest != "" && p.Digest == digest && !p.Translated {
			cfg.Variant = p.Variant
			if files != nil {
				cfg.Differs = differs(p.Files, files)
			}
			return cfg, nil
		}
	}
	if first >= 0 && files != nil && digest != "" {
		cfg.Differs = differs(c.Copies[first].Files, files)
	}
	return cfg, nil
}

// ownItem reads the config's own component of type t and name as the
// inventory reads a runtime's. One that is not there reads FoundAbsent.
func (s *Session) ownItem(ctx context.Context, t components.Type, name string) (InventoryItem, error) {
	return s.itemIn(ctx, adapters.ConfigLocation(filepath.Clean(s.repo), t), name)
}

// configItem reads any component of the config in the same way.
func (s *Session) configItem(ctx context.Context, c components.Component) (InventoryItem, error) {
	at := adapters.ConfigLocation(filepath.Clean(s.repo), c.Type)
	at.Path = filepath.Dir(c.Path)
	return s.itemIn(ctx, at, c.Name)
}

func (s *Session) itemIn(ctx context.Context, at adapters.Location, name string) (InventoryItem, error) {
	sc := &scanner{ctx: ctx, home: filepath.Clean(s.repo), limits: defaultLimits, buf: make([]byte, 64<<10),
		only: &onlyName{kind: at.Kind, name: name}}
	l := sc.location(at)
	if err := ctx.Err(); err != nil {
		return InventoryItem{}, err
	}
	if len(l.Items) > 0 {
		return l.Items[0], nil
	}
	return InventoryItem{Name: name, State: l.State, Reason: l.Reason, Target: l.Target}, nil
}

// importNotes lists what an import leaves to the user: links over whole
// directories, entries that are no component, and files with no
// component type.
func importNotes(view InventoryView) []ImportNote {
	var out []ImportNote
	for _, rt := range view.places() {
		separate := slices.ContainsFunc(rt.Locations, func(l InventoryLocation) bool {
			return l.Kind == string(adapters.LocationHookRegistration)
		})
		for _, l := range rt.Locations {
			note := func(path, text string) {
				out = append(out, ImportNote{Runtime: rt.Name, Kind: l.Kind, Path: path, Text: text})
			}
			switch l.State {
			case FoundOK, FoundAbsent:
			case FoundLinked:
				note(l.Link, "a link to "+l.Target+", not followed; another installer or the user manages what it leads to")
				out[len(out)-1].Target, out[len(out)-1].Unread = l.Target, true
			default:
				note(l.Path, l.Reason)
				out[len(out)-1].Unread = true
			}
			for _, it := range l.Items {
				switch {
				case slices.Contains(componentKinds, ComponentType(l.Kind)):
					if !l.component(it) {
						note(it.Path, "no component: "+it.Reason)
					}
				case it.State != FoundOK:
					note(it.Path, it.Reason)
				case l.Kind == string(adapters.LocationInstructions):
					if it.Ownership != OwnerManaged {
						note(it.Path, "not imported, since it is no component; "+instructionsStep)
					}
				default:
					if n := unmanagedKeys(it.Keys); n > 0 && l.Kind == string(adapters.LocationSettings) {
						note(it.Path, fmt.Sprintf("%d of its keys %s not DotCrate's; an import takes no settings, and install changes only the keys a config names", n, agree(n, "is", "are")))
					}
					if n := foreignHooks(l.Kind, separate, it.Keys); n != "" {
						note(it.Path, "registers hooks that DotCrate did not write ("+n+"); a hook component on the same event replaces them")
					}
				}
			}
		}
	}
	return out
}

const instructionsStep = "copy it into the config and name it under instructions: in install.yml"

func unmanagedKeys(keys []InventoryKey) int {
	n := 0
	for _, k := range keys {
		if k.Ownership != OwnerManaged {
			n++
		}
	}
	return n
}

// foreignHooks lists the pointers of hook registrations DotCrate did not
// write. Pointers are key names, never values. With a separate file for
// registrations, the settings file holds none.
func foreignHooks(kind string, separate bool, keys []InventoryKey) string {
	registration := kind == string(adapters.LocationHookRegistration)
	if separate && !registration {
		return ""
	}
	var out []string
	for _, k := range keys {
		hook := registration || k.Pointer == "/hooks" || strings.HasPrefix(k.Pointer, "/hooks/")
		if k.Ownership == OwnerManaged || !hook {
			continue
		}
		out = append(out, k.Pointer)
	}
	return strings.Join(out, ", ")
}

// component reports whether it has the shape of a component: a file with
// the wrong extension among agent definitions has not, and its name would
// collide with a real one's.
func (l InventoryLocation) component(it InventoryItem) bool {
	return filepath.Base(it.Path) == adapters.Location{Entry: l.entry}.EntryBase(it.Name)
}
