package core

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// A STALE verdict says what install then does: an unedited file goes, an
// edited one stays, and one the user removed needs nothing.
func TestStaleFileVerdictSaysWhatInstallDoes(t *testing.T) {
	cfg, home := testEnv(t)
	var records []plan.Record
	for _, name := range []string{"clean.md", "edited.md", "gone.md"} {
		r := renderRec(cfg, home, name)
		write(t, r.Source, name)
		records = append(records, r)
	}
	if _, err := ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	write(t, records[1].Destination, "my edit")
	if err := os.Remove(records[2].Destination); err != nil {
		t.Fatal(err)
	}

	vs, err := Status(cfg, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Action{}
	for _, v := range vs {
		if v.Code != StatusStale {
			t.Errorf("verdict %v, want STALE", v)
		}
		got[filepath.Base(v.Destination)] = v.Action
	}
	if len(got) != 3 || got["clean.md"] != ActionDelete || got["edited.md"] != ActionRelease || got["gone.md"] != ActionNone {
		t.Errorf("actions = %v", got)
	}

	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(records[0].Destination); !os.IsNotExist(err) {
		t.Error("the unedited file stayed")
	}
	if read(t, records[1].Destination) != "my edit" {
		t.Error("the edited file did not stay")
	}
}

// The same holds per key of a settings file, whether the plan still
// writes other keys there or no longer names the file.
func TestStaleKeyVerdictSaysWhatInstallDoes(t *testing.T) {
	for name, stillPlanned := range map[string]bool{"file still planned": true, "file dropped": false} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := mergeRec(cfg, home, "a.json")
			write(t, rec.Source, `{"keep": 1, "drop": "x", "edited": "y", "gone": 2}`)
			write(t, rec.Destination, `{"theme": "dark"}`)
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			write(t, rec.Destination, `{"theme": "dark", "keep": 1, "drop": "x", "edited": "local"}`)
			write(t, rec.Source, `{"keep": 1}`)
			var records []plan.Record
			if stillPlanned {
				records = append(records, rec)
			}
			vs, err := Status(cfg, home, records)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]Action{}
			for _, v := range vs {
				if v.Code == StatusStale {
					got[v.Key] = v.Action
				}
			}
			want := map[string]Action{"/drop": ActionDelete, "/edited": ActionRelease, "/gone": ActionNone}
			if !stillPlanned {
				want["/keep"] = ActionDelete
			}
			if !maps.Equal(got, want) {
				t.Errorf("actions = %v, want %v", got, want)
			}
		})
	}
}

// A settings file the plan dropped and that no longer parses is given up
// whole, so none of its keys reads as a removal.
func TestStaleKeysOfABrokenFileAreReleased(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, `{"a": 1`)
	vs, err := Status(cfg, home, nil)
	if err != nil || len(vs) != 1 || vs[0].Action != ActionRelease {
		t.Fatalf("status = %+v, %v", vs, err)
	}
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, rec.Destination) != `{"a": 1` {
		t.Error("install changed the broken file")
	}
}

// A stale key can make way for keys below it: the old value goes, so it
// must not read as one that is already gone.
func TestStaleKeyReplacedByKeysBelowItIsRemoved(t *testing.T) {
	cfg, home := testEnv(t)
	rec := mergeRec(cfg, home, "a.json")
	write(t, rec.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Source, `{"a": {"b": 2}}`)
	vs, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, v := range vs {
		if v.Code == StatusStale {
			seen = true
			if v.Key != "/a" || v.Action != ActionDelete {
				t.Errorf("stale verdict %+v, want /a deleted", v)
			}
		}
	}
	if !seen {
		t.Fatalf("no STALE verdict in %+v", vs)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	doc, err := decodeJSON([]byte(read(t, rec.Destination)))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(canonical(doc)); got != `{"a":{"b":2}}` {
		t.Errorf("installed %s", got)
	}
}
