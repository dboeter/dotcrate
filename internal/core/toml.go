package core

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// FormatTOML is the merge format for TOML settings files (ADR 0016):
// the merge runs over the decoded document, and the write edits only the
// lines of owned keys, so comments and layout survive.
const FormatTOML = "toml"

// tomlFormat edits only the owned lines of the file in place.
type tomlFormat struct{}

func (tomlFormat) stateName() string { return FormatTOML }

func (tomlFormat) decode(data []byte) (map[string]any, error) {
	doc, err := decodeTOML(data)
	if at := (*toml.DecodeError)(nil); errors.As(err, &at) {
		row, _ := at.Position()
		return nil, fmt.Errorf("not valid TOML at line %d", row)
	}
	if err != nil {
		return nil, errors.New("not valid TOML")
	}
	return doc, nil
}

func (tomlFormat) checkShape(dest string, raw []byte, paths [][]string) error {
	return checkTOMLShape(dest, raw, paths)
}

func (tomlFormat) encode(t mergeTarget, after map[string]any, paths [][]string) ([]byte, error) {
	before := map[string]any{}
	if t.existed {
		var err error
		if before, err = decodeTOML(t.raw); err != nil {
			return nil, err
		}
	}
	return patchTOML(t.raw, before, after, paths)
}

// show falls back to the JSON form for a value TOML cannot write.
func (tomlFormat) show(v any) string {
	if s, err := tomlValue(v); err == nil {
		return s
	}
	return string(canonical(v))
}

func decodeTOML(data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlKey(k string) string {
	if bareKey.MatchString(k) {
		return k
	}
	return tomlString(k)
}

func dottedKey(segs []string) string {
	parts := make([]string, len(segs))
	for i, s := range segs {
		parts[i] = tomlKey(s)
	}
	return strings.Join(parts, ".")
}

// tomlString is a basic string: quotes, backslashes and control
// characters escaped.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// tomlValue writes a decoded value inline, on one line: an array of
// tables becomes an array of inline tables.
func tomlValue(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return tomlString(x), nil
	case bool:
		return strconv.FormatBool(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		switch {
		case math.IsInf(x, 1):
			return "inf", nil
		case math.IsInf(x, -1):
			return "-inf", nil
		case math.IsNaN(x):
			return "nan", nil
		}
		s := strconv.FormatFloat(x, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eEn") {
			s += ".0"
		}
		return s, nil
	case time.Time:
		return x.Format(time.RFC3339Nano), nil
	case toml.LocalDate:
		return x.String(), nil
	case toml.LocalTime:
		return x.String(), nil
	case toml.LocalDateTime:
		return x.String(), nil
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			s, err := tomlValue(e)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case map[string]any:
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			s, err := tomlValue(x[k])
			if err != nil {
				return "", err
			}
			parts = append(parts, tomlKey(k)+" = "+s)
		}
		if len(parts) == 0 {
			return "{}", nil
		}
		return "{ " + strings.Join(parts, ", ") + " }", nil
	}
	return "", fmt.Errorf("cannot write a %T as a TOML value", v)
}

// tomlEntry is one key = value expression of a TOML file: its full path,
// the table it sits under, the span of its value, and the span of its
// whole line(s), newline included.
type tomlEntry struct {
	path, section []string
	inline        bool // the value is an inline table
	emptyInline   bool // the value is {}: an add may replace it
	valStart      int
	valEnd        int
	lineStart     int
	lineEnd       int
}

// tomlHeader is one [table] or [[array table]] header line.
type tomlHeader struct {
	path      []string
	array     bool
	lineStart int
	lineEnd   int
}

type tomlIndex struct {
	raw     []byte
	entries []tomlEntry
	headers []tomlHeader
	eol     string
}

func lineStartAt(raw []byte, off int) int {
	return bytes.LastIndexByte(raw[:off], '\n') + 1
}

func lineEndAt(raw []byte, off int) int {
	if i := bytes.IndexByte(raw[off:], '\n'); i >= 0 {
		return off + i + 1
	}
	return len(raw)
}

// keyParts returns a key's parts and the raw spans of its first and
// last part.
func keyParts(it unstable.Iterator) ([]string, unstable.Range, unstable.Range) {
	var segs []string
	var first, last unstable.Range
	for it.Next() {
		n := it.Node()
		if segs == nil {
			first = n.Raw
		}
		last = n.Raw
		segs = append(segs, string(n.Data))
	}
	return segs, first, last
}

// indexTOML lists every top-level expression of raw with its byte spans.
func indexTOML(raw []byte) (tomlIndex, error) {
	idx := tomlIndex{raw: raw, eol: "\n"}
	if bytes.Contains(raw, []byte("\r\n")) {
		idx.eol = "\r\n"
	}
	var p unstable.Parser
	p.Reset(raw)
	var section []string
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			segs, first, _ := keyParts(e.Key())
			start := lineStartAt(raw, int(first.Offset))
			idx.headers = append(idx.headers, tomlHeader{
				path: segs, array: e.Kind == unstable.ArrayTable,
				lineStart: start, lineEnd: lineEndAt(raw, int(first.Offset)),
			})
			section = segs
		case unstable.KeyValue:
			segs, _, last := keyParts(e.Key())
			v := e.Value()
			start := int(e.Raw.Offset)
			end := start + int(e.Raw.Length)
			// the value follows the '=' after the key's last part: a quoted
			// key may hold '=' itself
			keyEnd := int(last.Offset + last.Length)
			eq := bytes.IndexByte(raw[keyEnd:end], '=')
			if eq < 0 {
				return idx, errors.New("key without '='")
			}
			valStart := keyEnd + eq + 1
			for valStart < end && (raw[valStart] == ' ' || raw[valStart] == '\t') {
				valStart++
			}
			idx.entries = append(idx.entries, tomlEntry{
				path:    append(slices.Clone(section), segs...),
				section: section,
				inline:  v.Kind == unstable.InlineTable,
				emptyInline: v.Kind == unstable.InlineTable && !func() bool {
					it := v.Children()
					return it.Next()
				}(),
				valStart:  valStart,
				valEnd:    end,
				lineStart: lineStartAt(raw, start),
				lineEnd:   lineEndAt(raw, end),
			})
		}
	}
	return idx, p.Error()
}

func hasPrefix(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}

// checkTOMLShape refuses an owned path an in-place edit cannot reach: one
// whose parent the file defines as an inline table or an array of
// tables, or one that is itself an array of tables (ADR 0016).
func checkTOMLShape(dest string, raw []byte, paths [][]string) error {
	idx, err := indexTOML(raw)
	if err != nil {
		return fmt.Errorf("%s is not valid TOML: %w", dest, err)
	}
	for _, segs := range paths {
		for _, e := range idx.entries {
			if e.inline && !e.emptyInline && len(e.path) < len(segs) && hasPrefix(segs, e.path) {
				return fmt.Errorf("%s defines %s as an inline table, a parent of owned path %s; move it into a [table] or drop the key from the fragment",
					dest, pointer(e.path), pointer(segs))
			}
		}
		for _, h := range idx.headers {
			if h.array && hasPrefix(segs, h.path) {
				return fmt.Errorf("%s defines %s as an array of tables, which holds owned path %s; drop the key from the fragment",
					dest, pointer(h.path), pointer(segs))
			}
		}
	}
	return nil
}

type tomlEdit struct {
	start, end int
	text       string
}

// patchTOML edits raw so that every path in paths (owned leaves, and the
// parents dotcrate created) holds what after holds, touching nothing else,
// and checks that the result decodes to after.
func patchTOML(raw []byte, before, after map[string]any, paths [][]string) ([]byte, error) {
	idx, err := indexTOML(raw)
	if err != nil {
		return nil, err
	}
	var edits []tomlEdit
	removed := map[int]bool{} // lineStart of every line already deleted
	var deleted []tomlEntry   // the key lines deleted, for repairEmptied
	del := func(start, end int) {
		if !removed[start] {
			removed[start] = true
			edits = append(edits, tomlEdit{start: start, end: end})
		}
	}
	// a path whose value goes or turns from a table into a leaf loses
	// every line beneath it
	deleteTree := func(segs []string) {
		for _, e := range idx.entries {
			if hasPrefix(e.path, segs) {
				if !removed[e.lineStart] {
					deleted = append(deleted, e)
				}
				del(e.lineStart, e.lineEnd)
			}
		}
		for _, h := range idx.headers {
			if hasPrefix(h.path, segs) && len(h.path) > 0 {
				del(h.lineStart, h.lineEnd)
			}
		}
	}
	type addition struct {
		segs  []string
		value any
	}
	var adds []addition
	sorted := slices.Clone(paths)
	slices.SortFunc(sorted, func(a, b []string) int { return strings.Compare(pointer(a), pointer(b)) })
	for _, segs := range sorted {
		old, had := getPath(before, segs)
		nu, has := getPath(after, segs)
		_, oldTable := old.(map[string]any)
		_, newTable := nu.(map[string]any)
		switch {
		case !has && had:
			deleteTree(segs)
		case has && newTable:
			// a parent exists through its leaves; a value it replaces goes
			if had && !oldTable {
				deleteTree(segs)
			}
		case has && had && !oldTable && bytes.Equal(canonical(old), canonical(nu)):
		case has && had && !oldTable:
			i := slices.IndexFunc(idx.entries, func(e tomlEntry) bool { return slices.Equal(e.path, segs) })
			if i < 0 {
				return nil, fmt.Errorf("owned path %s has no key = value line to edit", pointer(segs))
			}
			s, err := tomlValue(nu)
			if err != nil {
				return nil, err
			}
			edits = append(edits, tomlEdit{start: idx.entries[i].valStart, end: idx.entries[i].valEnd, text: s})
		case has:
			if had { // a table turns into a leaf
				deleteTree(segs)
			}
			adds = append(adds, addition{segs, nu})
		}
	}
	// additions: after the last remaining key of a table that holds the
	// parent, as a key relative to that table; else under the parent's
	// own header; else before the first header (root keys) or under a new
	// header at the end
	byOffset := map[int][]string{}
	var tail []string
	newTables := map[string][]string{}
	var newOrder []string
	for _, a := range adds {
		parent := a.segs[:len(a.segs)-1]
		s, err := tomlValue(a.value)
		if err != nil {
			return nil, err
		}
		at := -1
		var rel []string
		// an empty inline table at or above the parent (left by an earlier
		// uninstall) gives way to the key lines, all written in its place
		if i := slices.IndexFunc(idx.entries, func(e tomlEntry) bool { return e.emptyInline && hasPrefix(parent, e.path) }); i >= 0 {
			e := idx.entries[i]
			if !removed[e.lineStart] {
				del(e.lineStart, e.lineEnd)
			}
			byOffset[e.lineStart] = append(byOffset[e.lineStart], dottedKey(a.segs[len(e.section):])+" = "+s)
			continue
		}
		for _, e := range idx.entries {
			if removed[e.lineStart] || !hasPrefix(e.path, parent) || len(e.section) > len(parent) || !hasPrefix(parent, e.section) {
				continue
			}
			at, rel = e.lineEnd, a.segs[len(e.section):]
		}
		if at < 0 {
			for _, h := range idx.headers {
				if !h.array && slices.Equal(h.path, parent) && !removed[h.lineStart] {
					at, rel = h.lineEnd, a.segs[len(parent):]
				}
			}
		}
		// a deleted dotted line that defined an ancestor of the parent (a
		// fragment update moving a key between tables) gives its place to
		// the new key, so the table stays where the file had it; not when a
		// remaining [header] lies in the table that line rooted, which a
		// dotted key would then define twice
		if at < 0 {
			for _, e := range idx.entries {
				if removed[e.lineStart] && len(e.section) < len(parent) && hasPrefix(parent, e.section) &&
					len(e.path) > len(e.section)+1 && e.path[len(e.section)] == parent[len(e.section)] &&
					!slices.ContainsFunc(idx.headers, func(h tomlHeader) bool {
						return !removed[h.lineStart] && hasPrefix(h.path, e.path[:len(e.section)+1])
					}) {
					at, rel = e.lineStart, a.segs[len(e.section):]
					break
				}
			}
		}
		if at < 0 && len(parent) == 0 {
			at, rel = len(raw), a.segs
			if len(idx.headers) > 0 {
				at = idx.headers[0].lineStart
			}
		}
		line := dottedKey(rel) + " = " + s
		if at < 0 {
			key := pointer(parent)
			if _, ok := newTables[key]; !ok {
				newOrder = append(newOrder, key)
			}
			newTables[key] = append(newTables[key], tomlKey(a.segs[len(a.segs)-1])+" = "+s)
			continue
		}
		if at == len(raw) {
			tail = append(tail, line)
			continue
		}
		byOffset[at] = append(byOffset[at], line)
	}
	for at, lines := range byOffset {
		text := strings.Join(lines, idx.eol) + idx.eol
		if at > 0 && raw[at-1] != '\n' {
			text = idx.eol + text
		}
		edits = append(edits, tomlEdit{start: at, end: at, text: text})
	}
	var end strings.Builder
	for _, l := range tail {
		end.WriteString(l + idx.eol)
	}
	for _, key := range newOrder {
		writeHeader(&end, raw, idx.eol, parsePointer(key))
		for _, l := range newTables[key] {
			end.WriteString(l + idx.eol)
		}
	}
	edits = appendAtEnd(edits, raw, idx.eol, end.String())
	out := applyEdits(raw, edits)
	got, err := decodeTOML(out)
	if err != nil {
		return nil, fmt.Errorf("editing the TOML file produced invalid TOML: %w", err)
	}
	if missing := emptiedTables(after, got, nil); len(missing) > 0 {
		out = applyEdits(raw, repairEmptied(raw, idx, edits, deleted, missing))
		if got, err = decodeTOML(out); err != nil {
			return nil, fmt.Errorf("editing the TOML file produced invalid TOML: %w", err)
		}
	}
	// the edit must produce exactly the merged document, or nothing is written
	if !bytes.Equal(canonical(got), canonical(after)) {
		return nil, errors.New("editing the TOML file did not produce the merged document; nothing written")
	}
	return out, nil
}

// emptiedTables lists the empty tables of want that got lacks: a table
// the file defined only through key lines the edit deleted, which the
// merge keeps because dotcrate did not create it.
func emptiedTables(want, got map[string]any, prefix []string) [][]string {
	var out [][]string
	for _, k := range slices.Sorted(maps.Keys(want)) {
		m, ok := want[k].(map[string]any)
		if !ok {
			continue
		}
		segs := append(slices.Clone(prefix), k)
		g, _ := got[k].(map[string]any)
		if _, present := got[k]; len(m) == 0 && !present {
			out = append(out, segs)
			continue
		}
		out = append(out, emptiedTables(m, g, segs)...)
	}
	return out
}

// repairEmptied keeps each emptied table in the file: the deleted line
// that defined it becomes "<table> = {}", relative to its section, and a
// table no such line defined gets a [header] at the end.
func repairEmptied(raw []byte, idx tomlIndex, edits []tomlEdit, deleted []tomlEntry, missing [][]string) []tomlEdit {
	out := slices.Clone(edits)
	var tail strings.Builder
	for _, t := range missing {
		i := slices.IndexFunc(deleted, func(e tomlEntry) bool {
			return len(e.path) > len(t) && hasPrefix(e.path, t) && len(e.section) < len(t) && hasPrefix(t, e.section)
		})
		if i < 0 {
			writeHeader(&tail, raw, idx.eol, t)
			continue
		}
		e := deleted[i]
		deleted = slices.Delete(deleted, i, i+1)
		for j := range out {
			if out[j].start == e.lineStart && out[j].end == e.lineEnd && out[j].text == "" {
				out[j].text = dottedKey(t[len(e.section):]) + " = {}" + idx.eol
				break
			}
		}
	}
	return appendAtEnd(out, raw, idx.eol, tail.String())
}

// writeHeader adds a [table] header to b, the text appended at the end
// of raw: after a blank line, unless b is empty and raw ends with one.
func writeHeader(b *strings.Builder, raw []byte, eol string, segs []string) {
	if b.Len() > 0 || !endsWithBlankLine(raw) {
		b.WriteString(eol)
	}
	b.WriteString("[" + dottedKey(segs) + "]" + eol)
}

// appendAtEnd adds an edit that appends text to raw, after a line break
// when raw's last line has none. Empty text adds nothing.
func appendAtEnd(edits []tomlEdit, raw []byte, eol, text string) []tomlEdit {
	if text == "" {
		return edits
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		text = eol + text
	}
	return append(edits, tomlEdit{start: len(raw), end: len(raw), text: text})
}

// endsWithBlankLine reports whether raw is empty or its last line is
// blank: a header appended there needs no separating blank line, so
// repeated install and uninstall cycles do not pile blank lines up.
func endsWithBlankLine(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}
	if raw[len(raw)-1] != '\n' {
		return false
	}
	body := raw[:len(raw)-1]
	return len(bytes.TrimSpace(body[lineStartAt(body, len(body)):])) == 0
}

// applyEdits applies non-overlapping edits; insertions at one offset
// keep their order and come before a deletion that starts there (a
// renamed key's new line lands where its old line was).
func applyEdits(raw []byte, edits []tomlEdit) []byte {
	slices.SortStableFunc(edits, func(a, b tomlEdit) int {
		if a.start != b.start {
			return a.start - b.start
		}
		ai, bi := a.start == a.end, b.start == b.end
		switch {
		case ai && !bi:
			return -1
		case bi && !ai:
			return 1
		}
		return 0
	})
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		if e.start < pos {
			continue // inside a span already deleted
		}
		out.Write(raw[pos:e.start])
		out.WriteString(e.text)
		pos = e.end
	}
	out.Write(raw[pos:])
	return out.Bytes()
}
