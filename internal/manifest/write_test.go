package manifest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const installHeader = `# install.yml — header comment survives
overrides:
  src-b/pdf: pdf-b # inline rationale
  src-a/tdd: tdd-a
runtimes:
  codex: # codex note
    skills: [zeta, alpha]
  claude:
    skills: all
    agents: all
`

func mustParse(t *testing.T, s string) Install {
	t.Helper()
	in, err := ParseInstall([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestSaveInstall(t *testing.T) {
	for _, tc := range []struct {
		name  string
		orig  string
		edit  func(*Install)
		want  string
		wantS []string // substrings, when the full text is not the point
	}{
		{
			name: "unchanged draft is byte-identical",
			orig: installHeader + "\n\n# trailing\n",
			edit: func(*Install) {},
			want: installHeader + "\n\n# trailing\n",
		},
		{
			name: "first exclude turns scalar all into the mapping form",
			orig: installHeader,
			edit: func(in *Install) {
				rt := in.Runtimes["claude"]
				rt.Skills.Exclude = []string{"zz", "aa"}
				in.Runtimes["claude"] = rt
			},
			want: `# install.yml — header comment survives
overrides:
  src-b/pdf: pdf-b # inline rationale
  src-a/tdd: tdd-a
runtimes:
  codex: # codex note
    skills: [zeta, alpha]
  claude:
    skills:
      all: true
      exclude: [aa, zz]
    agents: all
`,
		},
		{
			name: "emptied exclude is written as scalar all",
			orig: "runtimes:\n  claude:\n    skills:\n      all: true\n      exclude: [aa]\n",
			edit: func(in *Install) {
				rt := in.Runtimes["claude"]
				rt.Skills.Exclude = nil
				in.Runtimes["claude"] = rt
			},
			want: "runtimes:\n  claude:\n    skills: all\n",
		},
		{
			name: "edited literal list keeps draft order; untouched one keeps its own",
			orig: installHeader,
			edit: func(in *Install) {
				rt := in.Runtimes["codex"]
				rt.Skills.Names = []string{"zeta", "alpha", "mid"}
				in.Runtimes["codex"] = rt
			},
			wantS: []string{"  codex: # codex note\n    skills: [zeta, alpha, mid]\n  claude:\n"},
		},
		{
			name: "list unselected is dropped; empty literal list is kept",
			orig: installHeader,
			edit: func(in *Install) {
				rt := in.Runtimes["claude"]
				rt.Agents = IncludeList{}
				rt.Skills = IncludeList{Names: []string{}}
				in.Runtimes["claude"] = rt
			},
			wantS: []string{"  claude:\n    skills: []\n"},
		},
		{
			name:  "removed override is deleted, others keep comments and order",
			orig:  installHeader,
			edit:  func(in *Install) { delete(in.Overrides, "src-a/tdd") },
			wantS: []string{"overrides:\n  src-b/pdf: pdf-b # inline rationale\nruntimes:\n"},
		},
		{
			name:  "renamed override keeps its inline comment",
			orig:  installHeader,
			edit:  func(in *Install) { in.Overrides["src-b/pdf"] = "pdf-bee" },
			wantS: []string{"  src-b/pdf: pdf-bee # inline rationale\n"},
		},
		{
			name: "first override fills a null overrides key",
			orig: "# head\noverrides:\nruntimes:\n  claude:\n    skills: all\n",
			edit: func(in *Install) { in.Overrides = map[string]string{"own/a": "b"} },
			want: "# head\noverrides:\n  own/a: b\nruntimes:\n  claude:\n    skills: all\n",
		},
		{
			name: "last override removed leaves a null overrides key",
			orig: "overrides:\n  own/a: b\nruntimes: {}\n",
			edit: func(in *Install) { in.Overrides = nil },
			want: "overrides:\nruntimes: {}\n",
		},
		{
			name:  "added override sorts the overrides mapping",
			orig:  installHeader,
			edit:  func(in *Install) { in.Overrides["own/x"] = "y" },
			wantS: []string{"overrides:\n  own/x: y\n  src-a/tdd: tdd-a\n  src-b/pdf: pdf-b # inline rationale\n"},
		},
		{
			name: "override rename with references updated in lists",
			orig: "overrides:\n  src-a/tdd: tdd-a\nruntimes:\n  codex:\n    skills: [tdd-a]\n  claude:\n    skills:\n      all: true\n      exclude: [tdd-a]\n",
			edit: func(in *Install) {
				in.Overrides["src-a/tdd"] = "tdd-x"
				in.Runtimes["codex"] = Runtime{Skills: IncludeList{Names: []string{"tdd-x"}}}
				in.Runtimes["claude"] = Runtime{Skills: IncludeList{All: true, Exclude: []string{"tdd-x"}}}
			},
			want: "overrides:\n  src-a/tdd: tdd-x\nruntimes:\n  codex:\n    skills: [tdd-x]\n  claude:\n    skills:\n      all: true\n      exclude: [tdd-x]\n",
		},
		{
			name: "new runtime is added in sorted position",
			orig: "runtimes:\n  codex:\n    skills: all\n",
			edit: func(in *Install) { in.Runtimes["claude"] = Runtime{Skills: IncludeList{All: true}} },
			want: "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: all\n",
		},
		{
			name: "empty original gets a fresh document",
			orig: "",
			edit: func(in *Install) {
				in.Runtimes = map[string]Runtime{"claude": {Skills: IncludeList{All: true}}}
			},
			want: "runtimes:\n  claude:\n    skills: all\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := mustParse(t, tc.orig)
			if draft.Runtimes == nil {
				draft.Runtimes = map[string]Runtime{}
			}
			if draft.Overrides == nil {
				draft.Overrides = map[string]string{}
			}
			tc.edit(&draft)
			got, err := SaveInstall([]byte(tc.orig), draft)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && string(got) != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			for _, s := range tc.wantS {
				if !strings.Contains(string(got), s) {
					t.Fatalf("got:\n%s\nwant it to contain:\n%s", got, s)
				}
			}
			// what was written parses back to the draft
			back := mustParse(t, string(got))
			if !installEqual(back, draft) {
				t.Fatalf("written bytes parse to %+v, want %+v", back, draft)
			}
		})
	}
}

func TestSetSourceRefs(t *testing.T) {
	orig := `# sources.yml — header
apiVersion: vendir.k14s.io/v1alpha1
kind: Config
directories:
  - path: upstream
    contents:
      - path: src-a
        git:
          url: https://example.com/a
          ref: main # tracks main
        includePaths:
          - skills/{x,y}/**
      - path: src-b/skills
        git:
          url: https://example.com/b
          ref: v1
        newRootPath: skills/b
`
	got, err := SetSourceRefs([]byte(orig), map[string]string{"src-b": "v2"})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(orig, "ref: v1", "ref: v2", 1)
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if same, err := SetSourceRefs([]byte(orig), map[string]string{"src-a": "main"}); err != nil || string(same) != orig {
		t.Fatalf("unchanged ref must be byte-identical, err %v", err)
	}
	if _, err := SetSourceRefs([]byte(orig), map[string]string{"nope": "v1"}); err == nil {
		t.Fatal("unknown source must fail")
	}
}

// vendir takes a path cleaned, that of the directory too, and writes it so into
// the lock. What reads or edits sources.yml goes by the same name for it, and
// leaves the file as it is.
func TestAPathOfASourceHasOneSpelling(t *testing.T) {
	orig := "directories:\n  - path: ./upstream/\n    contents:\n      - path: ./a//skills/\n        git:\n          url: u\n          ref: v1\n        includePaths:\n          - x/**\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sources.yml"), []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadSources(dir); err != nil || len(got) != 1 || got[0].Name != "a" || got[0].ContentPath != "a/skills" {
		t.Errorf("sources %+v, %v", got, err)
	}
	if got, err := LoadSourceNames(dir); err != nil || !slices.Equal(got, []string{"a"}) {
		t.Errorf("names %q, %v", got, err)
	}
	if got, err := SetSourceRefs([]byte(orig), map[string]string{"a": "v2"}); err != nil || string(got) != strings.Replace(orig, "v1", "v2", 1) {
		t.Errorf("a new ref: %v\n%s", err, got)
	}
	if got, err := AddIncludePaths([]byte(orig), map[string][]string{"a/skills": {"y/**"}}); err != nil || string(got) != orig+"          - y/**\n" {
		t.Errorf("one more path: %v\n%s", err, got)
	}
	got, err := AddContents([]byte(orig), []Content{{Path: "b", URL: "w", Ref: "main"}})
	if err != nil || strings.Count(string(got), "contents:") != 1 {
		t.Errorf("one more source: %v\n%s", err, got)
	}
}

func TestParseSources(t *testing.T) {
	srcs, err := ParseSources([]byte(`directories:
  - path: upstream
    contents:
      - path: src-b/skills
        git: {url: u, ref: v1}
        newRootPath: skills/b
        includePaths: [a/**]
      - path: src-a
        git: {url: w, ref: main}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs) != 2 || srcs[0].Name != "src-b" || srcs[0].ContentPath != "src-b/skills" ||
		srcs[0].Ref != "v1" || srcs[0].NewRootPath != "skills/b" || srcs[0].IncludePaths[0] != "a/**" ||
		srcs[1].Name != "src-a" || srcs[1].URL != "w" {
		t.Fatalf("got %+v", srcs)
	}
}

func TestRuntimeListKeys(t *testing.T) {
	var r Runtime
	if !r.SetList("agents", IncludeList{All: true}) || !r.Agents.All {
		t.Fatal("SetList agents did not set Agents")
	}
	if l, ok := r.List("agents"); !ok || !l.All {
		t.Fatalf("List agents = %+v, %v", l, ok)
	}
	if !r.SetList("hooks", IncludeList{All: true}) || !r.Hooks.All {
		t.Fatal("SetList hooks did not set Hooks")
	}
	if r.SetList("commands", IncludeList{All: true}) {
		t.Fatal("SetList accepted an unknown key")
	}
	if _, ok := r.List("commands"); ok {
		t.Fatal("List accepted an unknown key")
	}
}

// Anchors and aliases are valid YAML for install.yml. An edit must never
// leave an alias without its anchor, nor leak through a shared node into
// a runtime the draft did not change.
func TestSaveInstallWithAliases(t *testing.T) {
	for _, tc := range []struct{ name, orig string }{
		{"shared scalar", "runtimes:\n  claude:\n    skills: &sel all\n  codex:\n    skills: *sel\n"},
		{"shared runtime", "runtimes:\n  claude: &rt\n    skills: all\n  codex: *rt\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst, err := ParseInstall([]byte(tc.orig))
			if err != nil {
				t.Fatal(err)
			}
			r := inst.Runtimes["claude"]
			r.Skills = IncludeList{Names: []string{"a"}}
			inst.Runtimes["claude"] = r
			out, err := SaveInstall([]byte(tc.orig), inst)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseInstall(out)
			if err != nil {
				t.Fatalf("saved manifest unreadable: %v\n%s", err, out)
			}
			if !installEqual(got, inst) {
				t.Fatalf("saved %+v, want %+v\n%s", got, inst, out)
			}
		})
	}
}
