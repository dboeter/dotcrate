package core

import (
	"bytes"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/plan"
)

// Key change operations, as MergeChanges reports them.
const (
	ChangeAdd    = "add"    // the owned path is absent and install writes it
	ChangeSet    = "change" // install replaces the value there
	ChangeRemove = "remove" // the fragment dropped the path and install deletes it
	ChangeLeave  = "leave"  // the fragment dropped the path, but its value was edited: install leaves it
	// ChangeParent is a parent object dotcrate created that install removes,
	// because the delete of its last owned key leaves it empty.
	ChangeParent = "remove-parent"
	// ChangeAdopt leaves the value as it is, since it equals the planned
	// one, and starts to manage it: an uninstall then deletes it.
	ChangeAdopt = "adopt"
)

// KeyChange is one owned path install would change at a merge
// destination. Old and New are the values in the destination's format,
// on one line; Old is empty for add, New for remove, leave and adopt. LocalEdit
// marks a change that overwrites a value dotcrate did not write (install
// backs the file up and reports OVERWROTE).
type KeyChange struct {
	Key       string
	Op        string
	Old, New  string
	LocalEdit bool
	// Foreign is a LocalEdit of a key dotcrate has no record of writing, so
	// the value is the user's or another tool's.
	Foreign bool
	// Removed is an add of a key that an earlier install wrote: somebody took
	// it out.
	Removed bool
	// OldItems and NewItems are the entries of Old and New when that is a
	// list. Fields names every key inside the two, sorted: each can hold a
	// secret, as an owned path can.
	OldItems, NewItems []string
	Fields             []string
}

// DestChanges is what install would do to one merge destination.
// Planned is false for a destination only the install state names: the
// plan dropped it, so install only prunes it. Err is the reason install
// cannot merge it (a symlink there or above it, malformed content); install
// refuses a planned destination for it and leaves an unplanned one, unless a
// directory above it is a symlink: then it refuses both.
type DestChanges struct {
	Destination string
	Planned     bool
	Changes     []KeyChange
	Err         error
}

// MergeChanges previews every merge destination the plan or the install
// state names, per owned path, from MergePreview: what install would
// add, change, remove, leave in place, or start to manage as it is.
// Destinations with none of these are omitted. It writes nothing and takes no lock.
func MergeChanges(cfg plan.Config, home string, records []plan.Record) ([]DestChanges, error) {
	if err := Validate(cfg, home, records); err != nil {
		return nil, err
	}
	st, err := loadState(home)
	if err != nil {
		return nil, err
	}
	groups := groupMerges(records)
	dests := slices.Collect(maps.Keys(groups))
	// as prune does: a destination any record claims is not pruned, even
	// when a render record now places it whole
	claimed := plannedDests(records)
	for dest, e := range st.Entries {
		if e.keyed() && !claimed[dest] {
			dests = append(dests, dest)
		}
	}
	slices.Sort(dests)
	var out []DestChanges
	for _, dest := range dests {
		recs, planned := groups[dest]
		dc := DestChanges{Destination: dest, Planned: planned}
		if dc.Err = blockedPlace(home, dest); dc.Err == nil {
			dc.Changes, dc.Err = destChanges(cfg, st, dest, recs)
		}
		if dc.Err != nil || len(dc.Changes) > 0 {
			out = append(out, dc)
		}
	}
	return out, nil
}

// destChanges compares dest as it is with what the merge MergePreview
// runs leaves there, over every path the plan wants or the state holds,
// and the parents dotcrate created that it removes.
func destChanges(cfg plan.Config, st state, dest string, recs []plan.Record) ([]KeyChange, error) {
	after, res, err := previewMerge(cfg, st, dest, recs)
	if err != nil {
		return nil, err
	}
	want, err := groupPaths(cfg, recs)
	if err != nil {
		return nil, err
	}
	format := mergeFormat(st, dest, recs)
	before, err := readMergeDest(dest, format)
	if err != nil {
		return nil, err
	}
	// no bytes: dest is absent and install leaves it so, as when prune
	// only drops the entry of a file the user deleted
	var afterObj map[string]any
	if len(after) > 0 {
		if afterObj, err = format.decode(after); err != nil {
			return nil, err
		}
	}
	show := format.show
	stated := st.Entries[filepath.Clean(dest)].Keys
	paths := map[string][]string{}
	wanted := map[string]bool{}
	for _, w := range want {
		paths[w.ptr] = w.segs
		wanted[w.ptr] = true
	}
	for p := range stated {
		if _, ok := paths[p]; !ok {
			paths[p] = parsePointer(p)
		}
	}
	var out []KeyChange
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		segs := paths[p]
		old, had := getPath(before.doc, segs)
		nu, has := getPath(afterObj, segs)
		c := KeyChange{Key: p}
		switch {
		case had && has && bytes.Equal(canonical(old), canonical(nu)):
			if wanted[p] { // equal: nothing to write
				if ks, ours := stated[p]; ours && ks.Hash == hashOf(canonical(old)) {
					continue
				}
				c.Op, c.Old = ChangeAdopt, show(old)
				break
			}
			// a dropped path whose value install keeps: it was edited, since
			// prune deletes an unedited one and owned values are scalars or
			// arrays, so no wanted path can write it back
			c.Op, c.Old = ChangeLeave, show(old)
		case had && has:
			c.Op, c.Old, c.New = ChangeSet, show(old), show(nu)
			_, ours := stated[p]
			c.LocalEdit = res.overwrote[p]
			c.Foreign = c.LocalEdit && !ours
		case has:
			c.Op, c.New = ChangeAdd, show(nu)
			_, c.Removed = stated[p]
		case had:
			c.Op, c.Old = ChangeRemove, show(old)
		default:
			continue // dropped and already gone
		}
		c.OldItems, c.NewItems = items(old, show), items(nu, show)
		c.Fields = fieldsIn(old, nu)
		out = append(out, c)
	}
	for _, p := range st.Entries[filepath.Clean(dest)].Created {
		old, had := getPath(before.doc, parsePointer(p))
		if _, has := getPath(afterObj, parsePointer(p)); had && !has {
			out = append(out, KeyChange{Key: p, Op: ChangeParent, Old: show(old), Fields: fieldsIn(old)})
		}
	}
	slices.SortStableFunc(out, func(a, b KeyChange) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// items is each entry of a list as show writes it, and nil for another value.
func items(v any, show func(any) string) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		out = append(out, show(e))
	}
	return out
}

// fieldsIn names every key inside vs, at any depth.
func fieldsIn(vs ...any) []string {
	names := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for name, e := range x {
				names[name] = true
				walk(e)
			}
		}
	}
	for _, v := range vs {
		walk(v)
	}
	return slices.Sorted(maps.Keys(names))
}
