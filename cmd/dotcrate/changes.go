package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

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
	// own are the keys that the settings files of the config hold, with the
	// path of the file that they go to. No hook component registers those.
	own map[string]bool
	// events are what each installed HOOK.md registers, by its path.
	events map[string][]string
}

func foresee(cfg plan.Config, home string, records []plan.Record) (forecast, error) {
	merges, err := core.MergeChanges(cfg, home, records)
	if err != nil {
		return forecast{}, err
	}
	f := forecast{keys: map[string][]core.KeyChange{}, events: map[string][]string{}}
	for _, m := range merges {
		f.keys[m.Destination] = m.Changes
	}
	// core leaves out a key that the config dropped and that is gone already,
	// since install writes nothing for it. What status cannot read, the
	// forecast refuses.
	verdicts, _ := core.Status(cfg, home, records)
	f.own = ownKeys(verdicts)
	for _, v := range verdicts {
		if v.Code == core.StatusStale && v.Action == core.ActionNone && v.Key != "" {
			f.keys[v.Destination] = append(f.keys[v.Destination], core.KeyChange{Key: v.Key, Op: goneAlready})
		}
	}
	f.files, err = core.Forecast(cfg, home, records)
	for _, c := range f.files {
		if filepath.Base(c.Destination) == hookFile {
			f.events[c.Destination] = adapters.HookEvents(home, c.Destination)
		}
	}
	return f, err
}

func ownKeys(verdicts []core.Verdict) map[string]bool {
	out := map[string]bool{}
	for _, v := range verdicts {
		if v.Key != "" && v.Owner != "" && !v.Rendered {
			out[v.Destination+"#"+v.Key] = true
		}
	}
	return out
}

// without is what f has and still has not: what happened between the two. It
// keeps the files that were as they must be, which tell a new component from
// an old one.
func (f forecast) without(still forecast) forecast {
	out := forecast{keys: map[string][]core.KeyChange{}, own: f.own, events: f.events}
	for at, keys := range f.keys {
		// the file says nothing of a key that is gone already
		out.keys[at] = slices.DeleteFunc(slices.Clone(keys), func(k core.KeyChange) bool {
			return k.Op == goneAlready && slices.ContainsFunc(still.keys[at], func(s core.KeyChange) bool { return s.Key == k.Key && s.Op == k.Op })
		})
	}
	for _, c := range f.files {
		same := func(s core.Change) bool {
			return s.Destination == c.Destination && s.Action == c.Action && s.Adopts == c.Adopts
		}
		if fateOf(c) == fateFine || !slices.ContainsFunc(still.files, same) {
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
	home   string
	ran    bool
	coming coming // what the forecast leaves out, since it is not fetched yet
}

// sum says in one line what an install does: what it writes, or when that is
// nothing, what it starts or stops to manage. It is empty for no change.
func (w changes) sum(items []item) string {
	var writes, starts, stops []item
	for _, it := range items {
		if it.follows {
			continue
		}
		if it.writes {
			writes = append(writes, it)
		}
		starts = append(starts, it.managed(it.starts)...)
		stops = append(stops, it.managed(it.stops)...)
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

// items lists what f changes, what is in its way first. DotCrate's own list of
// the skills follows from whatever else changes.
func (w changes) items(f forecast) []item {
	var stops []obstacle
	var settings, own []item
	var order []place
	groups, at := map[place]fates{}, map[place]item{}
	for _, c := range f.files {
		switch {
		case c.Action == core.ActionRefuse, c.Merge && c.Action == core.ActionRelease && adapters.AwaitsKeys(w.coming, w.home, c.Destination):
			stops = append(stops, w.obstacle(c))
		case c.Merge:
			settings = append(settings, w.settings(c, f.keys[c.Destination], f.own)...)
		case strings.HasPrefix(c.Destination, core.StateDir(w.home)+string(filepath.Separator)):
			it := ownFile(thingAt(w.home, c.Destination))
			if it, any := (fates{w.file(c, it)}).row(w.home, it, w.say); any {
				own = append(own, it)
			}
		default:
			it := w.thing(c)
			file, known := w.coming.before(it, w.file(c, it))
			if !known {
				continue
			}
			k := placeOf(it)
			if groups[k] == nil {
				order = append(order, k)
				at[k] = it
			}
			if events, ok := f.events[c.Destination]; ok {
				at[k] = at[k].registered(events)
			}
			groups[k] = append(groups[k], file)
		}
	}
	var parts []item
	for _, k := range order {
		if it, any := groups[k].row(w.home, at[k], w.say); any {
			parts = append(parts, it)
		}
	}
	sortByKind(parts)
	for _, it := range settings {
		it.follows = it.followsOneOf(parts)
		parts = append(parts, it)
	}
	for _, it := range own {
		it.follows = len(parts) > 0 && !it.odd
		parts = append(parts, it)
	}
	return append(blocked(w.home, stops), parts...)
}

// registersHooks reports whether key of the settings file at dest is where the
// runtime reads its hooks.
func registersHooks(home, dest, key string) bool {
	return locationKind(home, dest) == adapters.LocationHookRegistration || strings.HasPrefix(key, "/hooks/")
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

func (w changes) obstacle(c core.Change) obstacle {
	o := obstacle{at: w.thing(c), path: c.Destination, reason: c.Reason}
	if c.Link != c.Destination {
		o.link = c.Link
	}
	return o
}

func (w changes) file(c core.Change, at item) file {
	f := file{path: c.Destination, name: partOf(w.home, c.Destination, at.name), fate: fateOf(c)}
	switch {
	case c.Action == core.ActionReplaceLink:
		f.says = w.tense("replaces a link to "+tilde(w.home, c.Target)+", which leads nowhere", "replaced a link to "+tilde(w.home, c.Target)+", which led nowhere")
	case f.fate == fateForeign && c.Link != "":
		f.says = w.tense("replaces", "replaced") + " a link to " + tilde(w.home, c.Target) + ", which stays as it is"
	}
	return f
}

func fateOf(c core.Change) fate {
	switch c.Action {
	case core.ActionCreate:
		return fateMissing
	case core.ActionReplace, core.ActionReplaceLink:
		switch {
		case c.Link != "" || c.LocalEdit && !c.Managed:
			return fateForeign
		case c.LocalEdit:
			return fateEdited
		}
		return fateOld
	case core.ActionDelete:
		return fateDropped
	case core.ActionRelease:
		return fateKept
	case core.ActionReleaseOther:
		return fateOther
	case core.ActionRetire:
		return fateReplaced
	}
	switch { // nothing is written
	case c.Adopts:
		return fateEqual
	case c.Owner == "":
		return fateGone
	}
	return fateFine
}

// say words what happens to work of the user. The mark says the rest.
func (w changes) say(f fate) string {
	switch f {
	case fateEdited:
		return w.tense("replaces your edit, after a backup", w.backedUp("your edit"))
	case fateForeign:
		return w.tense("replaces a file that DotCrate did not place, after a backup", w.backedUp("the file that was there"))
	case fateKept:
		return w.tense("stays, you edited it", "left there, you edited it")
	case fateOther:
		return w.tense("stays", "left there") + ", something else is in its place"
	case fateReplaced:
		return w.tense("a file with another name replaces it, your edit is backed up", "a file with another name replaced it, "+w.backedUp("your edit"))
	case fateOpen:
		return canReplace
	}
	return ""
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

// noteTakenOver says what it means that something is equal already: the user
// may have put it there.
func (s *screen) noteTakenOver(items []item, verbose bool) {
	if slices.ContainsFunc(items, func(it item) bool { return len(it.starts) > 0 && (verbose || !it.follows) }) {
		s.add(dim("  Equal already (=): DotCrate manages it from then on, so an uninstall removes it too"))
	}
}

// settings makes a line for each key of a settings file that changes. own are
// the keys that a settings file of the config holds.
func (w changes) settings(c core.Change, keys []core.KeyChange, own map[string]bool) []item {
	at := w.thing(c)
	if c.Action == core.ActionRelease {
		return []item{givenUp(w.home, at, c.Destination, c.Reason)}
	}
	at.kind = kindSetting
	hidden := map[string]bool{}
	var out, parents []item
	for _, k := range keys {
		at.name = c.Destination + "#" + k.Key
		f := file{path: at.name, name: filepath.Base(c.Destination), fate: keyFates[k.Op]}
		switch {
		case f.fate == fateKept || f.fate == fateEqual || f.fate == fateDropped:
		case k.Foreign:
			f.fate, f.says = fateForeign, w.tense("replaces what is there, after a backup", w.backedUp("what was there"))
		case k.LocalEdit:
			f.fate = fateEdited
		}
		at.registers, at.removed = registersHooks(w.home, c.Destination, k.Key) && !own[at.name], k.Removed
		f, known := w.coming.before(at, f)
		hidden[at.name] = !known
		it, _ := fates{f}.row(w.home, at, w.say)
		if !it.registers { // the HOOK.md has the values
			it.files = append(it.files, longValues(k)...)
		}
		it.detail = dim(keyName(k.Key) + values(k))
		if k.Op == core.ChangeParent {
			parents = append(parents, it)
			continue
		}
		out = append(out, it)
	}
	if len(out) == 0 {
		return parents
	}
	for _, p := range parents { // it goes with the last key that was in it
		at := len(out) - 1
		for i, it := range out {
			if strings.HasPrefix(it.name, p.name+"/") {
				at = i
			}
		}
		out[at].files = append(out[at].files, p.files...)
	}
	return slices.DeleteFunc(out, func(it item) bool { return hidden[it.name] })
}

// givenUp is the line about the settings file at path that nobody can read, when
// no component has a key for it any more.
func givenUp(home string, at item, path, reason string) item {
	at.kind, at.name, at.detail = kindSettings, path, ""
	f := file{path: path, fate: fateKept, says: "stays as it is, no longer managed: " + shortened(home, reasonAlone(reason, path))}
	it, _ := fates{f}.row(home, at, func(fate) string { return "" })
	return it
}

var keyFates = map[string]fate{
	core.ChangeAdd: fateMissing, core.ChangeSet: fateOld, core.ChangeAdopt: fateEqual,
	core.ChangeRemove: fateDropped, core.ChangeParent: fateDropped, core.ChangeLeave: fateKept, goneAlready: fateGone,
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
	entries := func(items []string, value string) []string {
		if items == nil && value != "" {
			return []string{value}
		}
		return items
	}
	was, is := entries(k.OldItems, k.Old), slices.Clone(entries(k.NewItems, k.New))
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

// secret reports whether k can hold a password or a token, going by its name
// and by the names inside its values. It errs on the side of yes. An address
// can have one in it, and so can a command.
func secret(k core.KeyChange) bool {
	if yesOrNo := func(v string) bool { return v == "" || v == "true" || v == "false" }; yesOrNo(k.Old) && yesOrNo(k.New) {
		return false
	}
	return strings.Contains(k.Old+k.New, "://") || slices.ContainsFunc(append([]string{k.Key}, k.Fields...), secretName)
}

var (
	secretParts = regexp.MustCompile(`(?i)env|header|key|token|secret|pass|phrase|pwd|auth|login|cred|cookie|bearer|session|private|cert|sign|salt|jwt|dsn|url|proxy|connection|hook|command|cmd|args|helper|notify`)
	// these are parts of other words too
	secretWords = []string{"pat", "pin", "otp", "psk", "pw", "pem", "ssh", "sas", "uri", "seed", "access", "refresh", "account", "license"}
	wordEnds    = regexp.MustCompile(`([a-z0-9])([A-Z])|([A-Z])([A-Z][a-z])`)
)

func secretName(key string) bool {
	words := strings.FieldsFunc(wordEnds.ReplaceAllString(key, "$1$3 $2$4"), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return secretParts.MatchString(key) || slices.ContainsFunc(words, func(w string) bool { return slices.Contains(secretWords, strings.ToLower(w)) })
}
