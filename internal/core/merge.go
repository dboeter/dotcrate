package core

import (
	"bytes"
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

	"github.com/pelletier/go-toml/v2"

	"github.com/dboeter/dotcrate/internal/plan"
)

// FormatJSON is the merge format of strict JSON files (the record
// argument); FormatTOML (toml.go) is the other.
const FormatJSON = "json"

// docFormat is a merge format: how a settings document (or fragment)
// decodes, how a merge writes it back, and how one value shows.
type docFormat interface {
	// stateName is the format as the install state records it.
	stateName() string
	// decode parses a whole document; its root must be an object. The error
	// leaves out the parser's own message, which can quote a value.
	decode(data []byte) (map[string]any, error)
	// checkShape refuses an existing file the write cannot edit at paths.
	checkShape(dest string, raw []byte, paths [][]string) error
	// encode is what a merge writes over t: after, touching only paths
	// where the format edits in place.
	encode(t mergeTarget, after map[string]any, paths [][]string) ([]byte, error)
	// show writes a value on one line.
	show(v any) string
}

var formats = map[string]docFormat{FormatJSON: jsonFormat{}, FormatTOML: tomlFormat{}}

// formatNamed is the format a record argument or state entry names; an
// empty name is JSON, the default before formats were recorded.
func formatNamed(name string) docFormat {
	if f, ok := formats[name]; ok {
		return f
	}
	return jsonFormat{}
}

// jsonFormat re-encodes the whole file with sorted keys.
type jsonFormat struct{}

// stateName is empty, so a JSON entry reads as it did before formats.
func (jsonFormat) stateName() string { return "" }

func (jsonFormat) decode(data []byte) (map[string]any, error) {
	v, err := decodeJSON(data)
	if at := (*json.SyntaxError)(nil); errors.As(err, &at) {
		end := min(max(at.Offset, 0), int64(len(data)))
		return nil, fmt.Errorf("not valid JSON at line %d", 1+bytes.Count(data[:end], []byte("\n")))
	}
	if err != nil {
		return nil, errors.New("not one valid JSON object")
	}
	doc, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("does not hold a JSON object")
	}
	return doc, nil
}

func (jsonFormat) checkShape(string, []byte, [][]string) error { return nil }

func (jsonFormat) encode(_ mergeTarget, after map[string]any, _ [][]string) ([]byte, error) {
	return encodeJSON(after, "  "), nil
}

func (jsonFormat) show(v any) string { return string(canonical(v)) }

// ErrMergeConflict fails a merge whose destination changed between the
// read and the rename: the runtime wrote it during the install.
var ErrMergeConflict = errors.New("merge conflict")

// beforeMergeRename is a test seam: it runs after the merged file is
// staged and backed up, and before the destination is re-read for a
// conflict.
var beforeMergeRename func(dest string)

// keyState is one owned path of a merge destination: who owns it and
// the hash of the canonical value dotcrate last wrote there.
type keyState struct {
	Owner string `json:"owner"`
	Hash  string `json:"hash"`
}

// owned is one owned path of a fragment: a JSON Pointer to a leaf, a
// scalar or an array, owned whole.
type owned struct {
	ptr   string
	segs  []string
	value any
	canon []byte
	owner string
	// rendered: a renderer builds the fragment, so no file of the config has it
	rendered bool
}

// mergeTarget is a merge destination as read: doc is empty and existed
// false when the file is missing.
type mergeTarget struct {
	raw     []byte
	existed bool
	doc     map[string]any
	mode    fs.FileMode
	path    string
	format  docFormat
}

// decodeJSON parses one JSON value. UseNumber keeps number literals as
// written, so large integers survive a rewrite.
func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after the JSON value")
	}
	return v, nil
}

// encodeJSON is the one encoding of merged values: sorted object keys,
// and no HTML escaping, so "a && b" stays readable.
func encodeJSON(v any, indent string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		panic(err) // only decoded JSON reaches here, which always encodes
	}
	return buf.Bytes()
}

// canonical is the comparison and hash form of a value. A value holding
// a type only TOML decodes (a float, a date, a time) is its TOML text
// behind "toml:", which keeps the type: 1.0 differs from 1, a date from
// its string, and nan or inf need no JSON encoding. Every other value is
// its JSON encoding, which never starts with "toml:", so the two forms
// cannot collide, and JSON values (numbers decode as json.Number) keep
// the hashes dotcrate recorded before.
func canonical(v any) []byte {
	if tomlOnly(v) {
		if s, err := tomlValue(v); err == nil {
			return []byte("toml:" + s)
		}
	}
	return bytes.TrimSuffix(encodeJSON(v, ""), []byte("\n"))
}

func tomlOnly(v any) bool {
	switch x := v.(type) {
	case float64, time.Time, toml.LocalDate, toml.LocalTime, toml.LocalDateTime:
		return true
	case []any:
		return slices.ContainsFunc(x, tomlOnly)
	case map[string]any:
		for _, e := range x {
			if tomlOnly(e) {
				return true
			}
		}
	}
	return false
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func pointer(segs []string) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString("/" + pointerEscaper.Replace(s))
	}
	return b.String()
}

// fragmentPaths reads a merge record's fragment and returns its owned
// paths, sorted by pointer. A record with a renderer takes its fragment
// from the renderer, given the config the plan was composed from (ADR
// 0009); one without reads its source file.
func fragmentPaths(cfg plan.Config, r plan.Record) ([]owned, error) {
	var data []byte
	var err error
	if r.Renderer != "" {
		data, err = Render(cfg, r)
	} else {
		data, err = os.ReadFile(r.Source)
	}
	if err != nil {
		return nil, err
	}
	obj, err := formatNamed(r.Argument).decode(data)
	if err != nil {
		return nil, fmt.Errorf("fragment %s: %w", r.Source, err)
	}
	var out []owned
	if err := collectOwned(obj, nil, r.Owner, &out); err != nil {
		return nil, fmt.Errorf("fragment %s: %w", r.Source, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("fragment %s owns no keys", r.Source)
	}
	for i := range out {
		out[i].rendered = r.Renderer != ""
	}
	slices.SortFunc(out, func(a, b owned) int { return strings.Compare(a.ptr, b.ptr) })
	return out, nil
}

// OwnedPaths returns the owned paths of a merge record's fragment, as
// sorted JSON Pointers. Adapters use it to refuse a fragment that would
// own keys their runtime keeps per machine.
func OwnedPaths(cfg plan.Config, r plan.Record) ([]string, error) {
	paths, err := fragmentPaths(cfg, r)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p.ptr
	}
	return out, nil
}

// collectOwned recurses into objects; every scalar and array is a leaf.
// An empty object would own nothing and is rejected as ambiguous.
func collectOwned(obj map[string]any, prefix []string, owner string, out *[]owned) error {
	if len(obj) == 0 {
		return fmt.Errorf("empty object at %q", pointer(prefix))
	}
	for k, v := range obj {
		if strings.ContainsAny(k, "|\n\x00") {
			return fmt.Errorf("key %q contains a forbidden character", k)
		}
		segs := append(slices.Clone(prefix), k)
		if child, ok := v.(map[string]any); ok {
			if err := collectOwned(child, segs, owner, out); err != nil {
				return err
			}
			continue
		}
		*out = append(*out, owned{ptr: pointer(segs), segs: segs, value: v, canon: canonical(v), owner: owner})
	}
	return nil
}

// overlaps reports whether one path equals or prefixes the other,
// segment by segment, so /a and /ab do not overlap.
func overlaps(a, b []string) bool {
	n := min(len(a), len(b))
	return slices.Equal(a[:n], b[:n])
}

// readMergeDest reads a merge destination and refuses what a merge must
// not rewrite: a symlink (the rename would replace the link and cut its
// target out of the configuration), a non-regular file, malformed JSON,
// or a root that is not an object.
func readMergeDest(dest string, format docFormat) (mergeTarget, error) {
	t := mergeTarget{doc: map[string]any{}, mode: 0o644, path: dest, format: format}
	fi, err := os.Lstat(dest)
	if errors.Is(err, fs.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return t, fmt.Errorf("%s is a symlink; replace it with a regular file before dotcrate manages its keys", dest)
	}
	if !fi.Mode().IsRegular() {
		return t, fmt.Errorf("%s is not a regular file; move it away", dest)
	}
	raw, err := ReadInstalled(dest)
	if err != nil {
		return t, err
	}
	doc, err := format.decode(raw)
	if err != nil {
		return t, fmt.Errorf("%s: %w", dest, err)
	}
	return mergeTarget{raw: raw, existed: true, doc: doc, mode: fi.Mode().Perm(), path: dest, format: format}, nil
}

// editPaths are the paths a TOML edit may touch: wanted, stated, and
// the parents dotcrate created before or now.
func editPaths(want []owned, prior stateEntry, res mergeResult) [][]string {
	seen := map[string]bool{}
	var out [][]string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, parsePointer(p))
		}
	}
	for _, w := range want {
		add(w.ptr)
	}
	for p := range prior.Keys {
		add(p)
	}
	for _, p := range prior.Created {
		add(p)
	}
	for _, p := range res.created {
		add(p)
	}
	return out
}

// mergeFormat is the format of a destination: its records', else the
// one the state recorded (JSON before formats were recorded).
func mergeFormat(st state, dest string, recs []plan.Record) docFormat {
	if len(recs) > 0 {
		return formatNamed(recs[0].Argument)
	}
	return formatNamed(st.Entries[dest].Format)
}

// checkParents fails when a parent of an owned path holds a non-object,
// unless that value is one dotcrate wrote there and still holds unedited (a
// fragment key that turned from a scalar into an object): prune removes
// it before the merge writes beneath it.
func checkParents(dest string, doc map[string]any, want []owned, stated map[string]keyState) error {
	for _, w := range want {
		cur := doc
		for i, s := range w.segs[:len(w.segs)-1] {
			v, ok := cur[s]
			if !ok {
				break
			}
			m, ok := v.(map[string]any)
			if r, own := stated[pointer(w.segs[:i+1])]; !ok && own && hashOf(canonical(v)) == r.Hash {
				break
			}
			if !ok {
				return fmt.Errorf("%s holds a non-object at %s, a parent of owned path %s", dest, pointer(w.segs[:i+1]), w.ptr)
			}
			cur = m
		}
	}
	return nil
}

func getPath(doc map[string]any, segs []string) (any, bool) {
	cur := doc
	for _, s := range segs[:len(segs)-1] {
		m, ok := cur[s].(map[string]any)
		if !ok {
			return nil, false
		}
		cur = m
	}
	v, ok := cur[segs[len(segs)-1]]
	return v, ok
}

// setPath writes v at segs and returns the pointers of the parent
// objects it had to create.
func setPath(doc map[string]any, segs []string, v any) []string {
	var created []string
	cur := doc
	for i, s := range segs[:len(segs)-1] {
		m, ok := cur[s].(map[string]any)
		if !ok {
			m = map[string]any{}
			cur[s] = m
			created = append(created, pointer(segs[:i+1]))
		}
		cur = m
	}
	cur[segs[len(segs)-1]] = v
	return created
}

// removeCreatedParents climbs from the parent of a deleted leaf and
// removes each parent object dotcrate created that the delete left empty,
// stopping at the first one that holds something or that dotcrate did not
// create.
func removeCreatedParents(doc map[string]any, segs []string, created map[string]bool) {
	for n := len(segs) - 1; n > 0; n-- {
		ptr := pointer(segs[:n])
		v, ok := getPath(doc, segs[:n])
		if m, isObj := v.(map[string]any); !ok || !isObj || len(m) > 0 || !created[ptr] {
			return
		}
		deletePath(doc, segs[:n])
		delete(created, ptr)
	}
}

// deletePath removes the leaf; parents it empties stay in place.
func deletePath(doc map[string]any, segs []string) {
	cur := doc
	for _, s := range segs[:len(segs)-1] {
		m, ok := cur[s].(map[string]any)
		if !ok {
			return
		}
		cur = m
	}
	delete(cur, segs[len(segs)-1])
}

// parsePointer inverts pointer for a stated key.
func parsePointer(p string) []string {
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for i, s := range segs {
		segs[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return segs
}

// mergeResult is what mergeDoc did to a document.
type mergeResult struct {
	write   bool // the document changed
	backup  bool // a local value is overwritten or an owned key deleted
	keys    map[string]keyState
	created []string // parent objects dotcrate created that still hold an owned path
	// overwrote holds the owned paths whose local value the write replaces
	overwrote map[string]bool
	reports   []string
}

// mergeDoc writes every wanted path into doc and removes every stated
// path that is no longer wanted, per the merge semantics: a differing
// value dotcrate did not write is overwritten and reported; a dropped value
// is deleted only while it still hashes to what dotcrate wrote, and a parent
// object dotcrate created that the delete leaves empty goes with it.
func mergeDoc(dest string, doc map[string]any, want []owned, prior stateEntry) mergeResult {
	stated := prior.Keys
	created := map[string]bool{}
	for _, p := range prior.Created {
		created[p] = true
	}
	res := mergeResult{keys: map[string]keyState{}, overwrote: map[string]bool{}}
	wanted := map[string]bool{}
	for _, w := range want {
		wanted[w.ptr] = true
	}
	// prune first: a dropped path may sit where a wanted one now goes
	var pruned []string
	for _, p := range slices.Sorted(maps.Keys(stated)) {
		if wanted[p] {
			continue
		}
		segs := parsePointer(p)
		c, ok := getPath(doc, segs)
		switch {
		case !ok:
		case hashOf(canonical(c)) == stated[p].Hash:
			deletePath(doc, segs)
			removeCreatedParents(doc, segs, created)
			pruned = append(pruned, p)
			res.write, res.backup = true, true
		case slices.ContainsFunc(want, func(w owned) bool { return strings.HasPrefix(p, w.ptr+"/") }):
			// a wanted value replaces its parent below; that write reports OVERWROTE
		default:
			res.reports = append(res.reports, fmt.Sprintf("DRIFTED %s#%s left in place", dest, p))
		}
	}
	for _, w := range want {
		res.keys[w.ptr] = keyState{Owner: w.owner, Hash: hashOf(w.canon)}
		c, ok := getPath(doc, w.segs)
		if m, isObj := c.(map[string]any); ok && isObj && len(m) == 0 &&
			slices.ContainsFunc(pruned, func(p string) bool { return strings.HasPrefix(p, w.ptr+"/") }) {
			ok = false // only dotcrate's own keys lived here, and prune took them
		}
		if ok {
			cc := canonical(c)
			if bytes.Equal(cc, w.canon) {
				continue
			}
			if r, had := stated[w.ptr]; !had || hashOf(cc) != r.Hash {
				res.backup = true
				res.overwrote[w.ptr] = true
				res.reports = append(res.reports, fmt.Sprintf("OVERWROTE %s#%s", dest, w.ptr))
			}
		}
		for _, p := range setPath(doc, w.segs, w.value) {
			created[p] = true
		}
		res.write = true
	}
	// keep only created parents that still exist and hold an owned path:
	// a later delete beneath them may empty them
	for _, p := range slices.Sorted(maps.Keys(created)) {
		v, _ := getPath(doc, parsePointer(p))
		if _, isObj := v.(map[string]any); !isObj {
			continue
		}
		if slices.ContainsFunc(slices.Collect(maps.Keys(res.keys)), func(k string) bool { return strings.HasPrefix(k, p+"/") }) {
			res.created = append(res.created, p)
		}
	}
	return res
}

// rewriteMerge reads dest, merges want and prunes stated into it in one
// read-modify-write, and returns the keys now owned. recs are dest's
// merge records, as for checkMergeDest. Nothing is written when no owned
// path needs a change.
func rewriteMerge(home string, st state, dest string, recs []plan.Record, want []owned) (mergeResult, error) {
	// the gate's read may be stale: check again what this merge rewrites
	t, err := checkMergeDest(st, dest, recs, want)
	if err != nil {
		return mergeResult{}, err
	}
	prior := st.Entries[dest]
	res := mergeDoc(dest, t.doc, want, prior)
	if !res.write {
		return res, nil
	}
	backupFn := func() error { return nil }
	if res.backup && t.existed {
		backupFn = func() error { return backup(home, dest, t.raw) }
	}
	data, err := t.format.encode(t, t.doc, editPaths(want, prior, res))
	if err != nil {
		return mergeResult{reports: res.reports}, err
	}
	if err := writeMerge(t, data, backupFn); err != nil {
		return mergeResult{reports: res.reports}, err
	}
	return res, nil
}

// writeMerge stages data beside dest with dest's mode, takes the backup,
// then re-reads dest: when it no longer holds what was merged into, the
// runtime wrote it meanwhile, and the merge fails without a write. The
// backup comes first so only the re-read and the rename sit in the race
// window ADR 0004 accepts.
func writeMerge(t mergeTarget, data []byte, backupFn func() error) error {
	dest := t.path
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return stageAndRename(dest, data, t.mode, func() error {
		if err := backupFn(); err != nil {
			return err
		}
		if beforeMergeRename != nil {
			beforeMergeRename(dest)
		}
		// ReadFile follows a link the rename would then replace: refuse
		// anything that is no longer a regular file
		if fi, err := os.Lstat(dest); err == nil && !fi.Mode().IsRegular() {
			return fmt.Errorf("%w: %s is no longer a regular file; re-run dotcrate install", ErrMergeConflict, dest)
		}
		cur, err := ReadInstalled(dest)
		switch {
		case t.existed && err == nil && bytes.Equal(cur, t.raw):
		case !t.existed && errors.Is(err, fs.ErrNotExist):
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		default:
			return fmt.Errorf("%w: %s changed during install; re-run dotcrate install", ErrMergeConflict, dest)
		}
		return nil
	})
}

// mergeGroups holds each merge destination's records, in plan order.
// take hands a destination's records out once, at its first record, so
// one read-modify-write covers all of them.
type mergeGroups map[string][]plan.Record

func (g mergeGroups) take(dest string) ([]plan.Record, bool) {
	recs, ok := g[dest]
	delete(g, dest)
	return recs, ok
}

func groupMerges(records []plan.Record) mergeGroups {
	groups := mergeGroups{}
	for _, r := range records {
		if r.Kind == plan.KindMerge {
			dest := filepath.Clean(r.Destination)
			groups[dest] = append(groups[dest], r)
		}
	}
	return groups
}

func groupPaths(cfg plan.Config, recs []plan.Record) ([]owned, error) {
	var out []owned
	for _, r := range recs {
		paths, err := fragmentPaths(cfg, r)
		if err != nil {
			return nil, recordErr(r, err)
		}
		out = append(out, paths...)
	}
	slices.SortFunc(out, func(a, b owned) int { return strings.Compare(a.ptr, b.ptr) })
	return out, nil
}

// checkMergeDest is the destination half of validation: it reads dest
// and returns it as read. Install and uninstall run it over every merge
// destination before the first mutation; status reports its failure as
// INVALID instead. recs are dest's merge records (none when only prune
// or uninstall applies): with st they give the format and what dotcrate owns.
func checkMergeDest(st state, dest string, recs []plan.Record, want []owned) (mergeTarget, error) {
	t, err := readMergeDest(dest, mergeFormat(st, dest, recs))
	if err != nil {
		return t, err
	}
	prior := st.Entries[dest]
	// the shape check first: its reason is the more precise one
	if t.existed {
		if err := t.format.checkShape(dest, t.raw, editPaths(want, prior, mergeResult{})); err != nil {
			return t, err
		}
	}
	return t, checkParents(dest, t.doc, want, prior.Keys)
}

// gateMerge checks every planned merge destination. Uninstall passes
// withParents false: it only deletes stated paths, so the shape the
// fragment wants beneath them does not matter.
func gateMerge(cfg plan.Config, st state, groups mergeGroups, withParents bool) error {
	for _, dest := range slices.Sorted(maps.Keys(groups)) {
		want, err := groupPaths(cfg, groups[dest])
		if err != nil {
			return err
		}
		if !withParents {
			want = nil
		}
		if _, err := checkMergeDest(st, dest, groups[dest], want); err != nil {
			return recordErr(groups[dest][0], err)
		}
	}
	return nil
}

// pruneMerge removes the owned paths of a merge destination no record
// plans any more. One that cannot be merged (re-linked, malformed) is
// left as it is and given up: blocking every install on a file the plan
// no longer names would help no one.
func pruneMerge(cfg plan.Config, home string, st state, dest string) ([]string, error) {
	if _, err := checkMergeDest(st, dest, nil, nil); err != nil {
		delete(st.Entries, dest)
		return []string{fmt.Sprintf("INVALID %s left in place, its owned keys no longer managed: %v", dest, err)}, nil
	}
	return applyMerge(cfg, home, st, dest, nil)
}

// applyMerge brings one destination's owned paths to the plan: recs are
// all its merge records (none when prune finds it unplanned).
func applyMerge(cfg plan.Config, home string, st state, dest string, recs []plan.Record) ([]string, error) {
	want, err := groupPaths(cfg, recs)
	if err != nil {
		return nil, err
	}
	res, err := rewriteMerge(home, st, dest, recs, want)
	if err != nil {
		return res.reports, err
	}
	setKeys(st, dest, res.keys, res.created, mergeFormat(st, dest, recs))
	return res.reports, nil
}

// uninstallMerge removes every owned path stated at a planned merge
// destination, whichever owner wrote it, and leaves the file in place.
func uninstallMerge(cfg plan.Config, home string, st state, dest string) ([]string, error) {
	e, ok := st.Entries[dest]
	switch {
	case !ok || e.Seeded:
		return nil, nil
	case !e.keyed():
		// a whole-file entry left from when a render record placed dest:
		// the plan no longer renders it, so ownership of the file ends
		delete(st.Entries, dest)
		return nil, nil
	}
	return applyMerge(cfg, home, st, dest, nil)
}

func setKeys(st state, dest string, keys map[string]keyState, created []string, format docFormat) {
	if len(keys) == 0 {
		delete(st.Entries, dest)
		return
	}
	st.Entries[dest] = stateEntry{Keys: keys, Created: created, Format: format.stateName()}
}

// mergeVerdicts reports one destination per owned path: MISSING, OK or
// DRIFTED, then STALE for stated paths no record wants. A destination
// the gate refuses reads INVALID, with the reason, and nothing else.
func mergeVerdicts(cfg plan.Config, st state, dest string, recs []plan.Record) ([]Verdict, error) {
	want, err := groupPaths(cfg, recs)
	if err != nil {
		return nil, err
	}
	t, terr := checkMergeDest(st, dest, recs, want)
	if terr != nil {
		return []Verdict{{Code: StatusInvalid, Owner: recs[0].Owner, Destination: dest, Reason: terr.Error()}}, nil
	}
	var out []Verdict
	wanted := map[string]bool{}
	for _, w := range want {
		wanted[w.ptr] = true
		v := Verdict{Code: StatusOK, Owner: w.owner, Destination: dest, Key: w.ptr, Rendered: w.rendered}
		switch c, ok := getPath(t.doc, w.segs); {
		case !ok:
			v.Code = StatusMissing
			_, v.Removed = st.Entries[dest].Keys[w.ptr]
		case !bytes.Equal(canonical(c), w.canon):
			v.Code = StatusDrifted
			if wrote, had := st.Entries[dest].Keys[w.ptr]; had {
				v.Edited, v.Moved = wrote.Hash != hashOf(canonical(c)), wrote.Hash != hashOf(w.canon)
			}
		}
		out = append(out, v)
	}
	return append(out, staleKeys(cfg, st, dest, recs, wanted)...), nil
}

// staleKeys reports STALE for every stated path of dest not in wanted,
// with what install does to it. recs are all merge records of dest, none
// when the plan dropped the file.
func staleKeys(cfg plan.Config, st state, dest string, recs []plan.Record, wanted map[string]bool) []Verdict {
	var out []Verdict
	for _, p := range slices.Sorted(maps.Keys(st.Entries[dest].Keys)) {
		if !wanted[p] {
			out = append(out, Verdict{Code: StatusStale, Destination: dest, Key: p, Action: ActionNone})
		}
	}
	if len(out) == 0 {
		return nil
	}
	c := Change{Destination: dest}
	if len(recs) == 0 {
		c.pruneMerge(cfg, st)
	} else {
		c.merge(cfg, st, recs)
	}
	ops := map[string]string{}
	for _, k := range c.Keys {
		ops[k.Key] = k.Op
	}
	for i := range out {
		switch {
		case c.Action == ActionRefuse || c.Action == ActionRelease: // the file as a whole
			out[i].Action, out[i].Reason = c.Action, c.Reason
		// a change of a stale path: planned keys below it replace its value
		case ops[out[i].Key] == ChangeRemove || ops[out[i].Key] == ChangeSet:
			out[i].Action = ActionDelete
		case ops[out[i].Key] == ChangeLeave:
			out[i].Action = ActionRelease
		}
	}
	return out
}

// MergePreview returns the bytes install would leave at dest given
// recs, all its merge records (none when the plan dropped it, so only
// pruning applies), and the install state as it stands. It writes
// nothing and takes no lock.
func MergePreview(cfg plan.Config, home, dest string, recs []plan.Record) ([]byte, error) {
	st, err := loadState(home)
	if err != nil {
		return nil, err
	}
	data, _, err := previewMerge(cfg, st, filepath.Clean(dest), recs)
	return data, err
}

// previewMerge is MergePreview against a loaded state, also returning
// what the merge did, so a preview can name the values it overwrites.
func previewMerge(cfg plan.Config, st state, dest string, recs []plan.Record) ([]byte, mergeResult, error) {
	want, err := groupPaths(cfg, recs)
	if err != nil {
		return nil, mergeResult{}, err
	}
	t, err := checkMergeDest(st, dest, recs, want)
	if err != nil {
		return nil, mergeResult{}, err
	}
	prior := st.Entries[dest]
	res := mergeDoc(dest, t.doc, want, prior)
	if !res.write {
		return t.raw, res, nil
	}
	data, err := t.format.encode(t, t.doc, editPaths(want, prior, res))
	return data, res, err
}
