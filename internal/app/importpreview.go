package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/flock"
)

// ErrNotImportable: the component cannot be imported, or not without a
// choice. The message says which and what to do.
var ErrNotImportable = errors.New("not importable")

// NotImportableError is a refusal that errors.Is finds as ErrNotImportable.
type NotImportableError struct {
	text string
	// Copies are those that the import could have taken, when each of them is
	// Blocked or when there are Choices.
	Copies []ImportCopy
	// Choices are the runtimes whose copy a from can name, when the copies differ.
	Choices []string
}

// notImportable refuses an import of name for the reason why. It could have taken
// one of copies.
func notImportable(typ ComponentType, name, why string, copies []ImportCopy, choices []string) error {
	e := &NotImportableError{text: fmt.Sprintf("cannot import %s/%s: %s", typ, name, why), Choices: choices}
	if len(choices) > 0 || !slices.ContainsFunc(copies, func(p ImportCopy) bool { return p.Blocked == "" }) {
		e.Copies = copies
	}
	return e
}

func (e *NotImportableError) Error() string        { return e.text }
func (e *NotImportableError) Is(target error) bool { return target == ErrNotImportable }

// ImportPreview is everything an import of one component would do, and
// what the next install would then do. The second half is a forecast of
// the real plan (importforecast.go), not a second set of rules.
type ImportPreview struct {
	// ID names exactly this preview: any change of a file, an owner, a
	// link or the config's selection that the preview shows gives another.
	ID        string
	Type      ComponentType
	Name      string
	Runtime   string // the copy that is read, or CommonPlace
	Path      string
	Owner     string
	Digest    string
	Npx       *NpxOrigin // set for a skill that npx skills lists as its own
	ConfigDir string
	Dest      string // in the config, slash-separated
	// InConfig: the config already has this component with equal files, so
	// there is nothing to copy and Files is empty.
	InConfig bool
	Files    []ImportFile
	// Findings are what check says about the component and what stops no
	// install: warnings, and errors while no runtime selects it.
	Findings []FindingView

	// Refused says why the next install would stop before it changes
	// anything. While it holds a reason, nothing below happens.
	Refused  []ImportRefusal
	Targets  []ImportTarget   // every runtime that takes this type, by name
	Settings []ImportSettings // settings files the import makes install change
	Others   []ImportOther    // every other file the same install changes
	// Fetches are the sources install fetches first; the forecast goes by
	// the config without them (plan.Config.Before).
	Fetches []string
}

// ImportFile is one file an import copies into the config.
type ImportFile struct {
	From       string // absolute
	To         string // relative to the config, slash-separated
	Size       int64
	SHA256     string
	Executable bool
}

// ImportRefusal is one reason why the next install would stop.
type ImportRefusal struct {
	Reason string
	// Path and Message are Reason apart, when it is about one path.
	Path, Message string
	Already       bool // install stops for it without the import too
}

// ImportEffect is what the next install does at one runtime's path.
type ImportEffect string

const (
	// EffectNone: install changes nothing there, and DotCrate does not
	// manage the path afterwards.
	EffectNone ImportEffect = "none"
	// EffectCreate: nothing is there yet.
	EffectCreate ImportEffect = "create"
	// EffectTakeOver: equal files, or settings keys with equal values, are
	// there; install records them as its own and writes nothing.
	EffectTakeOver ImportEffect = "take-over"
	// EffectUnchanged: an earlier install placed equal files.
	EffectUnchanged ImportEffect = "unchanged"
	// EffectReplace: install changes what is there; the lists of the
	// target say how.
	EffectReplace ImportEffect = "replace"
	// EffectDelete: an earlier install placed it and nothing selects it
	// for this runtime any more, so install deletes it.
	EffectDelete ImportEffect = "delete"
	// EffectHandover: a link is in the way, and install refuses to run
	// until something real replaces it.
	EffectHandover ImportEffect = "handover"
	// EffectFails: install refuses to run for another reason.
	EffectFails ImportEffect = "fails"
)

// ImportTarget is one runtime's path of the component. The lists hold
// paths relative to Path, or the file's own name when Path is a file.
type ImportTarget struct {
	Runtime, Path string
	Present       bool   // something stands at Path now
	Owner         string // whose that is, when Present
	Digest        string // its content, when it was read in full
	Effect        ImportEffect
	Reason        string
	Created       []string
	Taken         []string // equal, so not written, but DotCrate's from then on
	Replaced      []string // overwritten after a backup
	// DeadLinks are links that lead to nothing; a file replaces each,
	// without a backup, so only the preview keeps where it led.
	DeadLinks []ImportLink
	Deleted   []string // placed by an earlier install; backed up first only when edited since
	Released  []string // placed by one and edited since: backed up, kept, no longer managed
	Kept      []string // not DotCrate's, before and after
}

// ImportLink is the link at Path and where it leads, as written.
type ImportLink struct {
	Path, Target string
}

// ImportSettings is a settings or registration file that install changes
// because of the import, hook registrations above all.
type ImportSettings struct {
	Runtime, Path string
	Effect        ImportEffect
	Reason        string
	Keys          []string // what happens to which key; never a value
	// Adopted are the pointers of the keys that keep their value and become
	// DotCrate's, so that an uninstall removes them.
	Adopted []string
}

// ImportOther is a file outside the component that the same install
// changes.
type ImportOther struct {
	Path, What string
	Effect     ImportEffect
	Adopted    []string // as ImportSettings.Adopted, for a settings file
	Already    bool     // the install would do so without the import too
}

// PreviewImport says what importing the component of type typ called name
// would do. from names the runtime whose copy to read; it may be empty
// only when every copy of that name has the same content. The preview
// changes nothing but the lock file, and an import runs only with its ID.
func (s *Session) PreviewImport(ctx context.Context, typ ComponentType, name, from string) (ImportPreview, error) {
	if len(s.Dirty()) > 0 {
		return ImportPreview{}, ErrUnsaved
	}
	var out ImportPreview
	err := s.withLock(flock.AcquireShared, func() (err error) {
		out, err = s.previewImport(ctx, typ, name, from)
		return err
	})
	return out, err
}

// copiesOf reads every copy of one component, with the inventory it came from.
func (s *Session) copiesOf(ctx context.Context, typ ComponentType, name string) (ImportComponent, InventoryView, error) {
	view, err := inventoryOf(ctx, s.home, defaultLimits, &onlyName{kind: adapters.LocationKind(typ), name: name})
	if err != nil {
		return ImportComponent{}, view, err
	}
	var c ImportComponent
	if found := groupCopies(view); len(found) == 1 {
		c = found[0]
	}
	if typ == Skills {
		listed, _ := npxSkills(s.home) // the listing names the error
		if o, ok := listed[name]; ok {
			c.Npx = &o
		}
	}
	return c, view, s.compareCopies(ctx, &c)
}

// previewImport is PreviewImport for a caller that holds the repo lock.
func (s *Session) previewImport(ctx context.Context, typ ComponentType, name, from string) (ImportPreview, error) {
	var copies []ImportCopy // those that it can take
	refuse := func(format string, args ...any) (ImportPreview, error) {
		return ImportPreview{}, notImportable(typ, name, fmt.Sprintf(format, args...), copies, nil)
	}
	t, ok := typ.internal()
	if !ok {
		return ImportPreview{}, fmt.Errorf("unknown component type %q; use skills, agents or hooks", typ)
	}
	switch {
	case from == CommonPlace && typ != Skills:
		return refuse("%s holds only skills", CommonPlace)
	case from != "" && from != CommonPlace:
		if _, _, err := s.target(from, typ); err != nil {
			return ImportPreview{}, err
		}
	}
	c, view, err := s.copiesOf(ctx, typ, name)
	if err != nil {
		return ImportPreview{}, err
	}
	if view.RecordsError != "" {
		return refuse("DotCrate's install records cannot be read, so no ownership is known: %s", view.RecordsError)
	}
	copies = slices.DeleteFunc(slices.Clone(c.Copies), func(p ImportCopy) bool { return from != "" && p.Runtime != from })
	root := adapters.ConfigLocation(s.repo, t)
	dest := filepath.Join(root.Path, root.EntryBase(name))
	src, choices, why := s.pickCopy(ctx, t, c, view, from, dest)
	if why != "" {
		return ImportPreview{}, notImportable(typ, name, why, copies, choices)
	}

	out := ImportPreview{
		Type: typ, Name: name, Runtime: src.Runtime, Path: src.Path, Owner: src.Owner, Digest: src.Digest,
		Npx: c.Npx, ConfigDir: s.repo, Dest: t.Dir() + "/" + root.EntryBase(name),
	}
	if out.InConfig, why, err = s.roomFor(ctx, t, src, dest); err != nil {
		return ImportPreview{}, err
	} else if why != "" {
		copies = nil // it is about the config, whatever they are
		return refuse("%s", why)
	}
	if !out.InConfig {
		if src.Blocked != "" {
			return refuse("the copy of %s cannot be imported: %s", src.Runtime, src.Blocked)
		}
		out.Files = filesToCopy(src, typ, out.Dest)
	}
	if err := s.forecastInto(ctx, &out, t, view, src); err != nil {
		if ctx.Err() != nil {
			return ImportPreview{}, ctx.Err()
		}
		return refuse("%v", err)
	}
	if err := ctx.Err(); err != nil {
		return ImportPreview{}, err
	}
	data, err := json.Marshal(out)
	if err != nil {
		return ImportPreview{}, err
	}
	sum := sha256.Sum256(data)
	out.ID = hex.EncodeToString(sum[:8])
	return out, nil
}

// filesToCopy are the files that an import of src writes at dest.
func filesToCopy(src ImportCopy, typ ComponentType, dest string) []ImportFile {
	var out []ImportFile
	for _, f := range src.Files {
		from, to := src.Path, dest
		if typ != Agents { // a directory of files
			from, to = filepath.Join(src.Path, filepath.FromSlash(f.Path)), dest+"/"+f.Path
		}
		out = append(out, ImportFile{From: from, To: to, Size: f.Size, SHA256: f.SHA256, Executable: f.Mode&0o111 != 0})
	}
	return out
}

// chooseCopy picks the copy to read, or says why none is picked. Without
// from, one copy that differs or could not be read is enough to refuse:
// which content to keep is the user's choice.
func chooseCopy(c ImportComponent, view InventoryView, from string) (ImportCopy, string) {
	var links []string
	for _, rt := range view.places() {
		for _, l := range rt.Locations {
			if l.State != FoundOK && l.State != FoundAbsent && (from == "" || from == rt.Name) {
				said := " was not read: " + l.Reason
				if rest, ok := strings.CutPrefix(l.Reason, l.Path+" "); ok {
					said = " was not read, it " + rest
				}
				links = append(links, l.Path+said)
			}
		}
	}
	if from != "" {
		for _, p := range c.Copies {
			if p.Runtime == from {
				return p, ""
			}
		}
		if len(links) > 0 {
			return ImportCopy{}, strings.Join(links, "; ")
		}
		return ImportCopy{}, from + " has no such component"
	}
	if len(c.Copies) == 0 {
		if len(links) > 0 {
			return ImportCopy{}, "no runtime shows such a component, but " + strings.Join(links, "; ")
		}
		return ImportCopy{}, "no runtime has such a component; dotcrate import lists what there is"
	}
	first := -1
	var usable, other []string
	for i, p := range c.Copies {
		if p.Variant == 1 && !p.Translated && p.SameAs == "" && first < 0 {
			first = i
		}
		if p.Blocked == "" {
			usable = append(usable, p.Runtime)
		}
		if p.Variant != 1 {
			why := "other content"
			if p.State != FoundOK {
				why = p.Reason
			} else if p.Translated {
				why = "other content in its own form"
			}
			other = append(other, p.Runtime+" ("+why+")")
		}
	}
	switch {
	case first < 0 && len(c.Copies) == 1:
		return ImportCopy{}, fmt.Sprintf("the copy of %s cannot be imported: %s", c.Copies[0].Runtime, c.Copies[0].Blocked)
	case first < 0 || len(usable) == 0 && len(other) > 0:
		var why []string
		for _, p := range c.Copies {
			why = append(why, p.Runtime+": "+p.Blocked)
		}
		return ImportCopy{}, "no copy can be imported; " + strings.Join(why, "; ")
	case len(other) > 0:
		return ImportCopy{}, fmt.Sprintf("its copies are not all equal: %s has other content than, or cannot be compared with, %s; choose one with --from %s",
			c.Copies[first].Runtime, strings.Join(other, " and "), strings.Join(usable, " or --from "))
	}
	// equal content: prefer a copy that nobody else manages
	for _, p := range c.Copies {
		if p.Blocked == "" {
			return p, ""
		}
	}
	return c.Copies[first], ""
}

// pickCopy is chooseCopy, with the runtimes to choose from when that picks none. A
// copy that the config refuses is no choice, and when that is each of them, the
// reason is that of the config.
func (s *Session) pickCopy(ctx context.Context, t components.Type, c ImportComponent, view InventoryView, from, dest string) (src ImportCopy, choices []string, why string) {
	src, why = chooseCopy(c, view, from)
	if why == "" || from != "" {
		return src, nil, why
	}
	refused := ""
	for _, p := range c.Copies {
		if p.Blocked != "" {
			continue
		}
		_, no, err := s.roomFor(ctx, t, p, dest)
		if err != nil || no == "" { // an error comes back with the copy that is chosen
			choices = append(choices, p.Runtime)
		}
		refused = cmp.Or(refused, no)
	}
	if len(choices) == 0 {
		why = cmp.Or(refused, why)
	}
	return src, choices, why
}

// roomFor checks that the config has no other component where src would
// go. same is true when the config holds an equal one already.
func (s *Session) roomFor(ctx context.Context, t components.Type, src ImportCopy, dest string) (same bool, why string, err error) {
	if installed, ok := s.draft.Overrides[components.OriginOwn+"/"+src.Name]; ok && installed != src.Name {
		return false, fmt.Sprintf("install.yml renames own/%s to %s, which would rename the import too; remove that override first", src.Name, installed), nil
	}
	for _, c := range s.resolved {
		if c.Type != t || c.Installed != src.Name || c.Origin == components.OriginOwn && c.Name == src.Name {
			continue
		}
		return false, takenName(c), nil
	}
	if at := lstat(filepath.Dir(dest)); at.state == FoundLinked {
		return false, fmt.Sprintf("%s; make it a real directory first", at.reason), nil
	}
	if _, err := os.Lstat(dest); errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	} else if err != nil {
		return false, "", err
	}
	own, err := s.ownItem(ctx, t, src.Name)
	switch {
	case err != nil:
		return false, "", err
	case own.Digest == "":
		// no reason: a file system that ignores case found another spelling
		why := cmp.Or(own.Reason, "its name there has other upper and lower case")
		return false, fmt.Sprintf("%s exists already and cannot be compared: %s", dest, why), nil
	case own.Digest == src.Digest && src.Digest != "":
		return true, "", nil
	case src.Digest == "":
		return false, fmt.Sprintf("the config already has it as %s, and the copy of %s cannot be compared with it: %s", dest, src.Runtime, src.Reason), nil
	}
	return false, fmt.Sprintf("the config already has another version, %s (compared with the copy of %s: %s); an import never overwrites, so move one of them away first",
		dest, src.Runtime, strings.Join(differs(src.Files, own.Files), ", ")), nil
}

// selects reports whether install.yml installs an own component of type t
// called name into runtime.
func (s *Session) selects(runtime string, t components.Type, name string) bool {
	rt, ok := s.draft.Runtimes[runtime]
	if !ok {
		return false
	}
	l := includeList(rt, t)
	if l.All {
		return !slices.Contains(l.Exclude, name)
	}
	return slices.Contains(l.Names, name)
}

// takenName says how to free the installed name that c has. Deselecting c
// does not: check compares every component of the config.
func takenName(c components.Component) string {
	why := fmt.Sprintf("the config already has %s under this name; ", c.Key())
	switch {
	case c.Type == components.Hook:
		return why + fmt.Sprintf("hooks cannot be renamed, so take it out of the config: narrow the includePaths of %s in sources.yml and run dotcrate update", c.Origin)
	case c.Installed != c.Name:
		return why + fmt.Sprintf("give %s another name under overrides: in install.yml", c.Key())
	}
	return why + fmt.Sprintf("rename it with the line %s: <another name> under overrides: in install.yml", c.Key())
}
