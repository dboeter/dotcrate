package manifest

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestPresetsExpandToTheirList pins the decision table of ADR 0022: a
// reference loads as the list it names, plus the name.
func TestPresetsExpandToTheirList(t *testing.T) {
	for _, tc := range []struct{ name, list string }{
		{"literal list in order", "[b, a]"},
		{"a name twice", "[a, a]"},
		{"empty", "[]"},
		{"all", "all"},
		{"all minus names", "{all: true, exclude: [a, b]}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			explicit := mustParse(t, "runtimes:\n  claude:\n    skills: "+tc.list+"\n").Runtimes["claude"].Skills
			in := mustParse(t, "presets:\n  shared: "+tc.list+"\nruntimes:\n  claude:\n    skills: preset:shared\n  codex:\n    skills: preset:shared\n")
			for _, rt := range []string{"claude", "codex"} {
				got := in.Runtimes[rt].Skills
				if got.Preset != "shared" {
					t.Fatalf("%s lost the reference: %+v", rt, got)
				}
				got.Preset = ""
				if !reflect.DeepEqual(got, explicit) {
					t.Fatalf("%s = %+v, want the explicit list %+v", rt, got, explicit)
				}
			}
		})
	}
}

func TestPresetRefusals(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"missing preset", "presets: {lean: [a], wide: all}\nruntimes: {codex: {skills: preset:typo}}\n", `runtime codex: skills: no preset "typo" under presets: (defined: lean, wide)`},
		{"no presets at all", "runtimes: {codex: {skills: preset:typo}}\n", "(defined: none)"},
		{"null presets key", "presets:\nruntimes: {codex: {skills: preset:typo}}\n", "(defined: none)"},
		{"reference without a name", "runtimes: {codex: {skills: 'preset:'}}\n", "names no preset"},
		{"space after the colon", "presets: {lean: [a]}\nruntimes:\n  codex:\n    skills:\n      preset: lean\n", "a preset stands alone"},
		{"exclude beside a reference", "presets: {lean: [a]}\nruntimes: {codex: {skills: {preset: lean, exclude: [a]}}}\n", "a preset stands alone"},
		{"agent definitions", "presets: {lean: [a]}\nruntimes: {codex: {agents: preset:lean}}\n", "agents: a preset holds skills only"},
		{"hooks", "presets: {lean: [a]}\nruntimes: {codex: {hooks: preset:lean}}\n", "hooks: a preset holds skills only"},
		{"preset of a preset", "presets: {lean: [a], other: preset:lean}\n", `preset "other" refers to another preset`},
		{"preset inside a preset's list", "presets: {lean: [a], other: [preset:lean, b]}\n", `preset "other" refers to another preset`},
		{"preset without a value", "presets:\n  lean:\n", `preset "lean" has no list`},
		{"preset defined twice", "presets:\n  lean: [a]\n  lean: [b]\n", "already defined"},
		{"name with a space", "presets: {my preset: [a]}\n", "not a plain name"},
		{"bad list form", "presets: {lean: {all: false}}\n", "all: true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseInstall([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
	// an empty presets: key with no reference is no error
	if in := mustParse(t, "presets:\nruntimes: {codex: {skills: all}}\n"); len(in.Presets) != 0 {
		t.Fatalf("presets = %v", in.Presets)
	}
}

const presetManifest = `# header
presets:
  # what every terminal runtime gets
  everyday:
    all: true
    exclude:
      - draft # not ready
      - old # replaced by new
  lean: # small set
    - tdd # tests first
    - review
runtimes:
  claude:
    skills: preset:everyday # shared
    agents: all
  codex:
    skills: preset:everyday
  pi:
    skills: preset:lean
overrides:
`

func TestSaveInstallKeepsPresets(t *testing.T) {
	for _, tc := range []struct {
		name     string
		edit     func(*Install)
		old, new string // the one change to presetManifest
	}{
		{"unchanged", func(*Install) {}, "", ""},
		{"an edit of another list", func(in *Install) {
			r := in.Runtimes["claude"]
			r.Agents = IncludeList{Names: []string{"reviewer"}}
			in.Runtimes["claude"] = r
		}, "agents: all", "agents: [reviewer]"},
		{"an override", func(in *Install) { in.Overrides = map[string]string{"src/x": "y"} }, "overrides:\n", "overrides:\n  src/x: y\n"},
		{"a name leaves an exclude", func(in *Install) {
			in.SetPreset("everyday", IncludeList{All: true, Exclude: []string{"old"}})
		}, "      - draft # not ready\n", ""},
		{"a name joins an exclude", func(in *Install) {
			in.SetPreset("everyday", IncludeList{All: true, Exclude: []string{"draft", "old", "extra"}})
		}, "by new\n", "by new\n      - extra\n"},
		{"the exclude empties", func(in *Install) { in.SetPreset("everyday", IncludeList{All: true}) },
			"  everyday:\n    all: true\n    exclude:\n      - draft # not ready\n      - old # replaced by new\n", "  everyday: all\n"},
		{"a name joins a list", func(in *Install) {
			in.SetPreset("lean", IncludeList{Names: []string{"tdd", "plan", "review"}})
		}, "    - review\n", "    - plan\n    - review\n"},
		{"one runtime gets its own list", func(in *Install) {
			r := in.Runtimes["codex"]
			r.Skills.Preset = ""
			in.Runtimes["codex"] = r
		}, "  codex:\n    skills: preset:everyday\n", "  codex:\n    skills:\n      all: true\n      exclude: [draft, old]\n"},
		{"another runtime takes a preset", func(in *Install) {
			if err := in.UsePreset("claude", "lean"); err != nil {
				panic(err)
			}
		}, "preset:everyday # shared", "preset:lean # shared"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := mustParse(t, presetManifest)
			tc.edit(&draft)
			got, err := SaveInstall([]byte(presetManifest), draft)
			if err != nil {
				t.Fatal(err)
			}
			want := presetManifest
			if tc.old != "" {
				want = strings.Replace(presetManifest, tc.old, tc.new, 1)
			}
			if string(got) != want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
			if back := mustParse(t, string(got)); !installEqual(back, draft) {
				t.Fatalf("reads back as %+v, want %+v", back, draft)
			}
		})
	}
}

func TestSetPresetReachesEveryRuntimeThatRefersToIt(t *testing.T) {
	in := mustParse(t, presetManifest)
	in.SetPreset("everyday", IncludeList{Names: []string{"tdd"}})
	for _, rt := range []string{"claude", "codex"} {
		if got := in.Runtimes[rt].Skills; !reflect.DeepEqual(got, IncludeList{Names: []string{"tdd"}, Preset: "everyday"}) {
			t.Fatalf("%s = %+v", rt, got)
		}
	}
	if got := in.Runtimes["pi"].Skills.Names; !reflect.DeepEqual(got, []string{"tdd", "review"}) {
		t.Fatalf("pi = %v, want its own preset unchanged", got)
	}
}

// A caller that edits a referring runtime's list directly has a bug:
// writing the reference would drop the edit without a word.
func TestSaveInstallRefusesAListThatLeftItsPreset(t *testing.T) {
	draft := mustParse(t, presetManifest)
	r := draft.Runtimes["codex"]
	r.Skills.Exclude = nil
	draft.Runtimes["codex"] = r
	if _, err := SaveInstall([]byte(presetManifest), draft); !errors.Is(err, errDiverged) {
		t.Fatalf("err = %v, want errDiverged", err)
	}
}

// A comment belongs to the name it stands beside: it follows a rename,
// and it goes with a name that leaves, also when another name arrives in
// the same save.
func TestPresetCommentsStayWithTheirName(t *testing.T) {
	for _, tc := range []struct {
		name       string
		old, draft string   // overrides
		after      []string // the preset's names after the edit
		want       string
	}{
		{"one leaves, one arrives", "", "", []string{"beta", "gamma"}, "- beta # about beta\n- gamma\n"},
		{"reordered", "", "", []string{"beta", "alpha"}, "- beta # about beta\n- alpha # about alpha\n"},
		{"renamed", "", "own/alpha: zed", []string{"zed", "beta"}, "- zed # about alpha\n- beta # about beta\n"},
		{"renamed while another leaves and one arrives", "", "own/alpha: zed", []string{"gamma", "zed"}, "- gamma\n- zed # about alpha\n"},
		{"names swapped", "", "own/alpha: beta, own/beta: alpha", []string{"beta", "alpha"}, "- beta # about alpha\n- alpha # about beta\n"},
		{"rename of a name two components share", "", "src/alpha: zed", []string{"alpha"}, "- alpha # about alpha\n"},
		{"override removed", "src/a: alpha", "", []string{"a", "beta"}, "- a # about alpha\n- beta # about beta\n"},
	} {
		for _, form := range []string{"list", "exclude"} {
			if form == "exclude" && slices.Equal(slices.Sorted(slices.Values(tc.after)), []string{"alpha", "beta"}) {
				continue // the same set of names: nothing to write
			}
			t.Run(tc.name+" in "+form, func(t *testing.T) {
				head, pad := "presets:\n  p:\n", "    "
				if form == "exclude" {
					head, pad = "presets:\n  p:\n    all: true\n    exclude:\n", "      "
				}
				orig := head + pad + "- alpha # about alpha\n" + pad + "- beta # about beta\noverrides: {" + tc.old + "}\n"
				draft := mustParse(t, orig)
				draft.Overrides = mustParse(t, "overrides: {"+tc.draft+"}\n").Overrides
				l := IncludeList{Names: tc.after}
				if form == "exclude" {
					l = IncludeList{All: true, Exclude: tc.after}
				}
				draft.SetPreset("p", l)
				got, err := SaveInstall([]byte(orig), draft)
				if err != nil {
					t.Fatal(err)
				}
				want := head + pad + strings.ReplaceAll(strings.TrimSuffix(tc.want, "\n"), "\n", "\n"+pad) + "\noverrides:"
				if !strings.HasPrefix(string(got), want) {
					t.Fatalf("got:\n%s\nwant it to start:\n%s", got, want)
				}
			})
		}
	}
}

// A preset that a YAML merge key brings in keeps its edits, and the
// other users of the merged mapping keep theirs.
func TestSaveInstallWritesAMergedPreset(t *testing.T) {
	const tail = "runtimes:\n  claude:\n    skills: preset:lean\n  codex:\n    skills: preset:wide\n"
	for _, tc := range []struct{ name, orig string }{
		{"one mapping merged", "common: &c\n  lean: [tdd, review]\n  wide: all\npresets:\n  <<: *c\n  own: [x]\n" + tail},
		{"a sequence merged", "a: &a {lean: [tdd, review]}\nb: &b {wide: all}\npresets:\n  <<: [*a, *b]\n" + tail},
		{"presets merged at the top", "common: &c\n  presets:\n    lean: [tdd, review]\n    wide: all\n<<: *c\n" + tail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for edit, names := range map[string][]string{"toggle": {"tdd"}, "rename": {"src-tdd", "review"}} {
				draft := mustParse(t, tc.orig)
				draft.SetPreset("lean", IncludeList{Names: names})
				if edit == "rename" {
					draft.Overrides = map[string]string{"src/tdd": "src-tdd"}
				}
				got, err := SaveInstall([]byte(tc.orig), draft)
				if err != nil {
					t.Fatalf("%s: %v", edit, err)
				}
				if back := mustParse(t, string(got)); !installEqual(back, draft) {
					t.Fatalf("%s reads back as %+v, want %+v\n%s", edit, back, draft, got)
				}
				// a second edit of the saved file holds too
				draft = mustParse(t, string(got))
				draft.SetPreset("wide", IncludeList{All: true, Exclude: []string{"tdd"}})
				if _, err := SaveInstall(got, draft); err != nil {
					t.Fatalf("second edit after %s: %v", edit, err)
				}
			}
		})
	}
}

// What the writers cannot keep they refuse: here a runtime's settings
// that only a merge key holds.
func TestSaveInstallRefusesAnEditThatWouldLoseAMergedKey(t *testing.T) {
	orig := "common: &c\n  claude: {skills: all, settings: settings/claude.json}\nruntimes:\n  <<: *c\n"
	draft := mustParse(t, orig)
	r := draft.Runtimes["claude"]
	r.Skills = IncludeList{Names: []string{"a"}}
	draft.Runtimes["claude"] = r
	if out, err := SaveInstall([]byte(orig), draft); err == nil || !strings.Contains(err.Error(), "merge key") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}
