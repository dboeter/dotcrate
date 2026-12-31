package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var allFates = []fate{fateFine, fateMissing, fateOld, fateEdited, fateForeign, fateEqual, fateDropped, fateKept, fateOther, fateReplaced, fateGone}

// One line speaks for all files of a component. Whatever is the matter with
// each of up to three files, it must not say of the whole what is true of one,
// nor leave out what concerns the user. Every combination is tried.
func TestALineIsTrueOfEachFile(t *testing.T) {
	home := t.TempDir()
	at := item{kind: kindSkill, name: "a", what: component(kindSkill, "a"), where: "claude"}
	says := map[string]func(fate) string{"status": driftWords, "dry run": changes{home: home}.say, "install": changes{home: home, ran: true}.say}
	var combos []fates
	var build func(fs fates)
	build = func(fs fates) {
		if len(fs) > 0 {
			combos = append(combos, slices.Clone(fs))
		}
		if len(fs) == 3 {
			return
		}
		for _, f := range allFates {
			name := fmt.Sprintf("f%d.md", len(fs))
			build(append(fs[:len(fs):len(fs)], file{path: filepath.Join(home, ".claude", "skills", "a", name), name: name, fate: f}))
		}
	}
	build(nil)
	for _, fs := range combos {
		for verb, say := range says {
			it, any := fs.row(home, at, say)
			for _, wrong := range lies(fs, it, any, verb) {
				t.Errorf("%s of %v says %s %q: %s", verb, kinds(fs), it.mark, ansi.Strip(string(it.why)), wrong)
			}
		}
		if t.Failed() {
			return // one is enough to find the cause
		}
	}
}

func kinds(fs fates) []string {
	names := []string{"fine", "missing", "old", "edited", "foreign", "equal", "dropped", "kept", "other", "replaced", "gone"}
	var out []string
	for _, f := range fs {
		out = append(out, names[f.fate])
	}
	return out
}

// lies checks one line against the files that it is about.
func lies(fs fates, it item, any bool, verb string) []string {
	var out []string
	wrong := func(is bool, what string) {
		if is {
			out = append(out, what)
		}
	}
	why := ansi.Strip(string(it.why))
	of := func(k ...fate) int { return fs.count(k...) }
	planned := len(fs) - of(fateDropped, fateKept, fateOther, fateReplaced, fateGone)
	written := of(fateMissing, fateOld, fateEdited, fateForeign, fateDropped, fateReplaced)
	mine := of(fateEdited, fateForeign, fateKept, fateOther, fateReplaced)
	if wrong(any != (of(fateFine) < len(fs)), "a line, or none, where the other is right"); !any {
		return out
	}
	wrong(it.mark == added && of(fateMissing) < len(fs), "new, but a part was there")
	wrong(it.mark == gone && planned > 0, "gone, but the config has it")
	wrong(planned == 0 && written > 0 && it.mark != gone, "it goes, and the mark does not say so")
	wrong(it.mark == same && of(fateEqual, fateFine, fateGone) < len(fs), "equal, but something is not")
	wrong(it.odd != (mine > 0), "the user's own work decides whether it keeps its line")
	wrong(it.writes != (written > 0), "what is written")
	wrong(len(it.files) != len(fs)-of(fateFine), "-v must name each file")
	for _, f := range fs {
		named := strings.Contains(why, f.name)
		left := f.fate == fateKept || f.fate == fateOther
		all := planned == 0 && of(f.fate)+of(fateGone) == len(fs)
		wrong(left && !named && !all, f.name+" stays, and nothing says which file")
		wrong(left && named && all && len(fs) > 1, "all of it stays, and it names a file")
		wrong(f.fate == fateEqual && !named && of(fateEqual) < len(fs), f.name+" is taken over in silence")
		wrong(f.fate == fateFine && named, f.name+" is fine")
		wrong(f.fate == fateEdited && !strings.Contains(why, "edit"), "the edit is not named")
		wrong(f.fate == fateForeign && !strings.Contains(why, "another file") && !strings.Contains(why, "not place") && !strings.Contains(why, "was there"), "the file of another is not named")
	}
	if verb == "status" {
		wrong(planned == 0 && !strings.HasPrefix(why, "no longer selected"), "the config does not have it any more")
		wrong(planned > 0 && strings.Contains(why, "no longer selected"), "the config still has it")
		wrong(strings.Contains(why, "missing") && of(fateMissing) == 0, "nothing is missing")
		wrong(why == "missing" && of(fateMissing) < planned, "a part is there")
		wrong(planned > 0 && of(fateMissing, fateOld, fateDropped) > 0 && !strings.Contains(why, "missing") && !strings.Contains(why, "out of date"), "it is not up to date")
	}
	// the first line counts the component, or the files of it
	starts, stops := len(it.managed(it.starts)), len(it.managed(it.stops))
	whole := planned == 0 && written == 0
	wrong(starts != of(fateEqual) && (of(fateEqual) < len(fs) || starts != 1), "what DotCrate starts to manage")
	wrong(!whole && stops != of(fateKept, fateOther, fateGone) || whole && stops != 1, "what DotCrate stops to manage")
	return out
}

// The key that registers a hook is no file of it: several hooks can share it.
func TestARegistrationDoesNotSpeakForTheHook(t *testing.T) {
	at := item{kind: kindHook, name: "g", where: "claude"}
	part := func(name string, f fate) file { return file{path: name, name: name, fate: f} }
	key := func(f fate) file {
		return file{path: "settings.json#/hooks/Stop", name: "settings.json", fate: f, registration: true}
	}
	for _, c := range []struct {
		files fates
		want  string
	}{
		{fates{part("HOOK.md", fateMissing), key(fateMissing)}, "+ "},
		{fates{part("HOOK.md", fateMissing), key(fateOld)}, "+ "},
		{fates{part("HOOK.md", fateDropped), key(fateOld)}, "- "},
		{fates{part("HOOK.md", fateDropped), key(fateDropped)}, "- "},
		{fates{part("HOOK.md", fateEqual), key(fateEqual)}, "= "},
		{fates{part("HOOK.md", fateEqual), part("g.sh", fateEqual), key(fateMissing)}, "~ HOOK.md and g.sh are equal already"},
		{fates{part("HOOK.md", fateKept), key(fateOld)}, "- left there, you edited it"},
	} {
		it, _ := c.files.row("", at, changes{ran: true}.say)
		if got := it.mark + " " + ansi.Strip(string(it.why)); got != c.want {
			t.Errorf("%+v: %q, want %q", c.files, got, c.want)
		}
	}
}
