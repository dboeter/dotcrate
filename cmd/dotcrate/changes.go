package main

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// forecast is what an install does, as core says it: by file, and by key of
// a settings file.
type forecast struct {
	files []core.Change
	keys  map[string][]core.KeyChange
}

func foresee(cfg plan.Config, home string, records []plan.Record) (forecast, error) {
	merges, err := core.MergeChanges(cfg, home, records)
	if err != nil {
		return forecast{}, err
	}
	f := forecast{keys: map[string][]core.KeyChange{}}
	for _, m := range merges {
		f.keys[m.Destination] = m.Changes
	}
	// core leaves out a key that the config dropped and that is gone already,
	// since install writes nothing for it. What status cannot read, the
	// forecast refuses.
	verdicts, _ := core.Status(cfg, home, records)
	for _, v := range verdicts {
		if v.Code == core.StatusStale && v.Action == core.ActionNone && v.Key != "" {
			f.keys[v.Destination] = append(f.keys[v.Destination], core.KeyChange{Key: v.Key, Op: goneAlready})
		}
	}
	f.files, err = core.Forecast(cfg, home, records)
	return f, err
}

// without is what f has and still has not: what happened between the two.
func (f forecast) without(still forecast) forecast {
	out := forecast{keys: f.keys}
	for _, c := range f.files {
		if !slices.ContainsFunc(still.files, func(s core.Change) bool {
			return s.Destination == c.Destination && s.Action == c.Action && s.Adopts == c.Adopts
		}) {
			out.files = append(out.files, c)
		}
	}
	return out
}

// goneAlready: install only drops DotCrate's record of it.
const goneAlready = "already gone"

// changes words a forecast for people: by component, settings key and file
// of a runtime. ran words it for an install that has run.
type changes struct {
	home string
	ran  bool
}

// sum says in one line what an install does: what it writes, or when that is
// nothing, what it starts or stops to manage. It is empty for no change.
func (w changes) sum(items []item) string {
	var writes, starts, stops []item
	for _, it := range items {
		switch {
		case it.written():
			writes = append(writes, it)
		case it.mark == same:
			starts = append(starts, it)
		case it.part: // DotCrate goes on with the rest of the component
			for _, f := range it.files {
				stops = append(stops, item{kind: kindFile, name: string(f)})
			}
		default:
			stops = append(stops, it)
		}
	}
	if what, n := tally(writes); n > 0 {
		return w.tense(what+" would change", "Installed, "+what+" changed")
	}
	var parts []string
	if what, n := tally(starts); n > 0 {
		parts = append(parts, w.tense("start", "started")+" managing "+what)
	}
	if what, n := tally(stops); n > 0 {
		parts = append(parts, w.tense("stop", "stopped")+" managing "+what)
	}
	if len(parts) == 0 {
		return ""
	}
	return w.tense("Nothing to write, DotCrate would ", "Installed, nothing to write, DotCrate ") + list(parts)
}

// thingAt says what the file at path is to its reader: a component's, or a
// file of the runtime itself.
func thingAt(home, path string) item {
	at, known := adapters.PlaceOf(home, path)
	switch {
	case at.Name != "":
		return item{kind: at.Type.Dir(), name: at.Name, what: component(at.Type.Dir(), at.Name), where: at.Runtime}
	case !known: // an older version or another home put it there, or it is DotCrate's own
		return item{kind: kindFile, name: path, what: plain(tilde(home, path))}
	}
	it := item{kind: kindSettings, name: path, what: plain(filepath.Base(path)), where: at.Runtime}
	if locationKind(home, path) == adapters.LocationInstructions {
		it.kind = kindInstructions
	}
	return it
}

func locationKind(home, path string) adapters.LocationKind {
	for _, rt := range adapters.Runtimes() {
		for _, l := range rt.Locations(home) {
			if l.Path == path {
				return l.Kind
			}
		}
	}
	return ""
}

// items lists what f changes, what is in its way first. The keys that
// register hooks follow from the hooks themselves, and DotCrate's own list
// of skills from the skills, so they show only when nothing else does.
func (w changes) items(f forecast) []item {
	var stops, parts, settings, own []item
	type thing struct{ kind, name, where string }
	var order []thing
	files := map[thing][]core.Change{}
	for _, c := range f.files {
		switch {
		case c.Action == core.ActionRefuse:
			stops = append(stops, w.stop(c))
		case c.Merge:
			settings = append(settings, w.settings(c, f.keys[c.Destination])...)
		case strings.HasPrefix(c.Destination, core.StateDir(w.home)+string(filepath.Separator)):
			at := thingAt(w.home, c.Destination)
			at.own = true
			own = append(own, w.file(at, []core.Change{c})...)
		default:
			at := w.thing(c)
			k := thing{at.kind, at.name, at.where}
			if files[k] == nil {
				order = append(order, k)
			}
			files[k] = append(files[k], c)
		}
	}
	for _, k := range order {
		parts = append(parts, w.file(w.thing(files[k][0]), files[k])...)
	}
	rank := []string{kindSkill, kindAgent, kindHook, kindInstructions, kindSettings, kindFile}
	slices.SortStableFunc(parts, func(a, b item) int {
		return slices.Index(rank, a.kind) - slices.Index(rank, b.kind)
	})
	for _, it := range settings {
		if it.kind != kindHook {
			parts = append(parts, it)
			continue
		}
		// the hook that it registers is above, when it changes too
		it.kind = kindSetting
		i := slices.IndexFunc(parts, func(p item) bool { return p.kind == kindHook && p.where == it.where })
		if i < 0 || it.odd {
			parts = append(parts, it)
		} else {
			parts[i].files = append(parts[i].files, it.files...)
		}
	}
	for _, it := range own {
		if len(parts) == 0 || it.odd {
			parts = append(parts, it)
		} else {
			parts[0].files = append(parts[0].files, it.files...)
		}
	}
	return append(stops, parts...)
}

// thing names what c is a file of. The plan knows a component's name; for a
// file that it no longer has, the path says it.
func (w changes) thing(c core.Change) item {
	it := placedAt(w.home, c.Destination, c.From.Type, c.From.Installed)
	if c.Owner != "" && c.Owner != "shared" {
		it.where = c.Owner
	}
	return it
}

// file words the changes of one component's files at one runtime.
func (w changes) file(at item, files []core.Change) []item {
	at.mark = changed
	switch {
	case !slices.ContainsFunc(files, func(c core.Change) bool { return c.Action != core.ActionCreate }):
		at.mark = added
	case !slices.ContainsFunc(files, func(c core.Change) bool { return c.Owner != "" }): // the config has it no more
		at.mark = gone
	}
	var out []item
	var about [][]string // the files of each of out, by their path in the component
	for _, c := range files {
		it, fileMark := w.action(at, c)
		if fileMark == "" {
			continue
		}
		i := slices.IndexFunc(out, func(o item) bool { return o.why == it.why && o.mark == it.mark })
		if i < 0 {
			i = len(out)
			out, about = append(out, it), append(about, nil)
		}
		out[i].files = append(out[i].files, mark(fileMark)+" "+plain(tilde(w.home, c.Destination)))
		about[i] = append(about[i], partOf(w.home, c.Destination, at.name))
	}
	allGone := at.mark == gone && len(out) == 1
	for i := range out {
		if it := &out[i]; it.stays && len(files) > 1 && !allGone { // the rest of the component is another matter
			it.part = true
			it.why = ofFiles(about[i], it.why)
		}
	}
	return most(out)
}

// action says what c does to it, and the mark of the file itself. No mark
// means that nothing happens.
func (w changes) action(it item, c core.Change) (item, string) {
	fileMark := changed
	switch c.Action {
	case core.ActionNone:
		switch {
		case c.Adopts:
			it.mark = same
			return it, same
		case c.Owner == "":
			it.stays, it.why = true, dim(goneAlready)
			return it, gone
		}
		return it, ""
	case core.ActionCreate:
		fileMark = added
	case core.ActionDelete:
		fileMark = gone
	case core.ActionReplace, core.ActionReplaceLink:
		it.why = yellow(w.replaced(c))
	case core.ActionRetire:
		it.mark, fileMark = gone, gone
		it.why = yellow(w.tense("a file with another name replaces it, your edit is backed up", "a file with another name replaced it, "+w.backedUp("your edit")))
	case core.ActionRelease:
		it.mark, fileMark, it.stays = attention, attention, true
		it.why = yellow(w.tense("stays, you edited it", "left there, you edited it"))
	case core.ActionReleaseOther:
		it.mark, fileMark, it.stays = attention, attention, true
		it.why = yellow(w.tense("stays", "left there") + ", something else is in its place")
	}
	it.odd = it.why != ""
	if it.own && !it.odd {
		it.why = dim(ownList)
	}
	return it, fileMark
}

// most keeps the lines about one component that say the most: what concerns
// the user's own work, else what is written. The first one takes the files
// of those that it leaves out.
func most(items []item) []item {
	for _, says := range []func(item) bool{
		func(it item) bool { return it.odd },
		item.written,
	} {
		first := slices.IndexFunc(items, says)
		if first < 0 {
			continue
		}
		var out []item
		var rest []text
		writes := false
		for _, it := range items {
			writes = writes || it.written()
			if says(it) {
				out = append(out, it)
			} else {
				rest = append(rest, it.files...)
			}
		}
		out[0].files = append(out[0].files, rest...)
		out[0].writes = writes
		return out
	}
	return items
}

// noteTakenOver says what the mark for something equal means to the user, who
// may have put it there.
func (s *screen) noteTakenOver(items []item) {
	if slices.ContainsFunc(items, func(it item) bool { return it.mark == same }) {
		s.add(dim("  = equal already, DotCrate manages it from then on and an uninstall removes it too"))
	}
}

func (w changes) tense(will, did string) string {
	if w.ran {
		return did
	}
	return will
}

func (w changes) backedUp(what string) string {
	return what + " is in " + tilde(w.home, core.BackupRoot(w.home))
}

// replaced says what a write puts out of the way, or nothing when that is
// what DotCrate itself wrote.
func (w changes) replaced(c core.Change) string {
	switch {
	case c.Action == core.ActionReplaceLink:
		return w.tense("replaces a link to "+tilde(w.home, c.Target)+", which leads nowhere", "replaced a link to "+tilde(w.home, c.Target)+", which led nowhere")
	case c.Link != "":
		return w.tense("replaces", "replaced") + " a link to " + tilde(w.home, c.Target) + ", which stays as it is"
	case c.LocalEdit && c.Managed:
		return w.tense("replaces your edit, after a backup", w.backedUp("your edit"))
	case c.LocalEdit:
		return w.tense("replaces a file that DotCrate did not place, after a backup", w.backedUp("the file that was there"))
	}
	return ""
}

// stop is what makes install refuse to start. One linked directory stops
// every file below it, and is one thing.
func (w changes) stop(c core.Change) item {
	it := w.thing(c)
	it.mark, it.odd = stopped, true
	it.files = []text{plain(tilde(w.home, c.Destination))}
	it.why = plain(shortened(w.home, reasonAlone(c.Reason, c.Destination)))
	switch c.Link {
	case "":
	case c.Destination:
		it.why = linkedFile(w.home, c.Target)
	default:
		it.kind, it.name, it.what, it.linked = kindFile, c.Link, plain(tilde(w.home, c.Link)), true
		it.why = linkedDirectory(w.home, c.Target)
	}
	return it
}

func linkedFile(home, target string) text {
	return plain("a link to " + tilde(home, target) + ", replace it with a regular file")
}

func linkedDirectory(home, target string) text {
	return plain("a link to " + tilde(home, target) + ", install needs a real directory")
}

// reasonAlone is reason without the path that it is about, since the line
// names that already.
func reasonAlone(reason, path string) string {
	if _, why, ok := strings.Cut(reason, path+": "); ok {
		return why
	}
	return strings.TrimLeft(strings.TrimPrefix(reason, path), ": ")
}

// settings words the changes of a settings file, one item per key. A key
// that registers a hook comes back as a hook, for items to place.
func (w changes) settings(c core.Change, keys []core.KeyChange) []item {
	at := w.thing(c)
	at.kind = kindSetting
	if c.Action == core.ActionRelease {
		at.kind, at.mark, at.odd, at.stays = kindSettings, attention, true, true
		at.why = yellow("stays as it is, no longer managed: " + shortened(w.home, reasonAlone(c.Reason, c.Destination)))
		return []item{at}
	}
	var out, parents []item
	for _, k := range keys {
		it := at
		it.name = c.Destination + "#" + k.Key
		it.mark = map[string]string{
			core.ChangeAdd: added, core.ChangeSet: changed, core.ChangeRemove: gone, core.ChangeParent: gone,
			core.ChangeLeave: attention, core.ChangeAdopt: same, goneAlready: gone,
		}[k.Op]
		it.files = append([]text{mark(it.mark) + " " + plain(tilde(w.home, c.Destination)+"#"+k.Key)}, longValues(k)...)
		it.detail = dim(keyName(k.Key) + values(k))
		switch {
		case k.Op == core.ChangeParent: // follows from the key that was in it
			parents = append(parents, it)
			continue
		case k.Op == core.ChangeLeave:
			it.why, it.odd, it.stays = yellow(w.tense("stays, you edited it", "left there, you edited it")), true, true
		case k.Op == goneAlready:
			it.why, it.stays = dim(goneAlready), true
		case k.Foreign:
			it.why, it.odd = yellow(w.tense("replaces what is there, after a backup", w.backedUp("what was there"))), true
		case k.LocalEdit:
			it.why, it.odd = yellow(w.tense("replaces your edit, after a backup", w.backedUp("your edit"))), true
		}
		if locationKind(w.home, c.Destination) == adapters.LocationHookRegistration || strings.HasPrefix(k.Key, "/hooks/") {
			it.kind = kindHook
		}
		out = append(out, it)
	}
	if len(out) == 0 {
		return parents
	}
	for _, it := range parents {
		out[len(out)-1].files = append(out[len(out)-1].files, it.files...)
	}
	return out
}

// keyName is a JSON pointer as people write a key.
func keyName(pointer string) string {
	parts := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	for i, p := range parts {
		parts[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(p)
	}
	return strings.Join(parts, ".")
}

// longestValue is what of a value fits in a line. A cut one tells nothing,
// since the ends of two values can differ.
const longestValue = 30

// values is ": old → new" when both are short and no secret. An install is
// often run where others can read along.
func values(k core.KeyChange) string {
	if secret(k) {
		return ""
	}
	var both []string
	for _, v := range []string{k.Old, k.New} {
		if v == "" {
			continue
		}
		if v = textfmt.EscapeLine(v); ansi.StringWidth(v) > longestValue {
			return ""
		}
		both = append(both, v)
	}
	if len(both) == 0 {
		return ""
	}
	return ": " + strings.Join(both, " → ")
}

// longValues is what -v adds for a value that the line leaves out: the
// entries of a list that go and come, else the whole of both.
func longValues(k core.KeyChange) []text {
	const indent = "    "
	switch {
	case !slices.Contains([]string{core.ChangeAdd, core.ChangeSet, core.ChangeRemove}, k.Op) || values(k) != "":
		return nil
	case secret(k):
		return []text{indent + dim("value left out, it can be a secret")}
	}
	was, is := entries(k.Old), entries(k.New)
	var out []text
	for _, v := range was {
		if i := slices.Index(is, v); i >= 0 {
			is = slices.Delete(is, i, i+1)
			continue
		}
		out = append(out, indent+mark(gone)+" "+plain(v))
	}
	for _, v := range is {
		out = append(out, indent+mark(added)+" "+plain(v))
	}
	if len(out) == 0 {
		out = []text{indent + dim("the same entries in another order")}
	}
	return out
}

// entries is each entry of a list, and any other value as the only one.
func entries(value string) []string {
	var list []json.RawMessage
	if value == "" {
		return nil
	}
	if json.Unmarshal([]byte(value), &list) != nil {
		return []string{value}
	}
	var out []string
	for _, e := range list {
		out = append(out, string(e))
	}
	return out
}

// secretName matches a key that can hold a password or a token. It errs on
// the side of yes. A hook, a command and an address often have one in them.
var secretName = regexp.MustCompile(`(?i:env|header|key|token|secret|pass|auth|credential|cookie|bearer|session|private|cert|sign|salt|dsn|hook|command|args|url)|(?i:(^|[/_-])pat([/_-]|$))|[a-z]Pat([/_A-Z-]|$)`)

// secret reports whether k, or a key inside its values, can hold a secret.
func secret(k core.KeyChange) bool {
	if yes := func(v string) bool { return v == "" || v == "true" || v == "false" }; yes(k.Old) && yes(k.New) {
		return false
	}
	names := []string{k.Key}
	for _, v := range []string{k.Old, k.New} {
		var doc any
		if json.Unmarshal([]byte(v), &doc) == nil {
			names = append(names, keysIn(doc)...)
		}
	}
	return slices.ContainsFunc(names, secretName.MatchString)
}

func keysIn(doc any) []string {
	var out []string
	switch v := doc.(type) {
	case map[string]any:
		for k, e := range v {
			out = append(append(out, k), keysIn(e)...)
		}
	case []any:
		for _, e := range v {
			out = append(out, keysIn(e)...)
		}
	}
	return out
}
