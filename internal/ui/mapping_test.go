package ui

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

// fakeState is a stateReader over plain values. Its fields are
// exported so that fill can set them.
type fakeState struct {
	Dir, HomeDir, PlanErr string
	ComponentViews        []app.ComponentView
	RuntimeViews          []app.RuntimeView
	RecordViews           []app.RecordView
	FindingViews          []app.FindingView
	VerdictViews          []app.VerdictView
	OverrideViews         []app.OverrideView
	PresetViews           []app.PresetView
	SourceViews           []app.SourceView
	DirtyNames            []string
	Digest                string
	UpdateViews           []app.UpdateView
	PostponementViews     []app.PostponementView
	TagsViews             app.TagsView
}

func (f fakeState) ConfigDir() string                     { return f.Dir }
func (f fakeState) Home() string                          { return f.HomeDir }
func (f fakeState) Components() []app.ComponentView       { return f.ComponentViews }
func (f fakeState) Runtimes() []app.RuntimeView           { return f.RuntimeViews }
func (f fakeState) Records() []app.RecordView             { return f.RecordViews }
func (f fakeState) Findings() []app.FindingView           { return f.FindingViews }
func (f fakeState) PlanError() string                     { return f.PlanErr }
func (f fakeState) Status() []app.VerdictView             { return f.VerdictViews }
func (f fakeState) Overrides() []app.OverrideView         { return f.OverrideViews }
func (f fakeState) Presets() []app.PresetView             { return f.PresetViews }
func (f fakeState) Sources() []app.SourceView             { return f.SourceViews }
func (f fakeState) Dirty() []string                       { return f.DirtyNames }
func (f fakeState) PlanDigest() string                    { return f.Digest }
func (f fakeState) Updates() []app.UpdateView             { return f.UpdateViews }
func (f fakeState) Postponements() []app.PostponementView { return f.PostponementViews }
func (f fakeState) Tags() app.TagsView                    { return f.TagsViews }
func (f fakeState) Needs() []app.Need {
	return app.NeedsOf(f.DirtyNames, f.PlanErr, f.FindingViews, f.VerdictViews, f.SourceViews)
}

// hostile holds what gui.md, API types, names: an escape character, a carriage return
// that ends no line, a bidirectional override, a byte that is not
// UTF-8, and a newline, which a one-line field must not keep.
const hostile = "a\x1bb\rc\u202ed\xffe\nf"

// mapped runs every mapping function over views whose every string is
// s, and returns what the API would send for them.
func mapped(s string) []any {
	return []any{
		stateOf(filled[fakeState](s)),
		diffOf(1, filled[app.DiffView](s)),
		each(filled[[]app.FileDiff](s), fileDiffOf),
		reportOf(filled[app.Report](s)),
		browseOf(s, filled[app.BrowseView](s)),
		stateResponse(1, filled[fakeState](s)),
		adoptResponse(1, fakeState{}, s),
		restoreResponse(1, fakeState{}, true),
		pendingResponse(1, filled[[]app.FileDiff](s)),
		fileResponse(1, []byte(s)),
		searchResponse(1, filled[app.SearchView](s)),
		backupsResponse(1, []string{s}),
		planAddResponse(1, filled[[]app.AddLine](s)),
		vetResult(filled[[]app.VetView](s)),
		errorResponse(1, CodeRefused, s, "j1"),
		jobError(CodeRefused, s),
	}
}

// Every string the API sends for display is escaped as dotcrate review escapes
// it, whichever view it comes from: no response can carry a character
// that hides or reorders what the page shows.
func TestMappingEscapesEveryDisplayedString(t *testing.T) {
	out := mapped(hostile)
	checkEscaped(t, out)

	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	// The JSON holds each character in its escaped form: a backslash
	// (written \\ in JSON) and the code.
	for _, want := range []string{`a\\x1bb`, `b\\rc`, `c\\u202ed`, `d\\xffe`, `e\\nf`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("JSON does not hold the escaped form %s", want)
		}
	}
	// Decoded again, no string holds a raw one. U+FFFD is what
	// encoding/json writes for a byte that is not UTF-8.
	var back any
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	var scan func(v any)
	scan = func(v any) {
		switch v := v.(type) {
		case string:
			if strings.ContainsAny(v, "\x1b\r\u202e\ufffd") {
				t.Errorf("JSON string %q holds a raw control, override or replacement character", v)
			}
		case []any:
			for _, e := range v {
				scan(e)
			}
		case map[string]any:
			for k, e := range v {
				scan(k)
				scan(e)
			}
		}
	}
	scan(back)
}

func TestMappingCallsOnlyFilesEdited(t *testing.T) {
	file, key := app.VerdictView{Code: "DRIFTED", Edited: true}, app.VerdictView{Code: "DRIFTED", Key: "/model", Edited: true}
	if !verdictOf(file).Edited || verdictOf(key).Edited {
		t.Errorf("edited: file %v, key %v; the page counts the files with it", verdictOf(file).Edited, verdictOf(key).Edited)
	}
}

// What the checks say about a component can quote its files, so it takes one
// line, as in the CLI and the TUI. The output of a program keeps its lines.
func TestMappingKeepsLineBreaksOnlyInMultiLineText(t *testing.T) {
	const s, one = "one\ntwo", `one\ntwo`
	f := findingOf(app.FindingView{Message: s})
	state := stateOf(fakeState{PlanErr: s, FindingViews: []app.FindingView{{Message: s}}})
	for name, got := range map[string]string{
		"finding":                  f.Message,
		"refused component":        componentOf(app.ComponentView{Refused: s}, nil).Refused,
		"refused review":           reviewOf(app.VetView{Refused: s}).Refused,
		"refused update":           updateComponentOf(app.UpdateComponentView{Refused: s}).Refused,
		"candidate":                candidateOf(app.CandidateView{Problem: s}).Problem,
		"verdict":                  verdictOf(app.VerdictView{Reason: s}).Reason,
		"report line":              reportOf(app.Report{Lines: []string{s}}).Lines[0],
		"plan error":               state.PlanError,
		"finding of the plan gate": state.Findings[0].Message, // the page hides it by its text
	} {
		if got != one {
			t.Errorf("%s: %q, want one line", name, got)
		}
	}
	for name, got := range map[string]string{
		"diff line": diffLineOf(app.DiffLine{Text: s}).Text,
		"update":    updateOf(app.UpdateView{Error: s}).Error,
		"answer":    errorResponse(1, CodeRefused, s, "").Message,
	} {
		if got != s {
			t.Errorf("%s: %q, want the line break kept", name, got)
		}
	}
}

// A ref gives back the exact bytes, also where the label cannot: the
// label of a value that is not UTF-8 is not that value.
func TestRefDecodesToTheRawBytes(t *testing.T) {
	for _, raw := range []string{hostile, "", "skills/hello", "a/b c?&=#", `a\x1bb`} {
		ref := newRef(raw)
		got, err := decodeRef(ref.Ref)
		if err != nil {
			t.Fatalf("decodeRef(%q): %v", ref.Ref, err)
		}
		if got != raw {
			t.Errorf("decodeRef(newRef(%q)) = %q", raw, got)
		}
		if strings.ContainsAny(ref.Ref, "+/=?&#") {
			t.Errorf("ref %q is not safe in a query string", ref.Ref)
		}
	}
	// Two values with one label stay apart by their refs.
	if a, b := newRef("x\x1b"), newRef(`x\x1b`); a.Label != b.Label || a.Ref == b.Ref {
		t.Errorf("labels %q and %q, refs %q and %q: want equal labels and different refs", a.Label, b.Label, a.Ref, b.Ref)
	}
	if _, err := decodeRef("not base64url!"); err == nil {
		t.Error("decodeRef accepted a malformed ref")
	}
}

// Every ref in a mapped view decodes to the exact raw value it names,
// also where that value is not UTF-8. With every string set to hostile,
// a ref names hostile itself or a component key made of two of them.
func TestMappedRefsDecodeToTheRawValue(t *testing.T) {
	want := []string{hostile, hostile + "/" + hostile}
	n := 0
	walk(reflect.ValueOf(mapped(hostile)), func(owner reflect.Type, f reflect.StructField, v reflect.Value) {
		if f.Type != reflect.TypeFor[Ref]() && f.Type != reflect.TypeFor[*Ref]() && f.Type != reflect.TypeFor[[]Ref]() {
			return
		}
		refs, ok := v.Interface().([]Ref)
		switch r := v.Interface().(type) {
		case Ref:
			refs, ok = []Ref{r}, true
		case *Ref:
			if r == nil {
				// A change line has a file only for a file kind, and the
				// kind here is hostile: TestChangeSplitsSourceAndFile
				// covers its file.
				if owner != reflect.TypeFor[Change]() {
					t.Errorf("%s.%s is nil though its view names a value", owner.Name(), f.Name)
				}
				return
			}
			refs, ok = []Ref{*r}, true
		}
		if !ok {
			t.Fatalf("%s.%s: unexpected type %s", owner.Name(), f.Name, f.Type)
		}
		for _, r := range refs {
			n++
			raw, err := decodeRef(r.Ref)
			if err != nil {
				t.Errorf("%s.%s: ref %q: %v", owner.Name(), f.Name, r.Ref, err)
				continue
			}
			if !slices.Contains(want, raw) {
				t.Errorf("%s.%s: ref decodes to %q, want one of %q", owner.Name(), f.Name, raw, want)
			}
			if r.Label != line(raw) {
				t.Errorf("%s.%s: label %q is not the escape of the value %q the ref names", owner.Name(), f.Name, r.Label, raw)
			}
		}
	})
	// a floor, so a walk that finds few refs does not pass; a single
	// place that loses its ref fails the golden test instead
	if n < 15 {
		t.Fatalf("only %d refs found", n)
	}
}

// A component's key is origin/name, the form Vet and SetOverride take.
func TestComponentKeyIsOriginSlashName(t *testing.T) {
	c := componentOf(app.ComponentView{Origin: "src", Name: "hello"}, nil)
	if raw, _ := decodeRef(c.Key.Ref); raw != "src/hello" || c.Key.Label != "src/hello" {
		t.Errorf("key = %q (%q)", raw, c.Key.Label)
	}
}

// A report line names its source, and a file line also its file inside
// that source; a pin or no-snapshot line has no file.
func TestChangeSplitsSourceAndFile(t *testing.T) {
	for _, tc := range []struct {
		kind, path, source, file string
	}{
		{"pin", "upstream/src-a/skills", "src-a", ""},
		{"no-snapshot", "upstream/src-a", "src-a", ""},
		{"added", "upstream/src-a/skills/x/SKILL.md", "src-a", "skills/x/SKILL.md"},
		{"changed", "upstream/src-a/a.md", "src-a", "a.md"},
		{"removed", "upstream/src-a/skills/y/notes.txt", "src-a", "skills/y/notes.txt"},
	} {
		c := changeOf(app.ChangeView{Kind: tc.kind, Path: tc.path})
		if raw, _ := decodeRef(c.Source.Ref); raw != tc.source {
			t.Errorf("%s %s: source = %q, want %q", tc.kind, tc.path, raw, tc.source)
		}
		switch {
		case tc.file == "" && c.File != nil:
			t.Errorf("%s %s: file = %q, want none", tc.kind, tc.path, c.File.Label)
		case tc.file != "" && c.File == nil:
			t.Errorf("%s %s: no file, want %q", tc.kind, tc.path, tc.file)
		case tc.file != "":
			if raw, _ := decodeRef(c.File.Ref); raw != tc.file {
				t.Errorf("%s %s: file = %q, want %q", tc.kind, tc.path, raw, tc.file)
			}
		}
	}
}

// The wire names of the closed sets differ from the facade's: an equal
// file is "unchanged", an op is a string, an ending has a name.
func TestDiffWireValues(t *testing.T) {
	if got := fileDiffOf(app.FileDiff{}).Change; got != "unchanged" {
		t.Errorf("change of an equal file = %q", got)
	}
	for _, tc := range []struct {
		op      byte
		eol     string
		wantOp  string
		wantEOL string
	}{{' ', "\n", " ", "lf"}, {'-', "\r\n", "-", "crlf"}, {'+', "", "+", "none"}} {
		l := diffLineOf(app.DiffLine{Op: tc.op, EOL: tc.eol})
		if l.Op != tc.wantOp || l.EOL != tc.wantEOL {
			t.Errorf("op %q eol %q maps to op %q eol %q", tc.op, tc.eol, l.Op, l.EOL)
		}
	}
}

// Views with nothing in them serialise their lists as [], never null.
func TestEmptyListsAreNotNull(t *testing.T) {
	out := []any{
		stateOf(fakeState{}),
		stateOf(fakeState{
			ComponentViews: []app.ComponentView{{}},
			RuntimeViews:   []app.RuntimeView{{Lists: map[app.ComponentType]app.ListView{"skills": {}}}},
			SourceViews:    []app.SourceView{{}},
		}),
		diffOf(0, app.DiffView{}),
		fileDiffOf(app.FileDiff{}),
		reportOf(app.Report{}),
		browseOf("", app.BrowseView{}),
		reviewOf(app.VetView{}),
		each([]app.AddLine(nil), addLineOf),
	}
	checkNoNil(t, out)
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	// Only an optional object may be null: here, none is.
	if strings.Contains(string(data), "null") {
		t.Errorf("JSON of empty views holds null:\n%s", data)
	}
	if !strings.Contains(string(data), `"components":[]`) {
		t.Errorf("JSON of an empty state has no empty components list:\n%s", data)
	}
}
