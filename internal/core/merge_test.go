package core

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func init() {
	plan.RegisterPlanner("test-other", func(plan.Config, string) ([]plan.Record, error) { return nil, nil })
	RegisterRenderer("test-fragment", func(cfg plan.Config, _, _ string) ([]byte, error) {
		return os.ReadFile(filepath.Join(cfg.RepoRoot, "built.json"))
	})
}

// A merge record that names a renderer takes its fragment from it (ADR
// 0009), for install, status and uninstall alike.
func TestMergeFragmentFromARenderer(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "unused.json")
	rec.Source, rec.Renderer = cfg.RepoRoot, "test-fragment"
	write(t, filepath.Join(cfg.RepoRoot, "built.json"), `{"r": {"s": 1}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := codes(t, cfg, home, []plan.Record{rec}); !slices.Equal(got, []string{"OK|shared|" + rec.Destination + "#/r/s"}) {
		t.Fatalf("status = %v", got)
	}
	if vs, err := Status(cfg, home, []plan.Record{rec}); err != nil || !vs[0].Rendered {
		t.Fatalf("status = %+v, %v; want a rendered key", vs, err)
	}
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// dotcrate created /r, so the delete that empties it removes it too
	if got := read(t, rec.Destination); got != "{}\n" {
		t.Fatalf("after uninstall %q", got)
	}
}

func mergeRec(cfg plan.Config, home, fragment string) plan.Record {
	return plan.Record{
		Kind:        "merge",
		Owner:       "shared",
		Source:      filepath.Join(cfg.RepoRoot, "settings", fragment),
		Destination: filepath.Join(home, ".rt", "settings.json"),
		Argument:    "json",
	}
}

func decode(t *testing.T, path string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(read(t, path)), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc
}

func codes(t *testing.T, cfg plan.Config, home string, records []plan.Record) []string {
	t.Helper()
	vs, err := Status(cfg, home, records)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range vs {
		out = append(out, v.String())
	}
	return out
}

func TestMergeInstallTwiceIsByteIdentical(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"permissions": {"allow": ["Bash(a && b)"]}, "outputStyle": "Concise"}`)
	write(t, rec.Destination, `{"theme": "dark", "permissions": {"deny": ["x"]}}`)

	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	first := read(t, rec.Destination)
	if !strings.Contains(first, "a && b") {
		t.Fatalf("HTML-escaped output:\n%s", first)
	}
	doc := decode(t, rec.Destination)
	if doc["theme"] != "dark" || doc["outputStyle"] != "Concise" {
		t.Fatalf("merged doc = %v", doc)
	}
	perms := doc["permissions"].(map[string]any)
	if perms["deny"] == nil || perms["allow"] == nil {
		t.Fatalf("permissions = %v, want both allow and deny", perms)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != first {
		t.Fatalf("second install changed the file:\n%s\nvs\n%s", first, got)
	}
	if got := codes(t, cfg, home, []plan.Record{rec}); slices.ContainsFunc(got, func(s string) bool { return !strings.HasPrefix(s, "OK|") }) || len(got) != 2 {
		t.Fatalf("status = %v, want two OK verdicts", got)
	}
}

func TestMergeCreatesMissingFile(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": {"b": 1}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n" {
		t.Fatalf("created %q", got)
	}
}

// A settings key tells the user's edit from a changed fragment, as a file does.
func TestStatusTellsAnEditedKeyFromAChangedFragment(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"edited": 1, "moved": 1, "both": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, `{"edited": 1, "moved": 2, "both": 2, "first": 1}`)
	write(t, rec.Destination, `{"edited": 3, "moved": 1, "both": 3, "first": 3}`)
	vs, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]bool{}
	for _, v := range vs {
		if v.Code != StatusDrifted {
			t.Errorf("verdict = %+v, want DRIFTED", v)
		}
		got[v.Key] = [2]bool{v.Edited, v.Moved}
	}
	want := map[string][2]bool{"/edited": {true, false}, "/moved": {false, true}, "/both": {true, true}, "/first": {false, false}}
	if !maps.Equal(got, want) {
		t.Errorf("edited and moved = %v, want %v", got, want)
	}
}

// A key that is not there is new, or somebody took it out after an install.
func TestAKeyThatSomebodyTookOut(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"old": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, `{"old": 1, "new": 1}`)
	write(t, rec.Destination, `{}`)
	want := map[string]bool{"/old": true, "/new": false}
	vs, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if v.Code != StatusMissing || v.Removed != want[v.Key] || v.Rendered {
			t.Errorf("verdict = %+v, want MISSING, removed %v and not rendered", v, want[v.Key])
		}
	}
	changes, err := MergeChanges(cfg, home, []plan.Record{rec})
	if err != nil || len(changes) != 1 || len(changes[0].Changes) != 2 {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
	for _, c := range changes[0].Changes {
		if c.Op != ChangeAdd || c.Removed != want[c.Key] {
			t.Errorf("change = %+v, want an add and removed %v", c, want[c.Key])
		}
	}
}

func TestMergeUnrelatedKeySurvivesAndNeverShowsInStatus(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"outputStyle": "Concise", "env": {"A": "1"}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// the runtime writes theme between installs
	doc := decode(t, rec.Destination)
	doc["theme"] = "light"
	data, _ := json.Marshal(doc)
	write(t, rec.Destination, string(data))

	for _, s := range codes(t, cfg, home, []plan.Record{rec}) {
		if strings.Contains(s, "theme") || !strings.HasPrefix(s, "OK|") {
			t.Fatalf("status line %q", s)
		}
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// prune: the fragment drops env
	write(t, rec.Source, `{"outputStyle": "Concise"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// dotcrate created env, so dropping its only key removes it
	if doc := decode(t, rec.Destination); doc["theme"] != "light" || doc["env"] != nil {
		t.Fatalf("after prune: %v", doc)
	}
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	doc = decode(t, rec.Destination)
	if doc["theme"] != "light" || doc["outputStyle"] != nil {
		t.Fatalf("after uninstall: %v", doc)
	}
}

// matrix: leave
func TestMergePruneDeletesOnlyUnedited(t *testing.T) {
	for name, apply := range map[string]func(plan.Config, string, []plan.Record) ([]string, error){
		"install": ApplyInstall, "uninstall": ApplyUninstall,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := mergeRec(cfg, home, "a.json")
			write(t, rec.Source, `{"a": 1, "b": 2, "c": 3}`)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			doc := decode(t, rec.Destination)
			doc["b"] = 20 // edited locally
			data, _ := json.Marshal(doc)
			write(t, rec.Destination, string(data))

			write(t, rec.Source, `{"c": 3}`)
			reports, err := apply(cfg, home, []plan.Record{rec})
			if err != nil {
				t.Fatal(err)
			}
			doc = decode(t, rec.Destination)
			if _, ok := doc["a"]; ok {
				t.Fatalf("unedited dropped key a survived: %v", doc)
			}
			if doc["b"] != float64(20) {
				t.Fatalf("edited dropped key b = %v, want 20 left in place", doc["b"])
			}
			want := "DRIFTED " + rec.Destination + "#/b left in place"
			if !slices.ContainsFunc(reports, func(r string) bool { return strings.HasPrefix(r, want) }) {
				t.Fatalf("reports = %v, want %q", reports, want)
			}
			if len(backupsFor(t, home, rec.Destination)) == 0 {
				t.Fatal("prune deleted a key without backing up the file")
			}
			// the dropped key is no longer stated
			if got := codes(t, cfg, home, []plan.Record{rec}); len(got) != 1 {
				t.Fatalf("status = %v, want only /c", got)
			}
		})
	}
}

func TestMergeDriftedValueIsRestoredWithBackup(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"outputStyle": "Concise"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, `{"outputStyle": "Verbose"}`)
	want := "DRIFTED|shared|" + rec.Destination + "#/outputStyle"
	if got := codes(t, cfg, home, []plan.Record{rec}); !slices.Equal(got, []string{want}) {
		t.Fatalf("status = %v, want %v", got, want)
	}
	reports, err := ApplyInstall(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(reports, "OVERWROTE "+rec.Destination+"#/outputStyle") {
		t.Fatalf("reports = %v", reports)
	}
	if decode(t, rec.Destination)["outputStyle"] != "Concise" {
		t.Fatal("drifted value not restored")
	}
	if b := backupsFor(t, home, rec.Destination); len(b) != 1 || !strings.Contains(read(t, b[0]), "Verbose") {
		t.Fatalf("backups = %v", b)
	}
}

func TestMergeSourceChangeWritesWithoutBackup(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"outputStyle": "Concise"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, `{"outputStyle": "Explanatory"}`)
	reports, err := ApplyInstall(cfg, home, []plan.Record{rec})
	if err != nil || len(reports) != 0 {
		t.Fatalf("reports %v, err %v", reports, err)
	}
	if decode(t, rec.Destination)["outputStyle"] != "Explanatory" {
		t.Fatal("source change not written")
	}
	if b := backupsFor(t, home, rec.Destination); len(b) != 0 {
		t.Fatalf("source change backed up the file: %v", b)
	}
}

// matrix: block
func TestMergeRefusesBeforeAnyWrite(t *testing.T) {
	cases := map[string]func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record{
		"symlink": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			if runtime.GOOS == "windows" {
				t.Skip("symlinks need privileges on Windows")
			}
			target := filepath.Join(home, "elsewhere.json")
			write(t, target, `{}`)
			if err := os.MkdirAll(filepath.Dir(rec.Destination), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, rec.Destination); err != nil {
				t.Fatal(err)
			}
			return []plan.Record{rec}
		},
		"malformed": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			write(t, rec.Destination, `{"a": `)
			return []plan.Record{rec}
		},
		"non-object root": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			write(t, rec.Destination, `[1]`)
			return []plan.Record{rec}
		},
		"non-object parent": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			write(t, rec.Source, `{"permissions": {"allow": []}}`)
			write(t, rec.Destination, `{"permissions": "all"}`)
			return []plan.Record{rec}
		},
		"overlap": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			other := mergeRec(cfg, home, "b.json")
			other.Owner = "test-other"
			write(t, other.Source, `{"permissions": {"allow": ["x"]}}`)
			write(t, rec.Source, `{"permissions": {"allow": ["y"]}}`)
			write(t, rec.Destination, `{}`)
			return []plan.Record{rec, other}
		},
		"merge with render": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			r := renderRec(cfg, home, "x")
			r.Destination = rec.Destination
			write(t, r.Source, "x")
			write(t, rec.Destination, `{}`)
			return []plan.Record{rec, r}
		},
		"empty object in fragment": func(t *testing.T, cfg plan.Config, home string, rec plan.Record) []plan.Record {
			write(t, rec.Source, `{"a": {}}`)
			write(t, rec.Destination, `{}`)
			return []plan.Record{rec}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := mergeRec(cfg, home, "a.json")
			write(t, rec.Source, `{"outputStyle": "Concise"}`)
			skill := renderRec(cfg, home, "s.md")
			write(t, skill.Source, "s")
			records := append(setup(t, cfg, home, rec), skill)
			before, _ := os.ReadFile(rec.Destination)
			if _, err := ApplyInstall(cfg, home, records); err == nil {
				t.Fatal("install accepted the plan")
			}
			if _, err := os.Stat(skill.Destination); err == nil {
				t.Fatal("install wrote another record before refusing")
			}
			if after, _ := os.ReadFile(rec.Destination); string(after) != string(before) {
				t.Fatalf("destination changed: %q -> %q", before, after)
			}
			if name == "non-object parent" {
				return // uninstall deletes only stated paths: no parent check
			}
			if _, err := ApplyUninstall(cfg, home, records); err == nil {
				t.Fatal("uninstall accepted the plan")
			}
			if after, _ := os.ReadFile(rec.Destination); string(after) != string(before) {
				t.Fatalf("uninstall changed the destination: %q -> %q", before, after)
			}
		})
	}
}

// matrix: warn
func TestMergeStatusReportsInvalidAndGoesOn(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"outputStyle": "Concise"}`)
	write(t, rec.Destination, `not json`)
	skill := renderRec(cfg, home, "s.md")
	write(t, skill.Source, "s")
	got := codes(t, cfg, home, []plan.Record{rec, skill})
	if len(got) != 2 || !strings.HasPrefix(got[0], "INVALID|shared|"+rec.Destination+"|") || !strings.HasPrefix(got[1], "MISSING|") {
		t.Fatalf("status = %v", got)
	}
}

func TestMergeDisjointOwnersShareDestination(t *testing.T) {
	cfg, home := testEnv(t)
	a := mergeRec(cfg, home, "a.json")
	b := mergeRec(cfg, home, "b.json")
	b.Owner = "test-other"
	write(t, a.Source, `{"permissions": {"allow": ["x"]}, "ab": 1}`)
	write(t, b.Source, `{"permissions": {"deny": ["y"]}, "a": 2}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{a, b}); err != nil {
		t.Fatal(err)
	}
	doc := decode(t, a.Destination)
	if doc["ab"] != float64(1) || doc["a"] != float64(2) {
		t.Fatalf("doc = %v", doc)
	}
	// an owner the plan dropped does not keep its keys through uninstall
	if _, err := ApplyUninstall(cfg, home, []plan.Record{b}); err != nil {
		t.Fatal(err)
	}
	doc = decode(t, a.Destination)
	if doc["ab"] != nil || doc["a"] != nil {
		t.Fatalf("after uninstalling with only b planned: %v", doc)
	}
}

// matrix: leave
func TestMergeUninstallKeepsFileAndDriftedValues(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1, "b": 2}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, `{"a": 1, "b": 3}`)
	reports, err := ApplyUninstall(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "{\n  \"b\": 3\n}\n" {
		t.Fatalf("after uninstall %q", got)
	}
	if len(reports) != 1 || !strings.Contains(reports[0], "#/b") {
		t.Fatalf("reports = %v", reports)
	}
	// a second uninstall finds nothing stated and leaves the file
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rec.Destination); err != nil {
		t.Fatal("uninstall deleted the file")
	}
}

func TestMergeUnplannedDestinationIsPruned(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := codes(t, cfg, home, nil); !slices.Equal(got, []string{"STALE||" + rec.Destination + "#/a"}) {
		t.Fatalf("status = %v", got)
	}
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "{}\n" {
		t.Fatalf("after prune %q", got)
	}
}

// matrix: block
func TestMergeConflictWhenFileChangesDuringInstall(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"outputStyle": "Concise"}`)
	write(t, rec.Destination, `{"theme": "dark"}`)
	beforeMergeRename = func(dest string) { write(t, dest, `{"theme": "light"}`) }
	t.Cleanup(func() { beforeMergeRename = nil })
	_, err := ApplyInstall(cfg, home, []plan.Record{rec})
	if !errors.Is(err, ErrMergeConflict) {
		t.Fatalf("err = %v, want a merge conflict", err)
	}
	if got := read(t, rec.Destination); got != `{"theme": "light"}` {
		t.Fatalf("runtime write lost: %q", got)
	}
	if b := backupsFor(t, home, rec.Destination); len(b) != 0 {
		t.Fatalf("conflict kept a backup: %v", b)
	}
}

func TestMergeKeepsFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	write(t, rec.Destination, `{}`)
	if err := os.Chmod(rec.Destination, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(rec.Destination)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, err %v", fi.Mode().Perm(), err)
	}
}

func TestPointerEscaping(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a/b": {"c~d": 1}}`)
	write(t, rec.Destination, `{"a/b": {"c~d": 2}}`)
	want := "DRIFTED|shared|" + rec.Destination + "#/a~1b/c~0d"
	if got := codes(t, cfg, home, []plan.Record{rec}); !slices.Equal(got, []string{want}) {
		t.Fatalf("status = %v, want %v", got, want)
	}
}

// matrix: leave
func TestMergeUnplannedInvalidDestinationIsLeftNotBlocking(t *testing.T) {
	for name, apply := range map[string]func(plan.Config, string, []plan.Record) ([]string, error){
		"install": ApplyInstall, "uninstall": ApplyUninstall,
	} {
		t.Run(name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("symlinks need privileges on Windows")
			}
			cfg, home := testEnv(t)
			rec := mergeRec(cfg, home, "a.json")
			write(t, rec.Source, `{"a": 1}`)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			// the fragment is dropped and the file re-linked elsewhere
			target := filepath.Join(home, "elsewhere.json")
			if err := os.Rename(rec.Destination, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, rec.Destination); err != nil {
				t.Fatal(err)
			}
			skill := renderRec(cfg, home, "s.md")
			write(t, skill.Source, "s")
			reports, err := apply(cfg, home, []plan.Record{skill})
			if err != nil {
				t.Fatalf("%s blocked on an unplanned settings file: %v", name, err)
			}
			if len(reports) != 1 || !strings.HasPrefix(reports[0], "INVALID "+rec.Destination+" left in place") {
				t.Fatalf("reports = %v", reports)
			}
			if got := read(t, target); !strings.Contains(got, `"a": 1`) {
				t.Fatalf("link target changed: %q", got)
			}
			if got := codes(t, cfg, home, []plan.Record{skill}); name == "install" && (len(got) != 1 || !strings.HasPrefix(got[0], "OK|")) {
				t.Fatalf("status = %v", got)
			}
		})
	}
}

func TestMergeBackupsAndRestoreKeepTheFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	write(t, rec.Destination, `{"a": 2, "secret": "x"}`)
	if err := os.Chmod(rec.Destination, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	b := backupsFor(t, home, rec.Destination)
	if len(b) != 1 {
		t.Fatalf("backups = %v", b)
	}
	if fi, _ := os.Stat(b[0]); fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("backup mode %v exposes the settings file", fi.Mode().Perm())
	}
	if _, err := Restore(cfg.RepoRoot, home, rec.Destination, filepath.Base(b[0])); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(rec.Destination); fi.Mode().Perm() != 0o600 {
		t.Fatalf("restored mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestRestoreRefusesASymlinkedMergeDestination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	write(t, rec.Destination, `{"a": 2}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	gen := filepath.Base(backupsFor(t, home, rec.Destination)[0])
	target := filepath.Join(home, "elsewhere.json")
	if err := os.Rename(rec.Destination, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, rec.Destination); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(cfg.RepoRoot, home, rec.Destination, gen); err == nil {
		t.Fatal("restore replaced a symlink")
	}
	if fi, err := os.Lstat(rec.Destination); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link is gone")
	}
}

func TestMergePreviewOfAnUnplannedDestinationDropsOnlyOwnedKeys(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	write(t, rec.Destination, `{"theme": "dark"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	got, err := MergePreview(cfg, home, rec.Destination, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{\n  \"theme\": \"dark\"\n}\n" {
		t.Fatalf("preview %q", got)
	}
}

func TestMergeFragmentShapeChanges(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"scalar to object": {`{"a": "x"}`, `{"a": {"b": 1}}`, "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n"},
		"object to scalar": {`{"a": {"b": 1}}`, `{"a": "x"}`, "{\n  \"a\": \"x\"\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := mergeRec(cfg, home, "a.json")
			write(t, rec.Source, c.from)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			write(t, rec.Source, c.to)
			reports, err := ApplyInstall(cfg, home, []plan.Record{rec})
			if err != nil || len(reports) != 0 {
				t.Fatalf("reports %v, err %v", reports, err)
			}
			if got := read(t, rec.Destination); got != c.want {
				t.Fatalf("installed %q", got)
			}
			if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMergeEditedScalarParentStillRefuses(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": "x"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, `{"a": "edited"}`)
	write(t, rec.Source, `{"a": {"b": 1}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err == nil {
		t.Fatal("install replaced an edited value with an object")
	}
	// uninstall deletes only stated keys, so it needs no parent check
	reports, err := ApplyUninstall(cfg, home, []plan.Record{rec})
	if err != nil || len(reports) != 1 {
		t.Fatalf("uninstall reports %v, err %v", reports, err)
	}
}

func TestMergeUninstallDropsALeftoverWholeFileEntry(t *testing.T) {
	cfg, home := testEnv(t)
	r := renderRec(cfg, home, "x")
	r.Destination = filepath.Join(home, ".rt", "settings.json")
	write(t, r.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{r}); err != nil {
		t.Fatal(err)
	}
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := codes(t, cfg, home, nil); len(got) != 0 {
		t.Fatalf("state still names the file: %v", got)
	}
}

func TestMergeConflictWhenFileAppearsDuringInstall(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	beforeMergeRename = func(dest string) { write(t, dest, `{"theme": "x"}`) }
	t.Cleanup(func() { beforeMergeRename = nil })
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); !errors.Is(err, ErrMergeConflict) {
		t.Fatalf("err = %v", err)
	}
	if got := read(t, rec.Destination); got != `{"theme": "x"}` {
		t.Fatalf("runtime write lost: %q", got)
	}
}

func TestMergeEditedChildOfAPathTurningScalarIsReportedOverwritten(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": {"b": 1}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, `{"a": {"b": 2}}`)
	write(t, rec.Source, `{"a": 5}`)
	reports, err := ApplyInstall(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"OVERWROTE " + rec.Destination + "#/a"}
	if !slices.Equal(reports, want) {
		t.Fatalf("reports = %v, want %v", reports, want)
	}
	if b := backupsFor(t, home, rec.Destination); len(b) != 1 {
		t.Fatalf("backups = %v", b)
	}
}

func TestMergeBacksUpBeforeTheConflictReRead(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	write(t, rec.Destination, `{"a": 2}`)
	var atReRead int
	beforeMergeRename = func(dest string) { atReRead = len(backupsFor(t, home, dest)) }
	t.Cleanup(func() { beforeMergeRename = nil })
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if atReRead != 1 {
		t.Fatalf("%d backups at the re-read, want 1: the backup sits inside the race window", atReRead)
	}
}

// The gate read the file earlier; a runtime write since then must not
// slip a non-object parent past the merge's own read.
func TestMergeRewriteRechecksParents(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": {"b": 1}}`)
	write(t, rec.Destination, `{"a": "foreign"}`)
	want, err := groupPaths(cfg, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rewriteMerge(home, state{Entries: map[string]stateEntry{}}, rec.Destination, nil, want); err == nil {
		t.Fatal("merge replaced a non-object parent")
	}
	if got := read(t, rec.Destination); got != `{"a": "foreign"}` {
		t.Fatalf("destination changed: %q", got)
	}
}

func TestMergeConflictWhenDestinationTurnsIntoASymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	write(t, rec.Destination, `{"theme": "dark"}`)
	target := filepath.Join(home, "elsewhere.json")
	beforeMergeRename = func(dest string) {
		write(t, target, read(t, dest))
		if err := os.Remove(dest); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, dest); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeMergeRename = nil })
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); !errors.Is(err, ErrMergeConflict) {
		t.Fatalf("err = %v, want a merge conflict", err)
	}
	if fi, err := os.Lstat(rec.Destination); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
}

// A delete removes the parent objects dotcrate created that it leaves empty,
// up the tree; a parent the file held before, or one the runtime has put
// another key into, stays.
// matrix: proceed
func TestMergeRemovesOnlyTheEmptyParentsItCreated(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"mine": {"deep": {"x": 1}}, "theirs": {"y": 2}, "shared": {"z": 3}}`)
	write(t, rec.Destination, `{"theirs": {}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// the runtime adds a key beside dotcrate's under a parent dotcrate created
	doc := decode(t, rec.Destination)
	doc["shared"].(map[string]any)["runtime"] = true
	data, _ := json.Marshal(doc)
	write(t, rec.Destination, string(data))

	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	got := decode(t, rec.Destination)
	want := map[string]any{"theirs": map[string]any{}, "shared": map[string]any{"runtime": true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after uninstall %v, want %v", got, want)
	}
	if st, err := loadState(home); err != nil || len(st.Entries) != 0 {
		t.Fatalf("state after uninstall %v, %v", st.Entries, err)
	}
}

// The state records a created parent only while it holds an owned path,
// so prune removes a parent emptied by a fragment change, and the next
// write beneath it records it again.
func TestMergeCreatedParentsFollowTheFragment(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": {"b": {"c": 1}}, "k": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	st, _ := loadState(home)
	if got := st.Entries[rec.Destination].Created; !slices.Equal(got, []string{"/a", "/a/b"}) {
		t.Fatalf("created %v", got)
	}
	write(t, rec.Source, `{"k": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "{\n  \"k\": 1\n}\n" {
		t.Fatalf("after prune %q", got)
	}
	st, _ = loadState(home)
	if got := st.Entries[rec.Destination].Created; len(got) != 0 {
		t.Fatalf("created after prune %v", got)
	}
}
