package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Ownership is what the install state proves about a path on disk.
type Ownership string

const (
	// OwnershipManaged: DotCrate placed it and it is unchanged since.
	OwnershipManaged Ownership = "managed"
	// OwnershipUnmanaged: DotCrate has no record of placing it, or only
	// seeded it, which leaves it the user's.
	OwnershipUnmanaged Ownership = "unmanaged"
	// OwnershipUncertain: the records and the disk do not settle it.
	OwnershipUncertain Ownership = "uncertain"
)

// Owned is a read-only view of the install state, for telling what on
// disk DotCrate placed. It holds no lock: an install running meanwhile
// may have placed a file it has not recorded yet.
type Owned struct{ st state }

// ReadOwned reads the install state under home. It writes nothing and
// takes no lock, since taking one creates the lock file.
func ReadOwned(home string) (Owned, error) {
	st, err := loadState(home)
	return Owned{st}, err
}

// File says who owns the whole file at path, whose content has the
// SHA-256 sum, in hex. A reader can hash a large file as a stream.
func (o Owned) File(path, sum string) (Ownership, string) {
	e, ok := o.st.Entries[filepath.Clean(path)]
	switch {
	case !ok:
		return OwnershipUnmanaged, ""
	case e.Seeded:
		return OwnershipUnmanaged, "DotCrate seeded it once; it is the user's since"
	case e.keyed():
		return OwnershipUncertain, "the install records hold it as a settings file, not as a whole file"
	case e.Hash == sum:
		return OwnershipManaged, ""
	}
	return OwnershipUncertain, "DotCrate placed this file, and it changed since"
}

// Placed lists, sorted, the recorded paths at or below path that
// DotCrate owns. It does not say whether they still exist.
func (o Owned) Placed(path string) []string {
	path = filepath.Clean(path)
	below := path + string(filepath.Separator)
	var out []string
	for dest, e := range o.st.Entries {
		if !e.Seeded && (dest == path || strings.HasPrefix(dest, below)) {
			out = append(out, dest)
		}
	}
	slices.Sort(out)
	return out
}

// KeyOwner is one path of a settings document with its owner. Values are
// never returned, since a settings file may hold secrets.
type KeyOwner struct {
	Pointer   string // JSON Pointer
	Owner     string // the runtime that recorded it; empty when unmanaged
	Ownership Ownership
}

// Keys says who owns each part of the settings document at path, sorted
// by pointer. It lists every recorded path that still exists and, for
// the rest, the topmost keys that hold nothing recorded, so one pointer
// never contains another. An object that should hold a recorded path and
// no longer does is uncertain. A file recorded whole (a record from
// before it was merged) gives every key that record's answer. A document
// that does not parse is an error that quotes none of it. gone lists the
// recorded paths the document no longer holds.
func (o Owned) Keys(path string, data []byte, format string) (found []KeyOwner, gone []string, err error) {
	doc, err := formatNamed(format).decode(data)
	if err != nil {
		return nil, nil, parseFault(data, format, err)
	}
	rest := OwnershipUnmanaged
	e := o.st.Entries[filepath.Clean(path)]
	if !e.keyed() {
		rest, _ = o.File(path, hashOf(data))
	}
	keys := e.Keys
	var stated [][]string
	for _, p := range slices.Sorted(maps.Keys(keys)) {
		segs := parsePointer(p)
		stated = append(stated, segs)
		if _, ok := getPath(doc, segs); !ok {
			gone = append(gone, p)
		}
	}
	var walk func(obj map[string]any, prefix []string)
	walk = func(obj map[string]any, prefix []string) {
		for _, k := range slices.Sorted(maps.Keys(obj)) {
			segs := append(slices.Clone(prefix), k)
			ptr := pointer(segs)
			if ks, ok := keys[ptr]; ok {
				own := OwnershipManaged
				if ks.Hash != hashOf(canonical(obj[k])) {
					own = OwnershipUncertain
				}
				found = append(found, KeyOwner{Pointer: ptr, Owner: ks.Owner, Ownership: own})
				continue
			}
			own := rest
			if slices.ContainsFunc(stated, func(s []string) bool { return overlaps(s, segs) }) {
				if child, _ := obj[k].(map[string]any); len(child) > 0 {
					walk(child, segs)
					continue
				}
				own = OwnershipUncertain
			}
			found = append(found, KeyOwner{Pointer: ptr, Ownership: own})
		}
	}
	walk(doc, nil)
	slices.SortFunc(found, func(a, b KeyOwner) int { return strings.Compare(a.Pointer, b.Pointer) })
	return found, gone, nil
}

// parseFault says where a document does not parse. The parsers' own
// messages can quote a value, which may be a secret.
func parseFault(data []byte, format string, err error) error {
	if format == FormatTOML {
		if at := (*toml.DecodeError)(nil); errors.As(err, &at) {
			row, _ := at.Position()
			return fmt.Errorf("not valid TOML at line %d", row)
		}
		return errors.New("not valid TOML")
	}
	if at := (*json.SyntaxError)(nil); errors.As(err, &at) {
		end := min(max(at.Offset, 0), int64(len(data)))
		return fmt.Errorf("not valid JSON at line %d", 1+bytes.Count(data[:end], []byte("\n")))
	}
	return errors.New("not one valid JSON object")
}

// SecretShaped returns why path, under home, is where runtimes and tools
// keep credentials, caches, sessions or history, or "" when it is not
// (secret.go). A reader uses it to leave such a path unopened.
func SecretShaped(home, path string) string {
	return secretShaped(filepath.Clean(home), filepath.Clean(path))
}
