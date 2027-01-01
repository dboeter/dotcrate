package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
)

// preview says what the import copies, what the next install then does, and
// the command that does exactly this. It names files and keys, and never
// shows what is in them: settings and hook commands can hold secrets.
func (w importWords) preview(p app.ImportPreview) screen {
	id := string(p.Type) + "/" + p.Name
	dest := tilde(w.home, filepath.Join(p.ConfigDir, filepath.FromSlash(p.Dest)))
	apply := "--apply " + p.ID
	var stops, before []app.ImportRefusal
	for _, r := range p.Refused {
		if r.Already {
			before = append(before, r)
		} else {
			stops = append(stops, r)
		}
	}
	s := screen{head: answer("", "Preview of "+id+" from "+p.Runtime+", nothing is written yet")}
	copies := "copies " + plural(len(p.Files), "file") + " to " + dest
	switch {
	case p.InConfig:
		s.head = answer(fine, "Your config has "+id+" already, with equal files")
		copies = ""
	case len(stops) > 0:
		s.head = answer(stopped, id+" would block every install, fix it first")
		copies = "would copy " + plural(len(p.Files), "file") + " to " + dest
	}
	s.add(w.stops(p, stops)...)

	var steps []row
	if copies != "" {
		steps = append(steps, row{what: dim("import"), where: plain(copies), more: w.files(p)})
	}
	steps = append(steps, w.install(p, len(stops) > 0, before)...)
	s.add(table(steps, w.verbose)...)
	alone(w.home, p.Type, filepath.Join(p.ConfigDir, filepath.FromSlash(p.Dest))).addFindings(&s, p.Findings, w.verbose)
	s.add(w.source(p)...)
	if w.verbose {
		s.add(w.remarks(p, dest)...)
	}
	switch {
	case p.InConfig:
	case len(stops) > 0:
		s.add(dim("  To import it anyway, add ") + plain(apply))
		s.next = []hint{} // none: what to do first is above
	default:
		s.next = []hint{{"dotcrate import " + word(id, "<type>/<name>") + " --from " + p.Runtime + " " + apply, ""}}
	}
	return s
}

func (w importWords) files(p app.ImportPreview) []text {
	var out []text
	for _, f := range p.Files {
		mode := ""
		if f.Executable {
			mode = ", executable"
		}
		out = append(out, plain(tilde(w.home, f.From))+dim(fmt.Sprintf("   %d bytes%s", f.Size, mode)))
	}
	return out
}

// stops are what in the component makes install refuse, at the file that
// the user can repair: the copy that the import reads.
func (w importWords) stops(p app.ImportPreview, stops []app.ImportRefusal) []text {
	dest := filepath.Join(p.ConfigDir, filepath.FromSlash(p.Dest))
	var rows []row
	for _, r := range stops {
		at, why := r.Path, reasonAlone(r.Message, r.Path)
		if at == "" {
			at, why = r.Reason, ""
		}
		if rest, ok := strings.CutPrefix(at, dest); ok {
			at = p.Path + rest
		}
		rows = append(rows, row{mark: stopped, what: plain(tilde(w.home, at)), where: dim(shortened(w.home, why))})
	}
	return table(rows, false)
}

// future puts a verb in the form of what an install will do, or of what it
// would do when something blocks it.
type future struct{ blocked bool }

func (f future) then(verb string) string {
	if f.blocked {
		return "would then " + verb
	}
	return "then " + verb + "s"
}

// install says what the next dotcrate install does because of the import.
func (w importWords) install(p app.ImportPreview, blocked bool, before []app.ImportRefusal) []row {
	var out []row
	if len(p.Fetches) > 0 {
		out = append(out, row{where: plain("first fetches " + list(p.Fetches) + ", only then it is clear what else changes")})
	}
	if len(before) > 0 {
		words := "cannot run yet, also without this import: "
		if p.InConfig {
			words = "cannot run yet: "
		}
		var why []text
		for _, r := range before {
			why = append(why, mark(stopped)+" "+plain(shortened(w.home, r.Reason)))
		}
		out = append(out, row{where: yellow(words) + accent("dotcrate install --dry-run") + yellow(" says why"), more: why})
	}
	f := future{blocked}
	out = append(out, w.targets(p, f)...)
	out = append(out, w.settings(p, f)...)
	out = append(out, w.others(p, f)...)
	if len(out) > 0 {
		out[0].what = dim("install")
	}
	return out
}

// targets says what happens to the component at each runtime.
func (w importWords) targets(p app.ImportPreview, f future) []row {
	places := map[string][]string{}
	var order []string
	at := func(words, runtime string) {
		if places[words] == nil {
			order = append(order, words)
		}
		places[words] = append(places[words], runtime)
	}
	selected := false
	var changes []app.ImportTarget
	var odd []row
	var deleted []string
	for _, t := range p.Targets {
		selected = selected || t.Effect != app.EffectNone && t.Effect != app.EffectDelete
		switch t.Effect {
		case app.EffectTakeOver:
			at(f.then("manage")+" the equal copies in %s", t.Runtime)
		case app.EffectCreate:
			at(f.then("put")+" it in %s", t.Runtime)
		case app.EffectUnchanged:
			at(f.then("leave")+" %s as it is, an earlier install put it there", t.Runtime)
		case app.EffectDelete:
			deleted = append(deleted, t.Runtime)
		}
		if t.Effect == app.EffectReplace || len(t.Released) > 0 {
			changes = append(changes, t)
		}
	}
	for _, t := range alike(changes) {
		if t.Effect == app.EffectReplace {
			odd = append(odd, w.replaces(t, f)...)
		}
		if len(t.Released) > 0 {
			odd = append(odd, row{where: yellow(f.then("leave") + " " + list(t.Released) + " in " + t.Runtime + ", which you edited")})
		}
	}
	var out []row
	for _, words := range order {
		out = append(out, row{where: plain(fmt.Sprintf(words, list(places[words])))})
	}
	out = append(out, odd...)
	if len(deleted) > 0 {
		out = append(out, row{where: red(f.then("delete") + " it from " + list(deleted) + ", where nothing selects it any more")})
	}
	if !selected {
		out = append(out, row{where: yellow(fmt.Sprintf("installs it nowhere: add %q to %s of a runtime in install.yml", p.Name, p.Type))})
	}
	return out
}

// alike joins the targets where an install does the same to the same files. The
// Runtime of one then names them all.
func alike(targets []app.ImportTarget) []app.ImportTarget {
	var out []app.ImportTarget
	var at [][]string
	for _, t := range targets {
		i := slices.IndexFunc(out, func(o app.ImportTarget) bool {
			o.Runtime, o.Path, o.Owner, o.Digest, o.Kept = t.Runtime, t.Path, t.Owner, t.Digest, t.Kept
			return reflect.DeepEqual(o, t)
		})
		if i < 0 {
			i = len(out)
			out, at = append(out, t), append(at, nil)
		}
		at[i] = append(at[i], t.Runtime)
	}
	for i := range out {
		out[i].Runtime = list(at[i])
	}
	return out
}

// settings names the keys of a runtime's own files that an install changes,
// and never a value.
func (w importWords) settings(p app.ImportPreview, f future) []row {
	var out []row
	for _, x := range p.Settings {
		switch x.Effect {
		case app.EffectFails, app.EffectHandover:
			continue // stops says why
		case app.EffectTakeOver:
			var keys []string
			for _, k := range x.Adopted {
				keys = append(keys, keyName(k))
			}
			out = append(out, row{where: plain(f.then("manage") + " " + list(keys) + " in " + filepath.Base(x.Path) + " of " + x.Runtime + ", which is equal already")})
			continue
		}
		out = append(out, row{where: plain(f.then("change") + " " + filepath.Base(x.Path) + " in " + x.Runtime)})
		for _, k := range x.Keys {
			name, what, _ := strings.Cut(k, " ")
			line := dim(keyName(name) + " " + what)
			if strings.Contains(what, "REPLACES") || strings.Contains(what, "local edit") {
				line = yellow(keyName(name) + " " + strings.Replace(what, "REPLACES", "replaces", 1))
			}
			out = append(out, row{where: "  " + line})
		}
	}
	return out
}

// others are the files outside the component: those that change with it, and
// a count of what the next install does in any case.
func (w importWords) others(p app.ImportPreview, f future) []row {
	var out []row
	waiting := map[app.ImportEffect]int{}
	for _, o := range p.Others {
		switch {
		case o.Already && len(p.Fetches) > 0: // which can change that
		case o.Already:
			waiting[o.Effect]++
		case w.verbose || !strings.HasSuffix(o.Path, "skill-index.txt"): // DotCrate's own list of the skills
			out = append(out, row{where: plain(f.then("change") + " " + tilde(w.home, o.Path) + ": " + shortened(w.home, o.What))})
		}
	}
	var does []string
	for _, e := range []struct {
		effect app.ImportEffect
		verb   string
	}{{app.EffectCreate, "add"}, {app.EffectReplace, "replace"}, {app.EffectDelete, "delete"}, {app.EffectTakeOver, "manage"}, {app.EffectNone, "leave"}} {
		switch n := waiting[e.effect]; {
		case n > 0 && len(does) == 0:
			does = append(does, plural(n, "file")+" to "+e.verb)
		case n > 0:
			does = append(does, fmt.Sprintf("%d to %s", n, e.verb))
		}
	}
	if len(does) > 0 {
		out = append(out, row{where: plain("also has other work waiting, "+list(does)+"   ") + accent("→ dotcrate install --dry-run")})
	}
	return out
}

// replaces says what an install changes in a copy that stands there.
func (w importWords) replaces(t app.ImportTarget, f future) []row {
	var out []row
	say := func(words text) { out = append(out, row{where: words}) }
	if len(t.Replaced) > 0 {
		words := f.then("replace") + " " + some(t.Replaced, "file") + " in " + t.Runtime + ", after a backup"
		if t.Reason != app.ContentDiffers { // it is a link, or keys go
			words += ": " + shortened(w.home, t.Reason)
		}
		say(yellow(words))
	}
	if len(t.Created) > 0 {
		say(plain(f.then("add") + " " + some(t.Created, "file") + " to " + t.Runtime))
	}
	if len(t.Deleted) > 0 {
		say(red(f.then("delete") + " " + some(t.Deleted, "file") + " from " + t.Runtime + ", an earlier install placed it"))
	}
	for _, l := range t.DeadLinks {
		say(yellow(f.then("replace") + " " + tilde(w.home, l.Path) + ", a link to " + tilde(w.home, l.Target) + " which does not exist: no backup, so note where it leads"))
	}
	for i, files := range [][]string{t.Replaced, t.Created, t.Deleted, t.Taken} {
		for _, f := range files {
			if n := len(out); n > 0 {
				out[n-1].more = append(out[n-1].more, mark([]string{changed, added, gone, same}[i])+" "+plain(f))
			}
		}
	}
	return out
}

// source is the better way for what npx skills installed: an import makes
// it the user's own, without reviews and updates.
func (w importWords) source(p app.ImportPreview) []text {
	o := p.Npx
	if o == nil {
		return nil
	}
	if p.InConfig || o.URL == "" {
		return []text{"  " + mark(attention) + " " + "npx skills manages it too, dotcrate import says how to take it out there"}
	}
	return []text{
		"  " + mark(attention) + " " + "npx skills installed it. An import makes it your own, without updates. To keep those, run instead",
		"    " + accent("→ "+addLine(app.ImportSource{URL: o.URL, Ref: o.Ref, Paths: []string{o.Path}})),
	}
}

// remarks are what -v adds: what stays, whose it is then, and the way back.
func (w importWords) remarks(p app.ImportPreview, dest string) []text {
	out := []text{dim("  Whose it is now: " + strings.Replace(p.Owner, ": ", ", ", 1))}
	var apart, kept []string
	where := map[string][]string{}
	for _, t := range p.Targets {
		files := list(t.Kept)
		switch {
		case t.Effect == app.EffectNone: // where all of it stays
			apart = append(apart, t.Runtime)
			continue
		case files == "":
			continue
		case where[files] == nil:
			kept = append(kept, files)
		}
		where[files] = append(where[files], t.Runtime)
	}
	for _, files := range kept {
		out = append(out, dim("  Not DotCrate's, so it stays: "+files+" in "+list(where[files])))
	}
	if n := len(apart); n > 0 {
		out = append(out, dim("  install.yml does not select it for "+list(apart)+", which "+agree(n, "stays", "stay")+" as "+agree(n, "it is", "they are")))
	}
	if !p.InConfig {
		out = append(out, dim("  It is your own then: DotCrate asks for no review of it and never updates it"),
			dim("  An import refuses a file named like a credential, but does not look for secrets inside. Read it before you share your config."),
			dim("  To undo the import, delete "+dest))
	}
	return append(out, dim("  To undo an install of it, save a copy, delete it from the config and install again. Replaced files are in ~/.dotcrate/backups."),
		dim("  What install manages, dotcrate uninstall removes"))
}
