package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func tomlRec(cfg plan.Config, home string) plan.Record {
	return plan.Record{
		Kind:        "merge",
		Owner:       "shared",
		Source:      filepath.Join(cfg.RepoRoot, "settings", "rt.toml"),
		Destination: filepath.Join(home, ".rt", "config.toml"),
		Argument:    FormatTOML,
	}
}

// A runtime-written config.toml: comments, a trust table, hook approvals.
const runtimeTOML = `# my codex config
model = "gpt-5" # picked in /model

[projects."/home/u/code"]
trust_level = "trusted"

[tui]
# the theme I like
theme = "dark"

[hooks.state."guard:0"]
enabled = true
trusted_hash = "abc"
`

// Install edits only owned lines: comments, layout and every table the
// runtime wrote survive; a reinstall writes nothing; a fragment change
// edits or drops only its own lines; uninstall leaves the runtime's file.
func TestTOMLMergeRoundTripKeepsEverythingElse(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "model = \"o3\"\nreview_model = \"o3\"\n\n[tui]\nanimations = false\n\n[features]\nweb_search = true\n")
	write(t, rec.Destination, runtimeTOML)
	reports, err := ApplyInstall(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reports, []string{"OVERWROTE " + rec.Destination + "#/model"}) {
		t.Fatalf("reports %v", reports)
	}
	installed := `# my codex config
model = "o3" # picked in /model
review_model = "o3"

[projects."/home/u/code"]
trust_level = "trusted"

[tui]
# the theme I like
theme = "dark"
animations = false

[hooks.state."guard:0"]
enabled = true
trusted_hash = "abc"

[features]
web_search = true
`
	if got := read(t, rec.Destination); got != installed {
		t.Fatalf("installed:\n%s\nwant:\n%s", got, installed)
	}
	if vs := codes(t, cfg, home, []plan.Record{rec}); len(Discrepancies(verdictsOf(t, cfg, home, rec))) != 0 {
		t.Fatalf("status after install %v", vs)
	}

	// reapplying the unchanged plan writes nothing and backs nothing up
	fi, _ := os.Stat(rec.Destination)
	before, _ := Backups(home, rec.Destination)
	if reports, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil || len(reports) != 0 {
		t.Fatalf("reinstall: %v %v", reports, err)
	}
	fi2, _ := os.Stat(rec.Destination)
	after, _ := Backups(home, rec.Destination)
	if !fi.ModTime().Equal(fi2.ModTime()) || len(after) != len(before) {
		t.Fatal("reinstalling an unchanged plan rewrote the file")
	}

	// the runtime changes its own table; the fragment changes and drops
	installed = strings.Replace(installed, `trust_level = "trusted"`, `trust_level = "untrusted"`, 1)
	write(t, rec.Destination, installed)
	write(t, rec.Source, "model = \"o4\"\n\n[tui]\nanimations = false\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	updated := `# my codex config
model = "o4" # picked in /model

[projects."/home/u/code"]
trust_level = "untrusted"

[tui]
# the theme I like
theme = "dark"
animations = false

[hooks.state."guard:0"]
enabled = true
trusted_hash = "abc"

`
	if got := read(t, rec.Destination); got != updated {
		t.Fatalf("updated:\n%s\nwant:\n%s", got, updated)
	}

	// uninstall deletes dotcrate's lines; model was the runtime's before dotcrate
	// overwrote it, so it goes too (the backup holds the old value)
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	removed := `# my codex config

[projects."/home/u/code"]
trust_level = "untrusted"

[tui]
# the theme I like
theme = "dark"

[hooks.state."guard:0"]
enabled = true
trusted_hash = "abc"

`
	if got := read(t, rec.Destination); got != removed {
		t.Fatalf("after uninstall:\n%s\nwant:\n%s", got, removed)
	}
}

func verdictsOf(t *testing.T, cfg plan.Config, home string, rec plan.Record) []Verdict {
	t.Helper()
	vs, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

// A new file gets dotcrate's keys only; a dotted key the file already uses is
// edited where it is; values keep their TOML types.
func TestTOMLMergeNewFileDottedKeysAndTypes(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "n = 3\nf = 1.5\nd = 2026-12-06\nlist = [\"a\", 1]\ntables = [{ x = 1 }]\n\n[a.b]\nc = \"q\\\"uote\"\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	want := "d = 2026-12-06\nf = 1.5\nlist = [\"a\", 1]\nn = 3\ntables = [{ x = 1 }]\n\n[a.b]\nc = \"q\\\"uote\"\n"
	if got := read(t, rec.Destination); got != want {
		t.Fatalf("new file:\n%s\nwant:\n%s", got, want)
	}
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); strings.TrimSpace(got) != "" {
		t.Fatalf("after uninstall %q, want an empty document", got)
	}

	write(t, rec.Source, "[tui]\ntheme = \"light\"\n")
	write(t, rec.Destination, "tui.theme = \"dark\" # dotted\nother = 1\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "tui.theme = \"light\" # dotted\nother = 1\n" {
		t.Fatalf("dotted edit %q", got)
	}
}

// A TOML destination that does not parse, or that defines a parent of an
// owned path as an inline table or an array of tables, is refused before
// any write; status reads INVALID with the reason.
// matrix: block
func TestTOMLMergeRefusesWhatItCannotEditInPlace(t *testing.T) {
	for name, c := range map[string]struct{ frag, dest, want string }{
		"malformed":      {"a = 1\n", "a = \n", "not valid TOML"},
		"inline table":   {"[tui]\ntheme = \"x\"\n", "tui = { theme = \"dark\" }\n", "inline table"},
		"array of table": {"[srv]\nx = 1\n", "[[srv]]\nx = 2\n", "array of tables"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := tomlRec(cfg, home)
			write(t, rec.Source, c.frag)
			write(t, rec.Destination, c.dest)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("install err = %v, want %q", err, c.want)
			}
			if got := read(t, rec.Destination); got != c.dest {
				t.Fatalf("refused install wrote %q", got)
			}
			vs := verdictsOf(t, cfg, home, rec)
			if len(vs) != 1 || vs[0].Code != StatusInvalid || !strings.Contains(vs[0].Reason, c.want) {
				t.Fatalf("status %v", vs)
			}
		})
	}
}

// Drift is per owned key; an edited key survives uninstall, reported.
func TestTOMLMergeDriftAndEditedKeyOnUninstall(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "a = 1\nb = 2\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, "a = 1\nb = 5 # mine\n")
	got := codes(t, cfg, home, []plan.Record{rec})
	want := []string{"OK|shared|" + rec.Destination + "#/a", "DRIFTED|shared|" + rec.Destination + "#/b"}
	if !slices.Equal(got, want) {
		t.Fatalf("status %v", got)
	}
	reports, err := ApplyUninstall(cfg, home, []plan.Record{rec})
	if err != nil || !slices.Equal(reports, []string{"DRIFTED " + rec.Destination + "#/b left in place"}) {
		t.Fatalf("uninstall %v %v", reports, err)
	}
	if got := read(t, rec.Destination); got != "b = 5 # mine\n" {
		t.Fatalf("after uninstall %q", got)
	}
}

// The preview of a TOML merge is the bytes install writes, and the dry
// run's values read as TOML.
func TestTOMLMergePreviewMatchesInstall(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "model = \"o3\"\n[tui]\nanimations = false\n")
	write(t, rec.Destination, runtimeTOML)
	preview, err := MergePreview(cfg, home, rec.Destination, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	changes, err := MergeChanges(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if c := changes[0].Changes; len(c) != 2 || c[0].New != "o3" && c[0].New != `"o3"` || c[1].Key != "/tui/animations" || c[1].New != "false" {
		t.Fatalf("changes %+v", changes)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != string(preview) {
		t.Fatalf("install wrote:\n%s\npreview said:\n%s", got, preview)
	}
}

// Records of one destination must share a format.
// matrix: block
func TestValidateRefusesMixedMergeFormatsAtOneDestination(t *testing.T) {
	cfg, home := testEnv(t)
	a := tomlRec(cfg, home)
	write(t, a.Source, "a = 1\n")
	b := mergeRec(cfg, home, "b.json")
	b.Destination = a.Destination
	write(t, b.Source, `{"b": 1}`)
	if err := Validate(cfg, home, []plan.Record{a, b}); err == nil || !strings.Contains(err.Error(), "merge format") {
		t.Fatalf("err = %v", err)
	}
}

// CRLF files keep CRLF, a file without a final newline gains one only
// before dotcrate's line, and a key that turns from a value into a table, or
// back, is rewritten without touching the rest.
func TestTOMLMergeLineEndingsAndShapeChanges(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "a = 1\n")
	write(t, rec.Destination, "x = 1\r\n[t]\r\ny = 2")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x = 1\r\na = 1\r\n[t]\r\ny = 2" {
		t.Fatalf("crlf %q", got)
	}
	write(t, rec.Source, "[a]\nb = 2\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x = 1\r\n[t]\r\ny = 2\r\n\r\n[a]\r\nb = 2\r\n" {
		t.Fatalf("value to table %q", got)
	}
	write(t, rec.Source, "a = \"v\"\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x = 1\r\na = \"v\"\r\n[t]\r\ny = 2\r\n\r\n" {
		t.Fatalf("table to value %q", got)
	}
}

// A fragment that renames the last key of a table, a root key, or turns
// the first table into a value installs; a quoted key holding '=' is
// edited where it is.
func TestTOMLMergeRenamesAndQuotedKeys(t *testing.T) {
	for name, c := range map[string]struct{ from, to, dest, want string }{
		"table key renamed":    {"[tui]\nfoo = 1\n", "[tui]\nbar = 2\n", "[tui]\n", "[tui]\nbar = 2\n"},
		"root key renamed":     {"foo = 1\n", "bar = 2\n", "x = 0\n[t]\ny = 1\n", "x = 0\nbar = 2\n[t]\ny = 1\n"},
		"only key renamed":     {"[a]\nb = 1\n", "[a]\nc = 1\n", "", "[a]\nc = 1\n"},
		"first table to value": {"[a]\nb = 1\n", "a = 2\n", "[t]\ny = 1\n", "a = 2\n[t]\ny = 1\n\n"},
		"quoted key with =":    {"\"a=b\" = 1\n", "\"a=b\" = 2\n", "", "\"a=b\" = 2\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := tomlRec(cfg, home)
			write(t, rec.Source, c.from)
			if c.dest != "" {
				write(t, rec.Destination, c.dest)
			}
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			write(t, rec.Source, c.to)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			if got := read(t, rec.Destination); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A table the file defines only through the dotted key dotcrate owns stays a
// table when that key goes, written in place as "<table> = {}": dotcrate did
// not create it, so uninstall and a fragment update keep it.
func TestTOMLMergeKeepsATableDefinedOnlyByAnOwnedDottedKey(t *testing.T) {
	for name, c := range map[string]struct{ dest, want string }{
		"root":           {"x.k = 0\nz = 1\n", "x = {}\nz = 1\n"},
		"under a table":  {"[t]\nx.k = 0\n", "[t]\nx = {}\n"},
		"codex-like tui": {"[tui]\nnotifications.enabled = false\ntheme = \"dark\"\n", "[tui]\nnotifications = {}\ntheme = \"dark\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := tomlRec(cfg, home)
			frag := "[x]\nk = 1\n"
			switch name {
			case "under a table":
				frag = "[t.x]\nk = 1\n"
			case "codex-like tui":
				frag = "[tui.notifications]\nenabled = true\n"
			}
			write(t, rec.Source, frag)
			write(t, rec.Destination, c.dest)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			if got := read(t, rec.Destination); got != c.want {
				t.Fatalf("after uninstall %q, want %q", got, c.want)
			}
		})
	}
	// a fragment update that drops the key keeps the table too
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "[x]\nk = 1\n")
	write(t, rec.Destination, "x.k = 0\nz = 1\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, "y = 1\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x = {}\ny = 1\nz = 1\n" && got != "x = {}\nz = 1\ny = 1\n" {
		t.Fatalf("after update %q", got)
	}
}

// After an uninstall left "x = {}", installing the fragment again writes
// the key in its place.
func TestTOMLMergeReinstallsIntoAnEmptyInlineTable(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "[x]\nk = 1\n")
	write(t, rec.Destination, "x = {}\nz = 1\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x.k = 1\nz = 1\n" {
		t.Fatalf("installed %q", got)
	}
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x = {}\nz = 1\n" {
		t.Fatalf("after uninstall %q", got)
	}
}

// Keys deeper below an empty inline table replace it too, all in its
// place, relative to its section, and uninstall leaves the empty table
// again.
func TestTOMLMergeDeepKeysReplaceAnEmptyInlineTable(t *testing.T) {
	// uninstalled is empty when uninstall gives back dest byte for byte
	for name, c := range map[string]struct{ frag, dest, installed, uninstalled string }{
		"two levels":     {"[x.a]\nb = 1\nc = 2\n", "x = {}\nz = 1\n", "x.a.b = 1\nx.a.c = 2\nz = 1\n", ""},
		"mixed depths":   {"[x]\nk = 1\n[x.a.c]\nd = 1\n", "x = {}\nz = 1\n", "x.a.c.d = 1\nx.k = 1\nz = 1\n", ""},
		"under a table":  {"[t.x.a]\nb = 1\n", "[t]\nx = {}\n[u]\nq = 1\n", "[t]\nx.a.b = 1\n[u]\nq = 1\n", ""},
		"dotted empty":   {"[x.y.a]\nb = 1\n", "x.y = {}\nz = 1\n", "x.y.a.b = 1\nz = 1\n", ""},
		"two empties":    {"[x.a]\nb = 1\n[y.c]\nd = 1\n", "x = {}\ny = {}\n", "x.a.b = 1\ny.c.d = 1\n", ""},
		"crlf, no final": {"[x.a]\nb = 1\n", "z = 1\r\nx = {}", "z = 1\r\nx.a.b = 1\r\n", "z = 1\r\nx = {}\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := tomlRec(cfg, home)
			write(t, rec.Source, c.frag)
			write(t, rec.Destination, c.dest)
			for range 2 { // install, uninstall, install again
				if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
					t.Fatal(err)
				}
				if got := read(t, rec.Destination); got != c.installed {
					t.Fatalf("installed %q, want %q", got, c.installed)
				}
				if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
					t.Fatal(err)
				}
				want := c.uninstalled
				if want == "" {
					want = c.dest
				}
				if got := read(t, rec.Destination); got != want {
					t.Fatalf("after uninstall %q, want %q", got, want)
				}
			}
		})
	}
}

// A fragment update that moves an owned key to another table under the
// same parent writes it where the old line was, so update after update
// and the final uninstall leave the file as it was.
func TestTOMLMergeFragmentUpdateMovesAKeyBetweenTables(t *testing.T) {
	for name, c := range map[string]struct {
		dest  string
		frags []string
		want  []string // the file after each fragment, then after uninstall
	}{
		"root": {"x = {}\nz = 1\n",
			[]string{"[x.a]\nb = 1\n", "[x.c]\nd = 1\n", "[x]\nk = 1\n", "[x.a]\nb = 1\n"},
			[]string{"x.a.b = 1\nz = 1\n", "x.c.d = 1\nz = 1\n", "x.k = 1\nz = 1\n", "x.a.b = 1\nz = 1\n", "x = {}\nz = 1\n"}},
		"under a table": {"[t]\nx.a.b = 0\nx.u = 2\n[v]\n",
			[]string{"[t.x.a]\nb = 1\n", "[t.x.c]\nd = 1\n"},
			[]string{"[t]\nx.a.b = 1\nx.u = 2\n[v]\n", "[t]\nx.c.d = 1\nx.a = {}\nx.u = 2\n[v]\n", "[t]\nx.a = {}\nx.u = 2\n[v]\n"}},
		"crlf": {"x = {}\r\nz = 1\r\n[t]\r\n",
			[]string{"[x.a]\nb = 1\n", "[x.c.e]\nd = 1\n"},
			[]string{"x.a.b = 1\r\nz = 1\r\n[t]\r\n", "x.c.e.d = 1\r\nz = 1\r\n[t]\r\n", "x = {}\r\nz = 1\r\n[t]\r\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := tomlRec(cfg, home)
			write(t, rec.Destination, c.dest)
			for i, frag := range c.frags {
				write(t, rec.Source, frag)
				if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
					t.Fatal(err)
				}
				if got := read(t, rec.Destination); got != c.want[i] {
					t.Fatalf("fragment %d: %q, want %q", i, got, c.want[i])
				}
			}
			if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			if got, want := read(t, rec.Destination), c.want[len(c.frags)]; got != want {
				t.Fatalf("after uninstall %q, want %q", got, want)
			}
		})
	}
}

// Every destination shape crossed with every fragment sequence: each
// step installs without error, the file decodes, the runtime's own keys
// keep their values, an identical second install writes the same bytes,
// and a second uninstall/reinstall cycle repeats the first byte for byte.
func TestTOMLMergePropertyAcrossShapesAndUpdates(t *testing.T) {
	dests := map[string]string{
		"missing":          "",
		"root keys":        "# top\nm = 1\nn = \"s\" # c\n",
		"headers":          "m = 1\n\n[t]\n# c\ny = 2\n\n[u]\nq = 3\n",
		"sub-headers":      "[x.c]\nm = 1\n\n[t.x.c]\nm = 2\n",
		"dotted root":      "x.a.b = 0\nz = 1\n[x.c]\nm = 1\n",
		"dotted section":   "[t]\nx.a.b = 0\nx.u = 2\n[t.x.c]\nm = 1\n",
		"empty inline":     "x = {}\nz = 1\n[t]\nx = {}\n",
		"crlf":             "m = 1\r\n[t]\r\ny = 2\r\n[x.c]\r\nm = 1\r\n",
		"no final newline": "m = 1\n[t]\ny = 2",
		"comments":         "# a\n[t] # hdr\n# inner\ny = 2 # trailing\n\n# end\n",
		"dotted table":     "[tui]\nnotifications.enabled = false\ntheme = \"dark\"\n",
	}
	seqs := map[string][3]string{
		"root keys":      {"a = 1\n", "a = 2\nb = 1\n", "b = 1\n"},
		"moves under x":  {"[x.a]\nb = 1\n", "[x.c.e]\nd = 1\n", "[x]\nk = 1\n"},
		"moves under t":  {"[t]\nk = 1\n", "[t.x.a]\nb = 1\n", "[t.x.c.e]\nd = 1\n"},
		"shape changes":  {"a = 1\n", "[a]\nb = 2\n", "a = \"v\"\n"},
		"runtime keys":   {"m = 5\n[t]\ny = 9\n", "[t]\ny = 9\n", "m = 5\n"},
		"new sub-tables": {"[tui.status]\nk = 1\n", "[tui.notifications]\nenabled = true\n", "[tui]\nk = 2\n"},
	}
	for dname, dest := range dests {
		for sname, frags := range seqs {
			t.Run(dname+"/"+sname, func(t *testing.T) {
				cfg, home := testEnv(t)
				rec := tomlRec(cfg, home)
				if dest != "" {
					write(t, rec.Destination, dest)
				}
				runtime, err := decodeTOML([]byte(dest))
				if err != nil {
					t.Fatal(err)
				}
				var frag []owned
				for _, f := range frags {
					doc, err := decodeTOML([]byte(f))
					if err != nil {
						t.Fatal(err)
					}
					if err := collectOwned(doc, nil, "", &frag); err != nil {
						t.Fatal(err)
					}
				}
				// the runtime's own keys: leaves no fragment path overlaps
				var mine [][]string
				var walk func(m map[string]any, prefix []string)
				walk = func(m map[string]any, prefix []string) {
					for k, v := range m {
						segs := append(slices.Clone(prefix), k)
						if sub, ok := v.(map[string]any); ok {
							walk(sub, segs)
						} else if !slices.ContainsFunc(frag, func(o owned) bool { return overlaps(o.segs, segs) }) {
							mine = append(mine, segs)
						}
					}
				}
				walk(runtime, nil)
				check := func(step string) string {
					t.Helper()
					got := read(t, rec.Destination)
					doc, err := decodeTOML([]byte(got))
					if err != nil {
						t.Fatalf("%s: file does not decode: %v\n%s", step, err, got)
					}
					for _, segs := range mine {
						want, _ := getPath(runtime, segs)
						if v, ok := getPath(doc, segs); !ok || !slices.Equal(canonical(v), canonical(want)) {
							t.Fatalf("%s: runtime key %s changed:\n%s", step, pointer(segs), got)
						}
					}
					return got
				}
				install := func(step string) {
					t.Helper()
					if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
						t.Fatalf("%s: %v\nfile:\n%s", step, err, read(t, rec.Destination))
					}
					first := check(step)
					if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
						t.Fatalf("%s again: %v", step, err)
					}
					if again := check(step + " again"); again != first {
						t.Fatalf("%s: a second identical install changed %q to %q", step, first, again)
					}
				}
				uninstall := func(step string) string {
					t.Helper()
					if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
						t.Fatalf("%s: %v\nfile:\n%s", step, err, read(t, rec.Destination))
					}
					return check(step)
				}
				for i, f := range frags {
					write(t, rec.Source, f)
					install("fragment v" + string(rune('1'+i)))
				}
				first := uninstall("uninstall")
				install("reinstall")
				if second := uninstall("second uninstall"); second != first {
					t.Fatalf("a second install/uninstall cycle changed %q to %q", first, second)
				}
			})
		}
	}
}

// A TOML destination the plan dropped that the editor can no longer
// reach (its owned table became an inline table) is left in place and
// reported INVALID, so the install goes on.
// matrix: leave
func TestTOMLUnplannedDestinationItCannotEditIsLeft(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "[tui]\nx = 1\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, "tui = { x = 1, y = 2 }\n")
	other := renderRec(cfg, home, "ok.md")
	write(t, other.Source, "v1")
	reports, err := ApplyInstall(cfg, home, []plan.Record{other})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || !strings.HasPrefix(reports[0], "INVALID "+rec.Destination+" left in place") {
		t.Fatalf("reports %v", reports)
	}
	if got := read(t, rec.Destination); got != "tui = { x = 1, y = 2 }\n" {
		t.Fatalf("destination changed: %q", got)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{other}); err != nil {
		t.Fatalf("a later install: %v", err)
	}
}

// nan and inf are TOML floats: they install and report status without a
// panic, and an edit to one reads DRIFTED.
func TestTOMLNonFiniteFloats(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "x = nan\ny = -inf\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "x = nan\ny = -inf\n" {
		t.Fatalf("installed %q", got)
	}
	write(t, rec.Destination, "x = inf\ny = -inf\n")
	got := codes(t, cfg, home, []plan.Record{rec})
	if !slices.Equal(got, []string{"DRIFTED|shared|" + rec.Destination + "#/x", "OK|shared|" + rec.Destination + "#/y"}) {
		t.Fatalf("status %v", got)
	}
}

// Values compare with their TOML type: a fragment that turns 1.0 into 1,
// or a string into a date, rewrites the value.
func TestTOMLTypeChangesAreWritten(t *testing.T) {
	cfg, home := testEnv(t)
	rec := tomlRec(cfg, home)
	write(t, rec.Source, "x = 1.0\nd = \"1979-05-27\"\n")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, "x = 1\nd = 1979-05-27\n")
	if got := codes(t, cfg, home, []plan.Record{rec}); !slices.Equal(got, []string{"DRIFTED|shared|" + rec.Destination + "#/d", "DRIFTED|shared|" + rec.Destination + "#/x"}) {
		t.Fatalf("status before reinstall %v", got)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "d = 1979-05-27\nx = 1\n" {
		t.Fatalf("after type change %q", got)
	}
}

// A table whose key looks like a type marker never equals a typed value.
func TestTOMLTypedComparisonHasNoCollisions(t *testing.T) {
	for _, pair := range [][2]any{
		{[]any{1.0}, []any{map[string]any{"$float": "1.0"}}},
		{1.0, int64(1)},
		{"toml:1.0", 1.0},
	} {
		if string(canonical(pair[0])) == string(canonical(pair[1])) {
			t.Fatalf("%#v and %#v compare equal", pair[0], pair[1])
		}
	}
}
