// Package vet holds the approval ledger of ADR 0012: the digest of a
// vendored component, the dotcrate.vetted file that approves digests,
// and the install gate that refuses a selected vendored component whose
// digest it does not hold. It sits below internal/app and internal/check
// so the CLI, the facade and check share one gate.
package vet

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// LedgerPath is the approval ledger's path in a config.
func LedgerPath(repoRoot string) string {
	return filepath.Join(repoRoot, manifest.LedgerName)
}

// DigestFormat names the digest algorithm and layout an entry uses.
const DigestFormat = "sha256-v1"

// DigestFiles returns the sha256-v1 digest of a component's files, keyed
// by slash-separated path relative to the component: paths sorted by
// their bytes, each file adding path, NUL, its length in decimal ASCII,
// NUL, and its content.
func DigestFiles(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths) // Go compares strings by bytes
	d := NewDigester()
	for _, p := range paths {
		d.Next(p, int64(len(files[p])))
		_, _ = d.Write(files[p]) // a hash never fails
	}
	return d.Sum()
}

// Digester computes the digest DigestFiles does from a stream, so a
// large component need not be in memory. Per file, in the byte order of
// the paths, call Next and then Write exactly size bytes of content.
type Digester struct{ h hash.Hash }

// NewDigester returns a Digester that has seen no file.
func NewDigester() Digester { return Digester{sha256.New()} }

// Next starts the file at path, slash-separated, with size bytes.
func (d Digester) Next(path string, size int64) {
	d.h.Write([]byte(path))
	d.h.Write([]byte{0})
	d.h.Write([]byte(strconv.FormatInt(size, 10)))
	d.h.Write([]byte{0})
}

func (d Digester) Write(p []byte) (int, error) { return d.h.Write(p) }

// Sum is the digest of the files written so far.
func (d Digester) Sum() string { return DigestFormat + ":" + hex.EncodeToString(d.h.Sum(nil)) }

// Item is one vendored component as the gate sees it. Source is the
// directory under upstream/ its files resolve into, and Rel their path
// inside that source (slash-separated), which locates the component in
// an upstream snapshot. Err is set when the component cannot be approved
// at all (it resolves outside upstream/ or holds a non-regular file);
// Digest and Files are empty then.
type Item struct {
	Component components.Component
	Source    string
	Rel       string
	Digest    string
	Files     map[string][]byte
	Err       error
}

// Key is the component's origin/name, as overrides and the ledger name it.
func (it Item) Key() string { return it.Component.Key() }

// inspect reports whether c is vendored and, when it is, reads its files
// from the tree it resolves to. A component is vendored when it was
// found under upstream/ or its directory or any file in it resolves
// into upstream/; a vendored component must be plain files inside
// upstream/, checked without following links.
func inspect(repoRoot string, c components.Component) (Item, bool, error) {
	it := Item{Component: c}
	upLexical := filepath.Join(repoRoot, "upstream")
	upReal, err := filepath.EvalSymlinks(upLexical)
	if errors.Is(err, fs.ErrNotExist) {
		upReal = ""
	} else if err != nil {
		return it, false, err
	}
	resolved, err := filepath.EvalSymlinks(c.Path)
	if err != nil {
		return it, false, err
	}
	foundUnder := within(upLexical, c.Path)
	resolvesInto := upReal != "" && within(upReal, resolved)
	if !foundUnder && !resolvesInto {
		// an own component is vendored when a file in it links into upstream/
		linked, err := linksInto(c.Path, upReal)
		if err != nil {
			return it, false, err
		}
		if linked == "" {
			return it, false, nil
		}
		it.Err = fmt.Errorf("%s links into upstream/, or is a junction dotcrate cannot resolve; a vendored component must be plain files", textfmt.EscapeLine(linked))
		return it, true, nil
	}
	if !resolvesInto {
		it.Err = fmt.Errorf("%s resolves outside upstream/ (to %s)", textfmt.EscapeLine(c.Path), textfmt.EscapeLine(resolved))
		return it, true, nil
	}
	rel, err := filepath.Rel(upReal, resolved)
	if err != nil {
		return it, false, err
	}
	src, inner, _ := strings.Cut(filepath.ToSlash(rel), "/")
	it.Source, it.Rel = src, inner
	files, err := readPlain(resolved, c)
	if err != nil {
		var nr notRegular
		if errors.As(err, &nr) {
			it.Err = notRegular{c.Path + strings.TrimPrefix(nr.path, resolved)}
			return it, true, nil
		}
		return it, false, err
	}
	it.Files, it.Digest = files, DigestFiles(files)
	return it, true, nil
}

type notRegular struct{ path string }

func (e notRegular) Error() string {
	return textfmt.EscapeLine(e.path) + " is not a regular file; a vendored component must be plain files"
}

// readPlain reads the component's files at dir (already resolved) by
// slash-separated relative path; an agent definition's one path is its
// file name. Any entry that is neither a directory nor a regular file
// fails with notRegular.
func readPlain(dir string, c components.Component) (map[string][]byte, error) {
	files := map[string][]byte{}
	if c.Type == components.Agent {
		fi, err := os.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !fi.Mode().IsRegular() {
			return nil, notRegular{dir}
		}
		data, err := os.ReadFile(dir)
		if err != nil {
			return nil, err
		}
		files[filepath.Base(c.Path)] = data
		return files, nil
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// exact types, so any entry that is neither a plain directory nor a
		// regular file is refused, a Windows junction included whatever
		// mode bits it reports (TestVendoredWithJunctionIsRefused)
		if d.Type() == fs.ModeDir {
			return nil
		}
		if !d.Type().IsRegular() {
			return notRegular{path}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	return files, err
}

// linksInto returns the first entry under path that is neither a plain
// directory nor a regular file and points into upReal, or that is a
// junction or other reparse point dotcrate cannot resolve; "" when none is.
func linksInto(path, upReal string) (string, error) {
	if upReal == "" {
		return "", nil
	}
	found := ""
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// a FIFO, socket or device is no link; the junk gate reports it
		if d.Type() == fs.ModeDir || d.Type().IsRegular() || d.Type()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice) != 0 {
			return nil
		}
		target, ok := linkTarget(p)
		switch {
		case ok && within(upReal, target):
			found = p
			return fs.SkipAll
		case !ok && d.Type()&fs.ModeSymlink == 0:
			found = p // cannot tell where it points, so refuse it
			return fs.SkipAll
		case d.IsDir():
			return fs.SkipDir // its target is not part of this component
		}
		return nil // a dangling link reaches nothing; the junk gate reports it
	})
	return found, err
}

// linkTarget resolves a link or junction. It reads the link first:
// filepath.EvalSymlinks does not follow a Windows junction, and on the
// Windows CI runner it still returns a different path, because it
// expands the temp directory's 8.3 short name.
func linkTarget(p string) (string, bool) {
	r, err := os.Readlink(p)
	if err != nil {
		return "", false
	}
	if !filepath.IsAbs(r) {
		r = filepath.Join(filepath.Dir(p), r)
	}
	t, err := filepath.EvalSymlinks(r)
	return t, err == nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Digest returns the digest of a vendored component as it is in
// upstream/ now, or an error when it is not vendored or cannot be
// approved.
func Digest(repoRoot string, c components.Component) (string, error) {
	it, vendored, err := inspect(repoRoot, c)
	switch {
	case err != nil:
		return "", err
	case !vendored:
		return "", fmt.Errorf("%s is not vendored; only vendored components need approval", c.Key())
	case it.Err != nil:
		return "", it.Err
	}
	return it.Digest, nil
}

// Inspect returns the gate's view of c, and whether c is vendored.
func Inspect(repoRoot string, c components.Component) (Item, bool, error) {
	return inspect(repoRoot, c)
}

// Selected returns the components install.yml selects for any runtime,
// each once, in discovery order.
func Selected(cfg plan.Config) ([]components.Component, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	discovered, err := cfg.Discover()
	if err != nil {
		return nil, err
	}
	resolved, err := components.Resolve(discovered, inst.Overrides)
	if err != nil {
		return nil, err
	}
	picked := map[string]bool{}
	for _, rt := range inst.Runtimes {
		for _, t := range components.Types {
			l, ok := rt.List(t.Dir())
			if !ok || !l.Selected() {
				continue
			}
			sel, err := components.Select(resolved, t, l)
			if err != nil {
				return nil, err
			}
			for _, c := range sel {
				picked[c.Path] = true
			}
		}
	}
	var out []components.Component
	for _, c := range resolved {
		if picked[c.Path] {
			out = append(out, c)
			picked[c.Path] = false
		}
	}
	return out, nil
}

// Pending returns each selected vendored component the ledger does not
// approve, and each that cannot be approved (Err set). A malformed
// ledger fails.
func Pending(cfg plan.Config) ([]Item, error) {
	ledger, err := Load(cfg.RepoRoot)
	if err != nil {
		return nil, err
	}
	sel, err := Selected(cfg)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, c := range sel {
		it, vendored, err := inspect(cfg.RepoRoot, c)
		if err != nil {
			return nil, err
		}
		if vendored && (it.Err != nil || !ledger.Approved(it.Digest)) {
			out = append(out, it)
		}
	}
	return out, nil
}

// Gate refuses, before any runtime mutation, when a selected vendored
// component has no approval or cannot be approved. Install and up call
// it in the CLI and in the facade; core knows nothing of components.
//
// Its refusal wraps ErrUnapproved; a ledger that does not parse does not.
func Gate(cfg plan.Config) error {
	pending, err := Pending(cfg)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	var list strings.Builder
	for _, it := range pending {
		fmt.Fprintf(&list, "\n  %s (%s)", textfmt.EscapeLine(it.Key()), it.Component.Type.Dir())
		if it.Err != nil {
			list.WriteString(": cannot be approved: " + textfmt.EscapeLine(it.Err.Error()))
		}
	}
	return fmt.Errorf("%w: %d selected vendored component(s) not approved; review each with dotcrate review, or deselect it in install.yml:%s",
		ErrUnapproved, len(pending), list.String())
}

// Entry is one ledger line: the approved digest, and as a record the
// component's origin/name, the pin it was vetted at ("-" when none) and
// the date. dotcrate checks only the digest.
type Entry struct {
	Digest string
	Key    string
	Pin    string
	Date   string
}

// String is the ledger line. The key and pin are records only, so
// whitespace in them becomes "_" and an empty one "-": the line keeps
// four fields that Load reads back.
func (e Entry) String() string {
	return strings.Join([]string{e.Digest, field(e.Key), field(e.Pin), field(e.Date)}, " ")
}

func field(s string) string {
	if s = strings.Join(strings.Fields(s), "_"); s == "" {
		return "-"
	}
	return s
}

// parseLine checks one non-comment ledger line and returns its digest.
func parseLine(line string) (string, bool) {
	f := strings.Fields(line)
	if len(f) != 4 || !digestRe.MatchString(f[0]) || !keyRe.MatchString(f[1]) || !dateRe.MatchString(f[3]) {
		return "", false
	}
	return f[0], true
}

// Entry builds the ledger line approving it on date (YYYY-MM-DD), with
// the pin dotcrate.lock holds for its source.
func (it Item) Entry(date string) Entry {
	return Entry{Digest: it.Digest, Key: it.Key(), Pin: "-", Date: date}
}

// EntryAt is Entry with the pin read from the config's dotcrate.lock.
func (it Item) EntryAt(repoRoot, date string) (Entry, error) {
	e := it.Entry(date)
	pins, err := manifest.LoadLockPins(repoRoot)
	if err != nil {
		return e, err
	}
	if p := pins["upstream/"+it.Source]; p != "" {
		e.Pin = p
	}
	return e, nil
}

// ErrUnapproved is what Gate's refusal wraps, and its text opens the
// refusal's message: a selected vendored component that the ledger does
// not approve, or cannot approve.
var ErrUnapproved = errors.New("install refused")

var (
	digestRe = regexp.MustCompile(`^sha256-v1:[0-9a-f]{64}$`)
	keyRe    = regexp.MustCompile(`^[^/\s]+/[^/\s]+$`)
	dateRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// Ledger is the set of approved digests.
type Ledger map[string]bool

// Approved reports whether the ledger approves digest.
func (l Ledger) Approved(digest string) bool { return l[digest] }

// Load reads the config's ledger. Lines may come in any order and repeat
// a digest, so a git conflict between two machines resolves by keeping
// both sides; blank lines and lines starting with # are skipped. A
// missing file approves nothing; a line that does not parse fails.
func Load(repoRoot string) (Ledger, error) {
	data, err := os.ReadFile(LedgerPath(repoRoot))
	if errors.Is(err, fs.ErrNotExist) {
		return Ledger{}, nil
	}
	if err != nil {
		return nil, err
	}
	l := Ledger{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		digest, ok := parseLine(line)
		if !ok {
			return nil, fmt.Errorf("%s:%d: want \"%s:<64 hex> <origin>/<name> <pin> <YYYY-MM-DD>\", got %q", manifest.LedgerName, n, DigestFormat, line)
		}
		l[digest] = true
	}
	return l, sc.Err()
}

// Append adds e to the ledger as one line, creating the file when it is
// missing. It never rewrites or reorders existing lines. Callers hold
// the repo lock exclusively.
func Append(repoRoot string, e Entry) error {
	// a line Load rejects would make every later install refuse
	if _, ok := parseLine(e.String()); !ok {
		return fmt.Errorf("refusing to append a ledger line that does not parse: %q", e.String())
	}
	path := LedgerPath(repoRoot)
	prefix := ""
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 && data[len(data)-1] != '\n' {
		prefix = "\n"
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(prefix + e.String() + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
