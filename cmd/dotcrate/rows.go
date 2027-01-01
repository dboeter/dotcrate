package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// fate is what is the matter with one file of a thing, or with one key of a
// settings file, and so what an install does to it.
type fate int

const (
	fateFine    fate = iota // as the config has it
	fateMissing             // not there
	fateOld                 // as an earlier install left it
	fateEdited              // the user changed it after an install
	fateForeign             // DotCrate did not place it
	fateEqual               // the same, but it is as the config has it
	// the config does not have these any more
	fateDropped  // as an earlier install left it
	fateKept     // the user changed it, so it stays
	fateOther    // something else is in its place, and stays
	fateReplaced // the user changed it, and a file with another name replaces it
	fateGone     // somebody removed it
	// the user changed it, and only a fetch tells whether it stays
	fateOpen
)

// writes reports whether an install writes or removes the file.
func (f fate) writes() bool {
	return slices.Contains([]fate{fateMissing, fateOld, fateEdited, fateForeign, fateDropped, fateReplaced}, f)
}

var fateMarks = map[fate]string{
	fateMissing: added, fateOld: changed, fateEdited: changed, fateForeign: changed, fateEqual: same,
	fateDropped: gone, fateKept: attention, fateOther: attention, fateReplaced: gone, fateGone: gone,
	fateOpen: attention,
}

const canReplace = "edited there, install can replace your edit"

// file is one file of a thing at a runtime.
type file struct {
	path string // with the key behind a #, for one of a settings file
	name string // its path inside the component
	fate fate
	says string // in place of the words that its fate gets
	old  bool   // edited, and the config has another content since too
}

// fates is all files of a thing at one runtime. One line is made of all of
// them, so that what is true of one does not read as if it were true of the
// whole.
type fates []file

func (fs fates) names(of ...fate) []string {
	var out []string
	for _, f := range fs {
		if slices.Contains(of, f.fate) {
			out = append(out, f.name)
		}
	}
	return out
}

func (fs fates) count(of ...fate) int { return len(fs.names(of...)) }

// planned counts the files that the config has now, or can have.
func (fs fates) planned() int {
	return fs.count(fateFine, fateMissing, fateOld, fateEdited, fateForeign, fateEqual, fateOpen)
}

// writes reports whether an install writes or removes one of them.
func (fs fates) writes() bool {
	return slices.ContainsFunc(fs, func(f file) bool { return f.fate.writes() })
}

// mark is that of the whole. It is empty when there is nothing to say.
func (fs fates) mark() string {
	switch {
	case !fs.writes() && fs.count(fateKept, fateOther, fateOpen) > 0:
		return attention
	case fs.planned() == 0:
		return gone
	case fs.count(fateMissing) == len(fs):
		return added
	case fs.writes():
		return changed
	case fs.count(fateEqual) > 0:
		return same
	case fs.count(fateGone) > 0:
		return changed
	}
	return ""
}

// remark is something to say about some files of a thing, or without names about
// all of it.
type remark struct {
	words string
	names []string
	many  string // the words in a line that counts things, which names no file
	mine  bool   // it is about work of the user
}

func (r remark) text() text {
	color := dim
	if r.mine {
		color = yellow
	}
	if r.names == nil {
		return color(r.words)
	}
	words := r.words
	if len(r.names) > 1 {
		words = severally.Replace(words)
	}
	return plain(some(r.names, "file")+" ") + color(words)
}

// severally makes a reason about one file one about more.
var severally = strings.NewReplacer("stays", "stay", "edited it", "edited them", "its place", "their place", "is equal", "are equal")

// remarks says what the mark does not. say words a fate, and is empty for one
// that the mark shows well enough.
func (fs fates) remarks(say func(fate) string) []remark {
	var all, out []remark
	if fs.planned() == 0 {
		all = append(all, remark{words: say(fateDropped)})
	}
	for _, r := range slices.Concat(all, fs.work(say), fs.state(say)) {
		if r.words != "" && !slices.ContainsFunc(out, func(o remark) bool { return o.words == r.words && slices.Equal(o.names, r.names) }) {
			out = append(out, r)
		}
	}
	return out
}

// work says what happens to work of the user.
func (fs fates) work(say func(fate) string) []remark {
	var out []remark
	for _, f := range fs {
		if slices.Contains([]fate{fateEdited, fateForeign, fateReplaced, fateOpen}, f.fate) {
			out = append(out, remark{words: cmp.Or(f.says, say(f.fate)), mine: true})
		}
	}
	for _, k := range []fate{fateKept, fateOther} {
		names := fs.names(k)
		if names == nil {
			continue
		}
		if fs.planned() == 0 && len(names)+fs.count(fateGone) == len(fs) { // all that is left of it
			names = nil
		}
		i := slices.IndexFunc(fs, func(f file) bool { return f.fate == k })
		out = append(out, remark{words: cmp.Or(fs[i].says, say(k)), names: names, mine: true})
	}
	return out
}

// state says how the other files differ from the config.
func (fs fates) state(say func(fate) string) []remark {
	var out []remark
	planned, missing := fs.planned(), fs.names(fateMissing)
	old := fs.count(fateOld, fateDropped) > 0 || slices.ContainsFunc(fs, func(f file) bool { return f.old })
	switch {
	case planned > 0 && old:
		out = append(out, remark{words: say(fateOld)})
	case len(missing) > 0 && len(missing) == planned:
		out = append(out, remark{words: say(fateMissing)})
	case len(missing) > 0:
		out = append(out, remark{words: say(fateMissing), names: missing, many: "files missing"})
	}
	if equal := fs.names(fateEqual); len(equal) > 0 && len(equal) < len(fs) {
		out = append(out, remark{words: "is equal already", names: equal, many: "partly equal already"})
	}
	if names := fs.names(fateGone); len(names) > 0 && !fs.writes() && fs.count(fateKept, fateOther, fateEqual) == 0 {
		if planned == 0 {
			names = nil
		}
		out = append(out, remark{words: goneAlready, names: names, many: "files already gone"})
	}
	return out
}

// row is the line about at, and whether there is one.
func (fs fates) row(home string, at item, say func(fate) string) (item, bool) {
	if at.mark = fs.mark(); at.mark == "" {
		return at, false
	}
	var why, gist []string
	for _, r := range fs.remarks(say) {
		why = append(why, string(r.text()))
		gist = append(gist, cmp.Or(r.many, r.words))
		at.odd = at.odd || r.mine
	}
	at.why, at.gist = text(strings.Join(why, ", ")), dim(strings.Join(gist, ", "))
	if at.own && !at.odd {
		at.why, at.gist = dim(ownList), dim(ownList)
	}
	at.writes, at.fate = fs.writes(), fs[0].fate
	for _, f := range fs {
		if f.name == hookFile {
			at.fate = f.fate
		}
		switch f.fate {
		case fateFine:
			continue
		case fateEqual:
			at.starts = append(at.starts, f.path)
		case fateKept, fateOther, fateGone:
			at.stops = append(at.stops, f.path)
		}
		at.files = append(at.files, mark(fateMarks[f.fate])+" "+plain(tilde(home, f.path)))
	}
	at.whole = len(at.starts) == len(fs) || fs.planned() == 0 && !at.writes
	return at, true
}

// obstacle is a file that install refuses to write, with core's reason.
type obstacle struct {
	at           item
	path, reason string
	link         string // the linked directory above it, when that is the reason
}

// blocked makes the lines about what stops an install, one for each thing in
// the way: that is the file itself, or something above it.
func blocked(home string, list []obstacle) []item {
	type problem struct {
		at    item
		names []string // the files of the component that it is true of
		words string
	}
	var problems []*problem
	for _, o := range list {
		p := problem{at: o.at, words: shortened(home, reasonAlone(o.reason, o.path))}
		dir, rest, isFile := strings.Cut(o.reason, " is a file, and ")
		target, err := os.Readlink(cmp.Or(o.link, o.path))
		full := noPlace(o.reason)
		switch {
		case o.link != "":
			p.at.kind, p.at.name, p.at.what, p.at.linked = kindFile, o.link, plain(tilde(home, o.link)), true
			p.words = "a link to " + tilde(home, target) + ", DotCrate needs a real directory"
		case isFile && strings.HasPrefix(rest, o.path):
			p.at.kind, p.at.name, p.at.what = kindFile, dir, plain(tilde(home, dir))
			p.words = "a file, DotCrate needs a directory there; move it away"
		case full != "":
			p.words = full
		case err == nil:
			p.words = "a link to " + tilde(home, target) + ", replace it with a regular file"
			fallthrough
		default:
			if o.at.kind == kindSkill || o.at.kind == kindHook {
				p.names = []string{partOf(home, o.path, o.at.name)}
			}
		}
		line := mark(stopped) + " " + plain(tilde(home, o.path))
		i := slices.IndexFunc(problems, func(q *problem) bool {
			return placeOf(q.at) == placeOf(p.at) && q.words == p.words && !strings.HasPrefix(p.words, "is ")
		})
		if i < 0 {
			i = len(problems)
			p.at.files = nil
			problems = append(problems, &p)
		} else {
			problems[i].names = append(problems[i].names, p.names...)
		}
		problems[i].at.files = append(problems[i].at.files, line)
	}
	var out []item
	for _, p := range problems {
		words := p.words
		switch {
		case p.names == nil:
		case strings.HasPrefix(words, "is "): // it goes on from the name
			words = p.names[0] + " " + words
		default:
			words = some(p.names, "file") + ": " + words
		}
		p.at.mark, p.at.odd, p.at.why = stopped, true, plain(words)
		out = append(out, p.at)
	}
	return out
}

// noPlace words a reason of core that a settings file cannot take a key: what
// the file has at the key above that one holds no keys, or none that an edit can
// reach. It is empty for another reason.
func noPlace(reason string) string {
	for _, r := range []struct{ start, middle, words string }{
		{" holds a non-object at ", ", a parent of owned path ", "%s must be an object to hold %s, which your config sets"},
		{" defines ", " as an inline table, a parent of owned path ", "%s must be a [%[1]s] table to hold %s, which your config sets"},
		{" defines ", " as an array of tables, which holds owned path ", "%s is a list of tables, which cannot hold %s from your config"},
	} {
		_, rest, _ := strings.Cut(reason, r.start)
		if at, key, ok := strings.Cut(rest, r.middle); ok {
			key, _, _ = strings.Cut(key, "; ")
			return fmt.Sprintf(r.words, keyName(at), keyName(key))
		}
	}
	return ""
}

// reasonAlone is reason without the path that it is about, since the line
// names that already.
func reasonAlone(reason, path string) string {
	if _, why, ok := strings.Cut(reason, path+": "); ok {
		return why
	}
	return strings.TrimLeft(strings.TrimPrefix(reason, path), ": ")
}

// partOf names a file of the component name as people know it: by its path
// inside the component.
func partOf(home, path, name string) string {
	for _, rt := range runtimeDirs(home) {
		if rest, ok := strings.CutPrefix(path, filepath.Join(rt, name)+string(filepath.Separator)); ok {
			return filepath.ToSlash(rest)
		}
	}
	return filepath.Base(path)
}
