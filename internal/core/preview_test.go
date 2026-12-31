package core

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// MergeChanges names each owned path install would add, change, remove
// or leave, and marks a change that overwrites a value dotcrate did not write.
func TestMergeChangesPerOwnedPath(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"keep": 1, "bump": 1, "drop": "x", "edited": "y"}`)
	write(t, rec.Destination, `{"theme": "dark"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// the user edits one owned value; the fragment then moves on
	write(t, rec.Destination, `{"theme": "dark", "keep": 1, "bump": 1, "drop": "x", "edited": "local"}`)
	write(t, rec.Source, `{"keep": 1, "bump": 2, "new": true, "local": 3}`)
	write(t, rec.Destination, `{"theme": "dark", "keep": 1, "bump": 1, "drop": "x", "edited": "local", "local": 9}`)

	got, err := MergeChanges(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	want := []DestChanges{{Destination: rec.Destination, Planned: true, Changes: []KeyChange{
		{Key: "/bump", Op: ChangeSet, Old: "1", New: "2"},
		{Key: "/drop", Op: ChangeRemove, Old: `"x"`},
		{Key: "/edited", Op: ChangeLeave, Old: `"local"`},
		{Key: "/local", Op: ChangeSet, Old: "9", New: "3", LocalEdit: true, Foreign: true},
		{Key: "/new", Op: ChangeAdd, New: "true"},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes\n got %+v\nwant %+v", got, want)
	}
	if read(t, rec.Destination) != `{"theme": "dark", "keep": 1, "bump": 1, "drop": "x", "edited": "local", "local": 9}` {
		t.Fatal("MergeChanges wrote the destination")
	}
}

// A destination the plan dropped previews as pruning only; one install
// would not change is left out, and one that cannot be merged carries
// the reason instead of failing the preview.
func TestMergeChangesUnplannedUnchangedAndInvalid(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got, err := MergeChanges(cfg, home, []plan.Record{rec}); err != nil || len(got) != 0 {
		t.Fatalf("unchanged: %+v, %v", got, err)
	}
	got, err := MergeChanges(cfg, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []DestChanges{{Destination: rec.Destination, Changes: []KeyChange{{Key: "/a", Op: ChangeRemove, Old: "1"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unplanned\n got %+v\nwant %+v", got, want)
	}
	write(t, rec.Destination, `{not json`)
	got, err = MergeChanges(cfg, home, []plan.Record{rec})
	if err != nil || len(got) != 1 || got[0].Err == nil || !got[0].Planned {
		t.Fatalf("invalid: %+v, %v", got, err)
	}
}

// A merge destination a render record now places whole is not pruned,
// so it is no unplanned destination either: install replaces the file.
func TestMergeChangesSkipsADestinationARenderNowPlaces(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	whole := renderRec(cfg, home, "whole.json")
	whole.Destination = rec.Destination
	write(t, whole.Source, `{"z": 3}`)
	got, err := MergeChanges(cfg, home, []plan.Record{whole})
	if err != nil || len(got) != 0 {
		t.Fatalf("changes %+v, err %v; want none", got, err)
	}
}

// A table that turns into an array reads as a change, not as an
// overwritten local edit, since prune took dotcrate's own keys from it first.
// A parent dotcrate created that install empties shows as removed, and the
// preview's bytes are what install then writes.
func TestMergeChangesShapeChangeAndRemovedParents(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": {"x": 1}, "env": {"FOO": "1"}}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, `{"a": [1], "keep": true}`)
	got, err := MergeChanges(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	want := []DestChanges{{Destination: rec.Destination, Planned: true, Changes: []KeyChange{
		{Key: "/a", Op: ChangeSet, Old: `{"x":1}`, New: "[1]", NewItems: []string{"1"}, Fields: []string{"x"}},
		{Key: "/a/x", Op: ChangeRemove, Old: "1"},
		{Key: "/env", Op: ChangeParent, Old: `{"FOO":"1"}`, Fields: []string{"FOO"}},
		{Key: "/env/FOO", Op: ChangeRemove, Old: `"1"`},
		{Key: "/keep", Op: ChangeAdd, New: "true"},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes\n got %+v\nwant %+v", got, want)
	}
	preview, err := MergePreview(cfg, home, rec.Destination, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != string(preview) {
		t.Fatalf("install wrote %q, preview said %q", got, preview)
	}
}

// Prune of a destination the plan dropped removes the parents dotcrate
// created there too.
func TestMergeUnplannedPruneRemovesCreatedParents(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"env": {"FOO": "1"}}`)
	write(t, rec.Destination, `{"theme": "dark"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "{\n  \"theme\": \"dark\"\n}\n" {
		t.Fatalf("after prune %q", got)
	}
}

// A dropped destination the user deleted leaves only a stale ownership
// entry, which install drops without writing, so the preview shows no
// change and no error for it.
func TestMergeChangesDeletedUnplannedDestination(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rec.Destination); err != nil {
		t.Fatal(err)
	}
	if got, err := MergeChanges(cfg, home, nil); err != nil || len(got) != 0 {
		t.Fatalf("changes %+v, err %v; want none", got, err)
	}
}

// An interface that shows a list says which entries go and come, and must
// know what keys are inside, in JSON and in TOML.
func TestKeyChangesTellWhatIsInAValue(t *testing.T) {
	for format, c := range map[string]struct{ dest, there, planned, item string }{
		FormatJSON: {"settings.json", `{"servers": [{"name": "mine"}]}`, `{"servers": [{"name": "x", "auth": {"token": "t"}}]}`, `{"auth":{"token":"t"},"name":"x"}`},
		FormatTOML: {"config.toml", "servers = [{name = \"mine\"}]\n", "servers = [{name = \"x\", auth = {token = \"t\"}}]\n", `{ auth = { token = "t" }, name = "x" }`},
	} {
		cfg, home := testEnv(t)
		rec := mergeRec(cfg, home, c.dest)
		rec.Destination, rec.Argument = filepath.Join(home, ".rt", c.dest), format
		write(t, rec.Source, c.planned)
		write(t, rec.Destination, c.there)
		got, err := MergeChanges(cfg, home, []plan.Record{rec})
		if err != nil || len(got) != 1 || len(got[0].Changes) != 1 {
			t.Fatalf("%s: %+v, %v", format, got, err)
		}
		k := got[0].Changes[0]
		if !slices.Equal(k.Fields, []string{"auth", "name", "token"}) || !slices.Equal(k.NewItems, []string{c.item}) || len(k.OldItems) != 1 {
			t.Errorf("%s: fields %v, items %v and %v", format, k.Fields, k.OldItems, k.NewItems)
		}
		// a forecast is for more eyes, so it has no value at all
		all, err := Forecast(cfg, home, []plan.Record{rec})
		if err != nil || len(all) != 1 || len(all[0].Keys) != 1 {
			t.Fatalf("%s: %+v, %v", format, all, err)
		}
		if k := all[0].Keys[0]; k.Old+k.New != "" || k.OldItems != nil || k.NewItems != nil {
			t.Errorf("%s: the forecast has values: %+v", format, k)
		}
	}
}
