package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/textfmt"
)

// DiffView compares an old and a new side, file by file. Old and New
// label the sides ("installed", "rendered", a backup generation, a
// snapshot name); an empty label means that side does not exist, so
// every file reads as added or removed.
type DiffView struct {
	Old, New string
	Files    []FileDiff
}

// Unified renders every file's diff with context lines around changes.
func (d DiffView) Unified(context int) string {
	var b strings.Builder
	for _, f := range d.Files {
		b.WriteString(f.Unified(context))
	}
	return b.String()
}

// FileDiff is one file's line diff. Change is "added", "changed",
// "removed", or "" when both sides are equal. A binary file gets no
// lines; each side that exists gets its size in bytes and its SHA-256
// (hex) instead.
type FileDiff struct {
	Path                 string
	Change               string
	Binary               bool
	Lines                []DiffLine
	OldSize, NewSize     int
	OldSHA256, NewSHA256 string
}

// DiffLine is one line of a diff: Op ' ' (both sides), '-' (old only),
// or '+' (new only). Line numbers are 1-based, zero on the side the line
// is absent from. Text excludes the line ending; EOL is that ending
// ("\n", "\r\n", or "" on a last line without one), so lines that
// differ only in their ending can be told apart.
type DiffLine struct {
	Op               byte
	Text             string
	EOL              string
	OldLine, NewLine int
}

// Hunk is one block of a unified diff: the changed lines plus context.
type Hunk struct {
	OldStart, OldN, NewStart, NewN int
	Lines                          []DiffLine
}

// Hunks groups the file's changed lines with up to context lines around
// each into blocks, as a unified diff shows them. A binary file has no
// lines, so it has no hunks.
func (f FileDiff) Hunks(context int) []Hunk {
	var hunks []Hunk
	keep := make([]bool, len(f.Lines))
	for i, l := range f.Lines {
		if l.Op != ' ' {
			for j := max(0, i-context); j <= min(len(f.Lines)-1, i+context); j++ {
				keep[j] = true
			}
		}
	}
	for i := 0; i < len(f.Lines); {
		if !keep[i] {
			i++
			continue
		}
		j := i
		for j < len(f.Lines) && keep[j] {
			j++
		}
		// A side with no lines in the hunk starts at the line before it,
		// as diff -U0 writes it: the last line number that side reached.
		oldStart, newStart, oldN, newN := 0, 0, 0, 0
		for _, l := range f.Lines[:i] {
			oldStart = max(oldStart, l.OldLine)
			newStart = max(newStart, l.NewLine)
		}
		oldBefore, newBefore := oldStart, newStart
		for _, l := range f.Lines[i:j] {
			if l.Op != '+' {
				oldN++
				if oldN == 1 {
					oldStart = l.OldLine
				}
			}
			if l.Op != '-' {
				newN++
				if newN == 1 {
					newStart = l.NewLine
				}
			}
		}
		if oldN == 0 {
			oldStart = oldBefore
		}
		if newN == 0 {
			newStart = newBefore
		}
		hunks = append(hunks, Hunk{OldStart: oldStart, OldN: oldN, NewStart: newStart, NewN: newN, Lines: f.Lines[i:j]})
		i = j
	}
	return hunks
}

// Unified renders the file as a unified diff with context lines around
// each change. Unlike diff -u it escapes line text and marks a CRLF
// ending with ␍, so a change of line ending alone is visible (docs/architecture/gui.md,
// Frontend); a last line without one is followed by "\ No newline at end of file".
func (f FileDiff) Unified(context int) string {
	var b strings.Builder
	path := textfmt.EscapeLine(f.Path)
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", path, path)
	for _, l := range f.BinaryNotes() {
		b.WriteString(l + "\n")
	}
	for _, h := range f.Hunks(context) {
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldN, h.NewStart, h.NewN)
		for _, l := range h.Lines {
			b.WriteByte(l.Op)
			b.WriteString(textfmt.Escape(l.Text))
			switch l.EOL {
			case "\r\n":
				b.WriteString("\u240d\n")
			case "\n":
				b.WriteString("\n")
			default:
				b.WriteString("\n\\ No newline at end of file\n")
			}
		}
	}
	return b.String()
}

// BinaryNotes are the lines that show each binary side by its size and
// SHA-256: for a binary file both sides, for a file that is binary on
// one side only that side. Unified writes them; a front end that draws
// Hunks itself shows the same lines.
func (f FileDiff) BinaryNotes() []string {
	if f.Binary {
		return []string{fmt.Sprintf("binary file: %s -> %s", binarySide(f.OldSHA256, f.OldSize), binarySide(f.NewSHA256, f.NewSize))}
	}
	var out []string
	if f.OldSHA256 != "" {
		out = append(out, fmt.Sprintf("was binary: %s; now text:", binarySide(f.OldSHA256, f.OldSize)))
	}
	if f.NewSHA256 != "" {
		out = append(out, fmt.Sprintf("now binary: %s; was text:", binarySide(f.NewSHA256, f.NewSize)))
	}
	return out
}

// diffTrees diffs two trees keyed by relative path, listing only files
// that differ, sorted by path.
func diffTrees(old, cur map[string][]byte) []FileDiff {
	paths := slices.Collect(maps.Keys(old))
	for p := range cur {
		if _, ok := old[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	var out []FileDiff
	for _, p := range paths {
		a, hadOld := old[p]
		b, hasNew := cur[p]
		if hadOld && hasNew && bytes.Equal(a, b) {
			continue
		}
		out = append(out, diffFile(p, a, b, hadOld, hasNew))
	}
	return out
}

// diffFile diffs one file; hadOld and hasNew say whether each side
// exists, so an empty file differs from a missing one.
func diffFile(path string, old, cur []byte, hadOld, hasNew bool) FileDiff {
	f := FileDiff{Path: path}
	switch {
	case !hadOld && !hasNew:
		return f
	case !hadOld:
		f.Change = "added"
	case !hasNew:
		f.Change = "removed"
	case !bytes.Equal(old, cur):
		f.Change = "changed"
	}
	binOld, binNew := hadOld && isBinary(old), hasNew && isBinary(cur)
	if binOld {
		f.OldSize, f.OldSHA256 = len(old), sha256Hex(old)
	}
	if binNew {
		f.NewSize, f.NewSHA256 = len(cur), sha256Hex(cur)
	}
	// only a binary side is reduced to its size and hash: the text side
	// of a file that turned from binary to text, or back, shows its lines
	if (binOld || !hadOld) && (binNew || !hasNew) {
		f.Binary = f.Change != ""
		return f
	}
	if binOld {
		old = nil
	}
	if binNew {
		cur = nil
	}
	f.Lines = diffLines(splitLines(old), splitLines(cur))
	return f
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// binarySide describes one side of a binary diff; an empty hash means
// the side does not exist.
func binarySide(hash string, size int) string {
	if hash == "" {
		return "(none)"
	}
	return fmt.Sprintf("%d bytes, sha256 %s", size, hash)
}

// isBinary uses git's heuristic: a NUL byte in the first 8000 bytes.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}

// splitLines keeps each line's ending: lines are compared with it, so a
// change only in line endings or the final newline still shows a line.
func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// splitEOL splits a line from splitLines into its text and ending.
func splitEOL(l string) (text, eol string) {
	for _, e := range []string{"\r\n", "\n"} {
		if t, ok := strings.CutSuffix(l, e); ok {
			return t, e
		}
	}
	return l, ""
}

// maxDiffCells bounds the LCS table. Past it the middle of the file is
// shown as removed then added: still a correct diff, only not minimal.
const maxDiffCells = 4 << 20

// diffLines is a line diff: common prefix and suffix are trimmed, and
// the middle is aligned by longest common subsequence.
func diffLines(a, b []string) []DiffLine {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out []DiffLine
	oi, ni := 0, 0
	line := func(op byte, l string) DiffLine {
		text, eol := splitEOL(l)
		return DiffLine{Op: op, Text: text, EOL: eol}
	}
	same := func(l string) {
		oi++
		ni++
		d := line(' ', l)
		d.OldLine, d.NewLine = oi, ni
		out = append(out, d)
	}
	del := func(l string) {
		oi++
		d := line('-', l)
		d.OldLine = oi
		out = append(out, d)
	}
	add := func(l string) {
		ni++
		d := line('+', l)
		d.NewLine = ni
		out = append(out, d)
	}
	for _, l := range a[:pre] {
		same(l)
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if (len(ma)+1)*(len(mb)+1) > maxDiffCells {
		for _, l := range ma {
			del(l)
		}
		for _, l := range mb {
			add(l)
		}
	} else {
		// lcs[i][j] is the LCS length of ma[i:] and mb[j:]
		w := len(mb) + 1
		lcs := make([]int, (len(ma)+1)*w)
		for i := len(ma) - 1; i >= 0; i-- {
			for j := len(mb) - 1; j >= 0; j-- {
				if ma[i] == mb[j] {
					lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
				} else {
					lcs[i*w+j] = max(lcs[(i+1)*w+j], lcs[i*w+j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(ma) && j < len(mb) {
			switch {
			case ma[i] == mb[j]:
				same(ma[i])
				i, j = i+1, j+1
			case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
				del(ma[i])
				i++
			default:
				add(mb[j])
				j++
			}
		}
		for ; i < len(ma); i++ {
			del(ma[i])
		}
		for ; j < len(mb); j++ {
			add(mb[j])
		}
	}
	for _, l := range a[len(a)-suf:] {
		same(l)
	}
	return out
}
