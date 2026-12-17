package app

import (
	"reflect"
	"testing"

	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/vet"
)

// The entries of one source can have different pins: a component shows
// the pin of the entry that provides it, not of its neighbours.
func TestPinsOfTheProvidingEntry(t *testing.T) {
	s := &Session{
		sources: []manifest.Source{
			{ContentPath: "src/skills/foo"}, {ContentPath: "src/skills/foobar"}, {ContentPath: "whole"},
			{ContentPath: "parts/skills/x/a"}, {ContentPath: "parts/skills/x/b"}, {ContentPath: "new"},
		},
		pins: map[string]string{
			"upstream/src/skills/foo": "a1", "upstream/src/skills/foobar": "b2", "upstream/whole": "c3",
			"upstream/parts/skills/x/a": "d4", "upstream/parts/skills/x/b": "e5",
		},
	}
	for _, c := range []struct {
		source, rel string
		want        []string
	}{
		{"src", "skills/foo", []string{"a1"}},
		{"src", "skills/foobar", []string{"b2"}},
		{"whole", "agents/x.md", []string{"c3"}},
		{"parts", "skills/x", []string{"d4", "e5"}},
		{"new", "skills/y", nil},
		{"", "", nil},
	} {
		if got := s.pinsOf(vet.Item{Source: c.source, Rel: c.rel}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("pins of %s/%s = %v, want %v", c.source, c.rel, got, c.want)
		}
	}
}
