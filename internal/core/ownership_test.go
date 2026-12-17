package core

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestOwnedReadsTheInstallState(t *testing.T) {
	home := t.TempDir()
	at := func(name string) string { return filepath.Join(home, ".rt", name) }
	st := state{Entries: map[string]stateEntry{
		at("whole.md"):   {Hash: hashOf([]byte("x"))},
		at("seeded.md"):  {Hash: hashOf([]byte("x")), Seeded: true},
		at("set.json"):   {Keys: map[string]keyState{"/a/b": {Owner: "rt", Hash: hashOf([]byte("1"))}, "/gone/x": {Owner: "rt", Hash: "h"}}},
		at("whole.json"): {Hash: hashOf([]byte(`{"k":1}`))},
	}}
	if err := saveState(home, st); err != nil {
		t.Fatal(err)
	}
	o, err := ReadOwned(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, data string
		want       Ownership
	}{
		{"whole.md", "x", OwnershipManaged},
		{"whole.md", "y", OwnershipUncertain},
		{"seeded.md", "x", OwnershipUnmanaged},
		{"set.json", "x", OwnershipUncertain},
		{"other.md", "x", OwnershipUnmanaged},
	} {
		if got, _ := o.File(at(c.name), hashOf([]byte(c.data))); got != c.want {
			t.Errorf("File(%s, %s) = %s, want %s", c.name, c.data, got, c.want)
		}
	}
	// .r is a prefix of .rt as text, not as a directory
	if got := o.Placed(filepath.Join(home, ".r")); len(got) != 0 {
		t.Errorf("Placed(.r) = %v", got)
	}
	if got := o.Placed(filepath.Join(home, ".rt")); !slices.Equal(got, []string{at("set.json"), at("whole.json"), at("whole.md")}) {
		t.Errorf("Placed(.rt) = %v", got)
	}
	for _, c := range []struct {
		name, data string
		want       []KeyOwner
		gone       []string
	}{
		{"set.json", `{"a": {"b": 1, "c": {"d": 1}}, "gone": {}, "z": 1}`, []KeyOwner{
			{"/a/b", "rt", OwnershipManaged}, {"/a/c", "", OwnershipUnmanaged},
			{"/gone", "", OwnershipUncertain}, {"/z", "", OwnershipUnmanaged},
		}, []string{"/gone/x"}},
		{"set.json", `{"a": 5}`, []KeyOwner{{"/a", "", OwnershipUncertain}}, []string{"/a/b", "/gone/x"}},
		{"whole.json", `{"k":1}`, []KeyOwner{{"/k", "", OwnershipManaged}}, nil},
		{"whole.json", `{"k":2}`, []KeyOwner{{"/k", "", OwnershipUncertain}}, nil},
	} {
		got, gone, err := o.Keys(at(c.name), []byte(c.data), FormatJSON)
		if err != nil || !slices.Equal(got, c.want) || !slices.Equal(gone, c.gone) {
			t.Errorf("Keys(%s, %s) = %v, %v, %v; want %v, %v", c.name, c.data, got, gone, err, c.want, c.gone)
		}
	}
	if _, _, err := o.Keys(at("set.json"), []byte("{"), FormatJSON); err == nil {
		t.Error("Keys accepts a document that does not parse")
	}
}
