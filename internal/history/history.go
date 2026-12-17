// Package history keeps one config's record of source changes: which
// commits a source moved between, what that did to its components, how
// the run ended, and the reason the operator gave (ADR 0020). It is a
// machine-local journal for people. It authorizes nothing: no gate reads
// it, it holds no digest, and losing it loses only the explanation.
package history

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dboeter/dotcrate/internal/core"
)

// Version is the record format this build writes. A reader skips a line
// of another version and keeps it in the file.
const Version = 1

// Retention, per source. Failed runs and postponements have limits of
// their own, so a remote that stays down cannot push out the changes that
// happened.
const (
	KeptChanges   = 50
	KeptFailed    = 10
	KeptPostponed = 10
)

// NoteMax is the longest reason, in bytes.
const NoteMax = 2000

// maxFile, maxLine and maxLines bound what is read: room for the whole
// retention of more than a hundred sources. A file above is no history,
// and Append drops the oldest lines to stay below. Variables for tests.
var (
	maxFile  = 4 << 20
	maxLine  = 256 << 10
	maxLines = 10_000
)

// Kind is what ran.
type Kind string

const (
	Update Kind = "update" // a newer revision: dotcrate update, or a staged update applied
	Return Kind = "return" // an earlier revision, staged and applied
	Add    Kind = "add"    // dotcrate add: a new source, or more components of one
	Fetch  Kind = "fetch"  // install's fetch, which changes files and never a pin
	// Postpone is a decision, not a run: the operator put off moving From
	// to Proposed. It has no outcome and no To, and it changes nothing.
	Postpone Kind = "postpone"
)

// Outcome is how a run ended for one source.
type Outcome string

const (
	Applied Outcome = "applied" // the run succeeded
	Partial Outcome = "partial" // the run failed after it changed the source's pin or files
	Failed  Outcome = "failed"  // the run failed and the source is as it was
)

// Component is one component a run changed. Approved says this run
// recorded its approval; the ledger alone says whether it is approved.
type Component struct {
	ID       string `json:"id"`     // <type>/<origin>/<name>
	Change   string `json:"change"` // added, changed or removed
	Approved bool   `json:"approved,omitempty"`
}

// componentList decodes one component at a time and stops at the first
// that names nothing: a line of empty objects would otherwise take many
// times its own size in memory.
type componentList []Component

func (l *componentList) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return err
	}
	for dec.More() {
		var c Component
		if err := dec.Decode(&c); err != nil {
			return err
		}
		if c.ID == "" || c.Change == "" {
			return errors.New("a component without an ID or a change")
		}
		*l = append(*l, c)
	}
	return nil
}

// Record is one line of the history: one run on one source. From and To
// are the source's commits in the lock file before and after, by content
// path, as they were read from disk; Proposed is what the run was asked
// to pin, when it was asked for exact commits.
type Record struct {
	Version    int               `json:"v"`
	ID         string            `json:"id"`
	At         time.Time         `json:"at"`
	Kind       Kind              `json:"kind"`
	Outcome    Outcome           `json:"outcome,omitempty"`
	Source     string            `json:"source"`
	Ref        string            `json:"ref,omitempty"`
	RefFrom    string            `json:"refFrom,omitempty"` // the ref before, when the run changed it
	From       map[string]string `json:"from,omitempty"`
	To         map[string]string `json:"to,omitempty"`
	Proposed   map[string]string `json:"proposed,omitempty"`
	Components componentList     `json:"components,omitempty"`
	Note       string            `json:"note,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// Log is a history as read: its records, oldest first, and how many
// lines this build could not read (damaged, or of a newer version).
type Log struct {
	Records    []Record
	Unreadable int
}

// CleanNote trims a reason and refuses one that cannot be kept as typed.
func CleanNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if !utf8.ValidString(note) {
		return "", errors.New("the reason is not valid UTF-8")
	}
	if len(note) > NoteMax {
		return "", fmt.Errorf("the reason is %d bytes; the limit is %d", len(note), NoteMax)
	}
	return note, nil
}

// line is one line of the file and, when this build can read it, its
// record. raw is a part of the file's bytes, not a copy.
type line struct {
	raw []byte
	rec *Record
}

// lines calls fn for each line of data that is not blank.
func lines(data []byte, fn func(line)) {
	for raw := range bytes.SplitSeq(data, []byte("\n")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		l := line{raw: raw}
		var r Record
		if len(raw) <= maxLine && json.Unmarshal(raw, &r) == nil && r.valid() {
			l.rec = &r
		}
		fn(l)
	}
}

func (r Record) valid() bool {
	if r.Version != Version || r.ID == "" || r.Source == "" || r.At.IsZero() {
		return false
	}
	switch r.Kind {
	case Update, Return, Add, Fetch:
		return r.Outcome == Applied || r.Outcome == Partial || r.Outcome == Failed
	case Postpone:
		return r.Outcome == "" && len(r.Proposed) > 0
	}
	return false
}

// Load reads the history at path. A missing file is an empty history; a
// line it cannot read is counted and skipped, so damage to one record
// hides no other.
func Load(path string) (Log, error) {
	data, err := readFile(path)
	if err != nil {
		return Log{}, err
	}
	var out Log
	lines(data, func(l line) {
		if l.rec == nil {
			out.Unreadable++
		} else {
			out.Records = append(out.Records, *l.rec)
		}
	})
	return out, nil
}

// readFile reads the whole history, which holds nothing when it is
// missing. It never waits on a FIFO and never reads a device or a file
// too large to be a history: every verb reads this file under the repo
// lock, so a bad one must fail at once.
func readFile(path string) ([]byte, error) {
	f, err := core.OpenRead(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat() // the opened file, not what the path names by now
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file: move it away to start a new history", path)
	}
	var buf bytes.Buffer
	buf.Grow(int(min(fi.Size(), int64(maxFile))) + bytes.MinRead)
	if _, err := io.Copy(&buf, io.LimitReader(f, int64(maxFile)+1)); err != nil {
		return nil, err
	}
	data := buf.Bytes()
	if n := bytes.Count(data, []byte("\n")); n > maxLines {
		return nil, fmt.Errorf("%s has %d lines or more, the limit is %d: move it away to start a new one", path, n, maxLines)
	}
	if len(data) > maxFile {
		return nil, fmt.Errorf("%s is larger than %d bytes, which no source history is: move it away to start a new one", path, maxFile)
	}
	return data, nil
}

// Append adds records to the history at path, creating it when it is
// missing, and drops what retention no longer keeps. Lines this build
// cannot read stay. Callers hold the config's repo lock exclusively.
func Append(path string, recs ...Record) error {
	var add []byte
	for i := range recs {
		recs[i].Version = Version
		if recs[i].ID == "" {
			b := make([]byte, 8)
			if _, err := rand.Read(b); err != nil {
				return err
			}
			recs[i].ID = hex.EncodeToString(b)
		}
		if recs[i].At.IsZero() {
			recs[i].At = time.Now().UTC()
		}
		if !recs[i].valid() {
			return fmt.Errorf("refusing to append a history record that does not read back: %+v", recs[i])
		}
		b, err := json.Marshal(recs[i])
		if err != nil {
			return err
		}
		if len(b) > maxLine {
			return fmt.Errorf("the record of %s is %d bytes; the limit is %d", recs[i].Source, len(b), maxLine)
		}
		add = append(append(add, b...), '\n')
	}
	if len(add) == 0 {
		return nil
	}
	// the reasons are the operator's own words: private to the account
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	old, err := readFile(path)
	if err != nil {
		return err
	}
	// a write cut short leaves a last line without its ending: end it, so
	// it costs that one record only
	if len(old) > 0 && old[len(old)-1] != '\n' {
		add = append([]byte("\n"), add...)
	}
	var all []line
	lines(append(old[:len(old):len(old)], add...), func(l line) { all = append(all, l) })
	kept := retain(all)
	// blank lines count when the file is read: a rewrite drops them
	if len(kept) < len(all) || len(old)+len(add) > maxFile || bytes.Count(old, []byte("\n"))+len(recs)+1 > maxLines {
		return replace(path, kept)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(add)
	return errors.Join(werr, f.Sync(), f.Close())
}

// retain drops each source's oldest records over the limits.
func retain(lines []line) []line {
	type bucket struct {
		source string
		limit  int
		kind   string
	}
	left := map[bucket]int{}
	drop := make([]bool, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		r := lines[i].rec
		if r == nil {
			continue
		}
		b := bucket{r.Source, KeptChanges, "change"}
		switch {
		case r.Kind == Postpone:
			b = bucket{r.Source, KeptPostponed, "postponed"}
		case r.Outcome == Failed:
			b = bucket{r.Source, KeptFailed, "failed"}
		}
		left[b]++
		drop[i] = left[b] > b.limit
	}
	// the file stays readable however many sources it covers
	size, count := 0, 0
	for i, l := range lines {
		if !drop[i] {
			size, count = size+len(l.raw)+1, count+1
		}
	}
	for i := 0; i < len(lines) && (size > maxFile || count > maxLines); i++ {
		if !drop[i] {
			drop[i] = true
			size, count = size-len(lines[i].raw)-1, count-1
		}
	}
	// a dropped record may be the only proof that a postponement is over:
	// that postponement goes with it, or it would come back. Newest first,
	// because a postponement can be the proof for an older one itself.
	proof, kept := map[string]bool{}, map[string]bool{}
	for i := len(lines) - 1; i >= 0; i-- {
		r := lines[i].rec
		if r == nil {
			continue
		}
		if r.Kind == Postpone {
			k := revisionKey(r.Source, r.Proposed)
			drop[i] = drop[i] || proof[k] && !kept[k]
		}
		for _, pins := range []map[string]string{r.From, r.To} {
			k := revisionKey(r.Source, pins)
			proof[k] = true
			kept[k] = kept[k] || !drop[i]
		}
	}
	var out []line
	for i, l := range lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return out
}

// revisionKey is source at pins as a map key.
func revisionKey(source string, pins map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q", source)
	for _, p := range slices.Sorted(maps.Keys(pins)) {
		fmt.Fprintf(&b, " %q=%q", p, pins[p])
	}
	return b.String()
}

// shows reports whether the source was at pins before or after r.
func (r Record) shows(pins map[string]string) bool {
	return maps.Equal(r.From, pins) || maps.Equal(r.To, pins)
}

// replace writes the file anew through a temp file and rename, so a
// crash leaves the old history or the new one.
func replace(path string, lines []line) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".history-") // 0600
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, l := range lines {
		buf.Write(l.raw)
		buf.WriteByte('\n')
	}
	_, werr := f.Write(buf.Bytes())
	err = errors.Join(werr, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Postponed is the record that put off moving source to exactly pins, or
// nil when there is none, or when a later record shows the source at
// those pins, before its run or after it: a git pull can bring the source
// there without a record of its own. It is keyed to the revision, not to where the source was: going
// to a third revision and back does not lose the decision.
func (l Log) Postponed(source string, pins map[string]string) *Record {
	for i := len(l.Records) - 1; i >= 0; i-- {
		r := &l.Records[i]
		switch {
		case r.Source != source:
		case r.Kind == Postpone && maps.Equal(r.Proposed, pins):
			return r
		case r.shows(pins):
			return nil
		}
	}
	return nil
}

// Waiting is the newest postponement of source, when it is still open and
// was made at the pins the source has now; otherwise nil.
func (l Log) Waiting(source string, pins map[string]string) *Record {
	for i := len(l.Records) - 1; i >= 0; i-- {
		r := &l.Records[i]
		if r.Source != source || r.Kind != Postpone {
			continue
		}
		if maps.Equal(r.From, pins) && l.Postponed(source, r.Proposed) == r {
			return r
		}
		return nil
	}
	return nil
}

// Revision is a set of pins a source had. ID names it within the history
// as it is now. Since is when a run moved the source there, and Until when
// one moved it away; either is zero when no record says so. Note is the
// reason given for moving there.
type Revision struct {
	ID           string
	Pins         map[string]string
	Since, Until time.Time
	Note         string
}

// Revisions lists each set of pins the records of source show it had,
// the most recently used first. A revision that was only proposed is not
// in it.
func (l Log) Revisions(source string) []Revision {
	var out []Revision // oldest use first
	use := func(id string, pins map[string]string) *Revision {
		r := Revision{Pins: pins}
		if i := slices.IndexFunc(out, func(o Revision) bool { return maps.Equal(o.Pins, pins) }); i >= 0 {
			r = out[i]
			out = slices.Delete(out, i, i+1)
		}
		r.ID = id
		out = append(out, r)
		return &out[len(out)-1]
	}
	for _, r := range l.Records {
		if r.Source != source || r.Kind == Postpone {
			continue
		}
		moved := !maps.Equal(r.From, r.To)
		if len(r.From) > 0 {
			if from := use(r.ID+".from", r.From); moved {
				from.Until = r.At
			}
		}
		if moved && len(r.To) > 0 {
			to := use(r.ID+".to", r.To)
			to.Since, to.Until, to.Note = r.At, time.Time{}, r.Note
		}
	}
	slices.Reverse(out)
	return out
}

// ProposedID names the pins a postponement put off, as Revision.ID names
// pins a source had.
func (r Record) ProposedID() string { return r.ID + ".proposed" }

// Find returns the pins that id, a Revision.ID or a ProposedID, names for
// source, and whether the source ever had them.
func (l Log) Find(source, id string) (pins map[string]string, had, ok bool) {
	for _, r := range l.Records {
		if r.Source == source && r.Kind == Postpone && r.ProposedID() == id {
			pins, ok = r.Proposed, true
		}
	}
	for _, r := range l.Revisions(source) {
		if r.ID == id || (ok && maps.Equal(r.Pins, pins)) {
			return r.Pins, true, true
		}
	}
	return pins, false, ok
}
