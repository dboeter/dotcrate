package core

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/plan"
)

// linkedDir returns an error naming the first existing directory strictly
// between home and dest that is a symlink, and its target (ADR 0010). A
// write or delete below it would land in a tree another installer owns.
// home itself is not checked: a user may reach their home through a link.
func linkedDir(home, dest string) error {
	home = filepath.Clean(home)
	rel, err := filepath.Rel(home, filepath.Clean(dest))
	if err != nil {
		return err
	}
	segs := strings.Split(rel, string(os.PathSeparator))
	dir := home
	for _, s := range segs[:len(segs)-1] {
		dir = filepath.Join(dir, s)
		fi, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // nothing below exists yet: install creates real directories
		}
		if err != nil {
			return err
		}
		if target, link := linkAt(dir, fi); link {
			return linkedError{dir, target, dest}
		}
		if !fi.IsDir() {
			return nil // the write fails on its own and names the file
		}
	}
	return nil
}

// linkedError is linkedDir's refusal: the directory link leads to target.
type linkedError struct{ link, target, dest string }

func (e linkedError) Error() string {
	return fmt.Sprintf("%s is a symlink to %s; replace it with a real directory before dotcrate manages %s (dotcrate import says how)", e.link, e.target, e.dest)
}

// linkOf is the link that a refusal of linkedDir names, or "".
func linkOf(err error) string {
	l := linkedError{}
	_ = errors.As(err, &l)
	return l.link
}

// linkAt reports whether what fi describes at p leads elsewhere, and
// where. Go gives a Windows junction ModeIrregular, not ModeSymlink.
func linkAt(p string, fi fs.FileInfo) (target string, link bool) {
	if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return "", false
	}
	target, err := os.Readlink(p)
	return target, err == nil || fi.Mode()&fs.ModeSymlink != 0
}

// placeFor returns an error when a file cannot stand at dest because of
// what does: a directory there, or a file where a directory must be.
func placeFor(home, dest string) error {
	home, dest = filepath.Clean(home), filepath.Clean(dest)
	if fi, err := os.Stat(dest); err == nil && fi.IsDir() {
		return fmt.Errorf("%s is a directory, and a file must go there; move it away", dest)
	}
	for dir := filepath.Dir(dest); dir != home && within(home, dir); dir = filepath.Dir(dir) {
		fi, err := os.Stat(dir)
		if err == nil && !fi.IsDir() {
			return fmt.Errorf("%s is a file, and %s needs a directory there; move it away", dir, dest)
		}
		if err == nil {
			return nil // and so are the directories above it
		}
	}
	return nil
}

// readable returns an error when something stands at dest that install
// cannot read, so can neither compare nor back up.
func readable(dest string) error {
	f, err := openInstalled(dest)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// gateFiles checks what an install reads besides the merge destinations,
// before it writes: that each planned file can stand and be read, and that
// each file an earlier install placed and the plan dropped can be read.
func gateFiles(home string, st state, records []plan.Record) error {
	for _, r := range records {
		err := placeFor(home, r.Destination)
		if err == nil && r.Kind == plan.KindRender {
			err = readable(filepath.Clean(r.Destination))
		}
		if err != nil {
			return recordErr(r, err)
		}
	}
	planned, superseded := plannedDests(records), supersededDirs(records)
	for _, dest := range slices.Sorted(maps.Keys(st.Entries)) {
		e := st.Entries[dest]
		if planned[dest] || e.Seeded || e.keyed() {
			continue
		}
		if _, _, err := removeAction(dest, e, superseded[filepath.Dir(dest)]); err != nil {
			return fmt.Errorf("stated destination %s: %w", dest, err)
		}
	}
	return nil
}

// belowFile reports whether a file stands where a directory above dest
// was, so nothing can be at dest.
func belowFile(dest string) bool {
	for dir := filepath.Dir(dest); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if fi, err := os.Stat(dir); err == nil {
			return !fi.IsDir()
		}
	}
	return false
}

// gateDirs runs linkedDir over every destination a run may write or
// delete: the planned ones, and the stated ones prune or uninstall
// removes. A stated destination fails the run rather than being left,
// because leaving it would drop ownership of a file dotcrate placed.
func gateDirs(home string, st state, records []plan.Record) error {
	for _, r := range records {
		if err := linkedDir(home, r.Destination); err != nil {
			return recordErr(r, err)
		}
	}
	for _, dest := range slices.Sorted(maps.Keys(st.Entries)) {
		if st.Entries[dest].Seeded {
			continue // never touched after placement
		}
		if err := linkedDir(home, dest); err != nil {
			return fmt.Errorf("stated destination %s: %w", dest, err)
		}
	}
	return nil
}
