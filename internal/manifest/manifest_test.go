package manifest

import (
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func parse(t *testing.T, list string) (IncludeList, error) {
	t.Helper()
	var rt Runtime
	err := yaml.Unmarshal([]byte("skills: "+list+"\n"), &rt)
	return rt.Skills, err
}

func TestIncludeListForms(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want IncludeList
	}{
		{"all", IncludeList{All: true}},
		{"[a, b]", IncludeList{Names: []string{"a", "b"}}},
		{"[]", IncludeList{Names: []string{}}},
		{"{all: true, exclude: [a, b]}", IncludeList{All: true, Exclude: []string{"a", "b"}}},
		{"{all: true}", IncludeList{All: true}},
		{"{all: true, exclude: []}", IncludeList{All: true, Exclude: []string{}}},
	} {
		got, err := parse(t, tc.yaml)
		if err != nil {
			t.Errorf("%s: %v", tc.yaml, err)
			continue
		}
		if got.All != tc.want.All || !slices.Equal(got.Names, tc.want.Names) || !slices.Equal(got.Exclude, tc.want.Exclude) {
			t.Errorf("%s: got %+v, want %+v", tc.yaml, got, tc.want)
		}
	}
}

func TestIncludeListRejects(t *testing.T) {
	for yml, wantErr := range map[string]string{
		"none":                            `must be "all"`,
		"{all: false, exclude: [a]}":      `all: true`,
		"{exclude: [a]}":                  `all: true`,
		"{all: true, exclude: [a], x: 1}": `unknown key "x"`,
		"{all: true, exclude: a}":         "cannot unmarshal",
	} {
		if _, err := parse(t, yml); err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("%s: want error containing %q, got %v", yml, wantErr, err)
		}
	}
}

func TestSelected(t *testing.T) {
	for l, want := range map[*IncludeList]bool{
		{}:                       false,
		{Names: []string{}}:      false,
		{All: true}:              true,
		{Names: []string{"a"}}:   true,
		{Exclude: []string{"a"}}: true,
	} {
		if got := l.Selected(); got != want {
			t.Errorf("%+v.Selected() = %v, want %v", *l, got, want)
		}
	}
}

func TestAbsentAgentsKeySelectsNothing(t *testing.T) {
	var in Install
	if err := yaml.Unmarshal([]byte("runtimes:\n  claude:\n    skills: all\n"), &in); err != nil {
		t.Fatal(err)
	}
	if in.Runtimes["claude"].Agents.Selected() {
		t.Fatal("absent agents key selects agent definitions")
	}
}
