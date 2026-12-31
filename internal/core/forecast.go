package core

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/dboeter/dotcrate/internal/plan"
)

// Action is what an install does with one destination. ApplyInstall and
// Forecast take it from the same functions, so a preview cannot say
// something else than the install does.
type Action string

const (
	// ActionNone: the destination already holds what it must, or a file
	// to remove is already gone.
	ActionNone   Action = "none"
	ActionCreate Action = "create"
	// ActionReplace: other content is there; install backs it up first. A
	// link to a file is replaced too, and what it leads to stays.
	ActionReplace Action = "replace"
	// ActionReplaceLink: a link that leads to nothing is there. A file
	// replaces it, and with no content there is nothing to back up.
	ActionReplaceLink Action = "replace-link"
	// ActionDelete: an earlier install placed it, the plan no longer has
	// it and it is unchanged, so it goes without a backup.
	ActionDelete Action = "delete"
	// ActionRelease: as ActionDelete, but it was edited since. It is backed
	// up, stays, and is no longer managed.
	ActionRelease Action = "release"
	// ActionRetire: as ActionRelease, but a planned file takes its place
	// under another name (plan.Record.Supersedes), so after the backup it goes.
	ActionRetire Action = "retire"
	// ActionReleaseOther: as ActionRelease, for a link, a directory or a
	// special file that stands in its place. There is nothing of dotcrate's to back up.
	ActionReleaseOther Action = "release-other"
	// ActionRefuse: install stops before it changes anything (gateDirs,
	// gateFiles, gateMerge). A write that fails for another reason, such as
	// a full disk or a directory without write access, is not forecast.
	ActionRefuse Action = "refuse"
)

// Change is the forecast of one destination.
type Change struct {
	Destination string
	Owner       string // empty for a destination the plan no longer names
	From        plan.Attribution
	Action      Action
	// Managed: an earlier install placed it, or keys of it for a settings
	// file (Merge).
	Managed bool
	// Adopts: nothing is written, since the content is equal already, but
	// install records it as placed, so an uninstall then removes it. That
	// holds for a file without a record and for one edited since. Of a
	// settings file it says so about at least one key (ChangeAdopt).
	Adopts bool
	// LocalEdit: install replaces something dotcrate did not write, and
	// reports OVERWROTE. Of a settings file, Keys says so per key.
	LocalEdit bool
	Reason    string // for ActionRefuse and the releases
	Link      string // the link in the way, or the one that is replaced
	Target    string // where Link leads
	// Keys: what changes in a settings file, of which dotcrate owns only
	// some keys. Values are left out: they may be secrets.
	Merge bool
	Keys  []KeyChange
}

// renderAction decides what placing data at dest takes, and returns what
// is there now.
func renderAction(dest string, data []byte) (Action, []byte, error) {
	cur, err := ReadInstalled(dest)
	switch {
	case err == nil && bytes.Equal(cur, data) && !isLink(dest):
		return ActionNone, cur, nil
	case err == nil:
		return ActionReplace, cur, nil
	case errors.Is(err, fs.ErrNotExist) && isLink(dest):
		return ActionReplaceLink, nil, nil
	case errors.Is(err, fs.ErrNotExist):
		return ActionCreate, nil, nil
	}
	return "", nil, err
}

// overwrites reports whether action, which renderAction chose for dest,
// replaces something dotcrate did not write: a file it never placed, one
// edited since, or a link. cur is what is there now, and e what the install
// state holds for dest.
func overwrites(action Action, dest string, cur []byte, e stateEntry) bool {
	return action == ActionReplaceLink || action == ActionReplace && (isLink(dest) || e.Hash != hashOf(cur))
}

// ReadInstalled reads the file at dest, through a link. Anything but a
// regular file is an error: reading a named pipe would wait for a writer,
// with the locks held.
func ReadInstalled(dest string) ([]byte, error) {
	f, err := openInstalled(dest)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

func openInstalled(dest string) (*os.File, error) {
	f, err := OpenRead(dest)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat() // of what was opened, not of what is there now
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a regular file; move it away", dest)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// removeAction decides what happens to a stated destination that must go.
// superseded: a planned file takes its place, so the runtime must not go
// on loading it, edited or reached through a link.
func removeAction(dest string, e stateEntry, superseded bool) (Action, []byte, error) {
	if isLink(dest) {
		if superseded {
			if cur, err := ReadInstalled(dest); err == nil {
				return ActionRetire, cur, nil
			}
		}
		return ActionReleaseOther, nil, nil
	}
	if fi, err := os.Stat(dest); err == nil && !fi.Mode().IsRegular() {
		return ActionReleaseOther, nil, nil
	}
	cur, err := ReadInstalled(dest)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err != nil && belowFile(dest):
		return ActionNone, nil, nil
	case err != nil:
		return "", nil, err
	case hashOf(cur) == e.Hash:
		return ActionDelete, cur, nil
	}
	if superseded {
		return ActionRetire, cur, nil
	}
	return ActionRelease, cur, nil
}

// Forecast says what ApplyInstall would do with every destination of
// records and every one the install state holds. It writes nothing, takes
// no lock and goes on after a destination that install would refuse, so
// the answer names every reason at once. It does not validate records.
func Forecast(cfg plan.Config, home string, records []plan.Record) ([]Change, error) {
	st, err := loadState(home)
	if err != nil {
		return nil, err
	}
	var out []Change
	groups := groupMerges(records)
	planned, superseded := plannedDests(records), supersededDirs(records)
	for _, r := range records {
		dest := filepath.Clean(r.Destination)
		e, stated := st.Entries[dest]
		c := Change{Destination: dest, Owner: r.Owner, From: r.From, Managed: stated && !e.Seeded && (r.Kind == plan.KindMerge || !e.keyed())}
		var recs []plan.Record
		if r.Kind == plan.KindMerge {
			var first bool
			if recs, first = groups.take(dest); !first {
				continue
			}
			c.Merge = true
		}
		if !c.refusedPlace(home, r.Kind == plan.KindSeed) {
			switch r.Kind {
			case plan.KindMerge:
				c.merge(cfg, st, recs)
			case plan.KindSeed:
				c.Action = ActionNone
				if _, err := os.Lstat(dest); errors.Is(err, fs.ErrNotExist) {
					c.Action = ActionCreate
				}
			default:
				data, err := Render(cfg, r)
				if err == nil {
					var cur []byte
					c.Action, cur, err = renderAction(dest, data)
					c.Adopts = c.Action == ActionNone && e.Hash != hashOf(data)
					c.LocalEdit = overwrites(c.Action, dest, cur, e)
				}
				if err != nil {
					c.Action, c.Reason = ActionRefuse, err.Error()
				} else if isLink(dest) { // ActionReplace or ActionReplaceLink
					c.Link = dest
					c.Target, _ = os.Readlink(dest) // best effort: only the text of the preview
				}
			}
		}
		out = append(out, c)
	}
	for _, dest := range slices.Sorted(maps.Keys(st.Entries)) {
		e := st.Entries[dest]
		if planned[dest] || e.Seeded {
			continue
		}
		c := Change{Destination: dest, Managed: true, Merge: e.keyed()}
		switch lerr := linkedDir(home, dest); {
		case lerr != nil:
			c.refuse(lerr)
		case e.keyed():
			c.pruneMerge(cfg, st)
		default:
			c.Action, _, err = removeAction(dest, e, superseded[filepath.Dir(dest)])
			switch {
			case err != nil:
				c.Action, c.Reason = ActionRefuse, err.Error()
			case c.Action == ActionRelease:
				c.Reason = "it was edited since an install placed it"
			case c.Action == ActionRetire:
				c.Reason = "it was edited since an install placed it, and a file with another name replaces it"
				if isLink(dest) {
					c.Reason = "it is a link that dotcrate did not place, and a file with another name replaces it"
				}
			case c.Action == ActionReleaseOther:
				c.Reason = "something that dotcrate did not place is there: a link, a directory or a special file"
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// blockedPlace returns an error when no file can be written at dest,
// whatever its content: below a linked directory, or where something else
// stands.
func blockedPlace(home, dest string) error {
	if err := linkedDir(home, dest); err != nil {
		return err
	}
	return placeFor(home, dest)
}

// refusedPlace reports, and notes in c, that nothing can be written at
// c.Destination.
func (c *Change) refusedPlace(home string, seed bool) bool {
	err := blockedPlace(home, c.Destination)
	if err == nil && !c.Merge && !seed {
		err = readable(c.Destination)
	}
	if err != nil {
		c.refuse(err)
	}
	return err != nil
}

func (c *Change) refuse(err error) {
	c.Action, c.Reason = ActionRefuse, err.Error()
	if l := (linkedError{}); errors.As(err, &l) {
		c.Link, c.Target = l.link, l.target
	}
}

// merge forecasts a settings file that recs write keys into.
func (c *Change) merge(cfg plan.Config, st state, recs []plan.Record) {
	_, res, err := previewMerge(cfg, st, c.Destination, recs)
	if err == nil {
		c.Keys, err = destChanges(cfg, st, c.Destination, recs)
	}
	if err != nil {
		c.Action, c.Keys = ActionRefuse, nil
		c.Reason = c.mergeFault(mergeFormat(st, c.Destination, recs).stateName(), err)
		return
	}
	for i, k := range c.Keys {
		c.Keys[i] = KeyChange{Key: k.Key, Op: k.Op, LocalEdit: k.LocalEdit, Foreign: k.Foreign, Removed: k.Removed}
		c.Adopts = c.Adopts || k.Op == ChangeAdopt
	}
	_, serr := os.Lstat(c.Destination)
	switch {
	case !res.write:
		c.Action = ActionNone
	case errors.Is(serr, fs.ErrNotExist):
		c.Action = ActionCreate
	default:
		c.Action = ActionReplace
	}
}

// pruneMerge forecasts a settings file that the plan no longer names.
func (c *Change) pruneMerge(cfg plan.Config, st state) {
	c.merge(cfg, st, nil)
	if c.Action == ActionRefuse { // install gives such a file up instead
		c.Action = ActionRelease
	}
}

// mergeFault words why a settings file cannot be merged without the
// parsers' own messages, which can quote a value.
func (c *Change) mergeFault(format string, err error) string {
	if fi, lerr := os.Lstat(c.Destination); lerr == nil {
		if target, link := linkAt(c.Destination, fi); link {
			c.Link, c.Target = c.Destination, target
			return fmt.Sprintf("%s is a link to %s; replace it with a regular file first", c.Destination, target)
		}
		if fi.Mode().IsRegular() {
			if data, rerr := ReadInstalled(c.Destination); rerr == nil {
				if _, derr := formatNamed(format).decode(data); derr != nil {
					return fmt.Sprintf("%s: %v", c.Destination, parseFault(data, format, derr))
				}
			}
		}
	}
	return err.Error()
}
