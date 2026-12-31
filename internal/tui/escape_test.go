package tui

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// evil is what a file name or a text from somebody else's repository can
// hold: a colour code that hides what follows, a device command, which Bubble
// Tea hands to the terminal as it is, a character that reverses the text, a
// tab and a line break.
const evil = "\x1b[8m\x1bPq\x1b\\\u202e\t\r\nX"

// spoil puts evil into s, in a path before its last element: a path is cut
// on the left.
func spoil(s string) string {
	if s == "" {
		return ""
	}
	i := strings.LastIndex(s, "/") + 1
	return s[:i] + evil + s[i:]
}

// words are the fields that hold one of DotCrate's own words.
var words = map[string]bool{"Code": true, "Level": true, "Gate": true, "Kind": true, "Mode": true, "Change": true, "EOL": true, "Verb": true}

// spoiled is v with evil in every string, but for DotCrate's own words.
func spoiled[T any](v T) T {
	return spoilValue(reflect.ValueOf(&v).Elem(), "").Interface().(T)
}

func spoilValue(v reflect.Value, field string) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	switch v.Kind() {
	case reflect.String:
		out.Set(v)
		if v.Type() == reflect.TypeFor[string]() && !words[field] {
			out.SetString(spoil(v.String()))
			if field == "Text" { // of a diff line, which ends at a line feed
				out.SetString(strings.ReplaceAll(out.String(), "\n", ""))
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			out.Field(i).Set(spoilValue(v.Field(i), v.Type().Field(i).Name))
		}
	case reflect.Slice:
		for i := range v.Len() {
			out = reflect.Append(out, spoilValue(v.Index(i), field))
		}
	case reflect.Map:
		out.Set(reflect.MakeMap(v.Type()))
		for _, k := range v.MapKeys() {
			out.SetMapIndex(spoilValue(k, ""), spoilValue(v.MapIndex(k), ""))
		}
	default:
		out.Set(v)
	}
	return out
}

// hostile is a fake whose every answer comes from hostile files.
type hostile struct{ *fake }

func (h hostile) diff() app.DiffView {
	return spoiled(app.DiffView{Old: "snap", Files: []app.FileDiff{{Path: "a/b.md", Change: "changed", Lines: []app.DiffLine{
		{Op: ' ', Text: "same", EOL: "\n", OldLine: 1, NewLine: 1}, {Op: '-', Text: "old", EOL: "\n", OldLine: 2}, {Op: '+', Text: "new", NewLine: 2},
	}}}})
}

func (h hostile) PlanError() string                 { return spoil(h.planErr) }
func (h hostile) Components() []app.ComponentView   { return spoiled(h.fake.Components()) }
func (h hostile) Runtimes() []app.RuntimeView       { return spoiled(h.fake.Runtimes()) }
func (h hostile) Records() []app.RecordView         { return spoiled(h.fake.Records()) }
func (h hostile) Findings() []app.FindingView       { return spoiled(h.fake.Findings()) }
func (h hostile) Status() []app.VerdictView         { return spoiled(h.fake.Status()) }
func (h hostile) Overrides() []app.OverrideView     { return spoiled(h.fake.Overrides()) }
func (h hostile) Presets() []app.PresetView         { return spoiled(h.fake.Presets()) }
func (h hostile) Sources() []app.SourceView         { return spoiled(h.fake.Sources()) }
func (h hostile) Diff(string) (app.DiffView, error) { return h.diff(), h.take() }
func (h hostile) Backups(string) ([]string, error) {
	return spoiled([]string{"gen1", "gen2"}), h.take()
}
func (h hostile) UpstreamDiff(string) (app.DiffView, error) { return h.diff(), h.take() }
func (h hostile) File(string) ([]byte, error)               { return []byte(spoil("one\n\ttwo")), h.take() }
func (h hostile) BackupDiff(string, string) (app.DiffView, error) {
	return h.diff(), h.take()
}
func (h hostile) Pending() ([]app.FileDiff, error) {
	if err := h.take(); err != nil {
		return nil, err
	}
	d, err := h.fake.Pending()
	return spoiled(d), err
}
func (h hostile) Adopt(dest string) (string, error) {
	s, err := h.fake.Adopt(dest)
	return spoil(s), err
}
func (h hostile) Vet(key string) ([]app.VetView, error) { return spoiled(h.vetViews), h.take() }

// Approve refuses alone: the review that is read again after it is answered.
func (h hostile) Approve(id string) error {
	err := h.fake.Approve(id)
	if err != nil {
		h.errNext = nil
	}
	return err
}
func (h hostile) Browse(ctx context.Context, url, ref string) (app.BrowseView, error) {
	b, err := h.fake.Browse(ctx, url, ref)
	return spoiled(b), err
}
func (h hostile) BrowseSource(ctx context.Context, source string) (app.BrowseView, error) {
	b, err := h.fake.BrowseSource(ctx, source)
	return spoiled(b), err
}
func (h hostile) PlanAdd(b app.BrowseView, name string, paths []string) ([]app.AddLine, error) {
	if err := h.take(); err != nil {
		return nil, err
	}
	l, err := h.fake.PlanAdd(b, name, paths)
	return spoiled(l), err
}
func (h hostile) Add(ctx context.Context, b app.BrowseView, name string, paths []string) (app.Report, error) {
	r, err := h.fake.Add(ctx, b, name, paths)
	return spoiled(r), err
}
func (h hostile) RunProgress(ctx context.Context, verb string, progress func(string)) (app.Report, error) {
	r, err := h.fake.RunProgress(ctx, verb, func(l string) { progress(spoil(l)) })
	r.Changes = append(r.Changes, app.ChangeView{Kind: "pin", Path: "upstream/src-a", Old: "aaaa", New: "bbbb"}, app.ChangeView{Kind: "pin", Path: "src-a", New: "bbbb"})
	return spoiled(r), err
}
func (h hostile) UpdateSource(ctx context.Context, source string, progress func(string)) (app.Report, error) {
	r, err := h.fake.UpdateSource(ctx, source, func(l string) { progress(spoil(l)) })
	return spoiled(r), err
}

// colour is a style of the TUI itself. None of them hides text, as
// evil's does.
var colour = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// rawRow returns the first row of a screen that holds something a terminal
// acts on, besides the TUI's own colours.
func rawRow(screen string) string {
	for _, l := range strings.Split(screen, "\n") {
		if text := colour.ReplaceAllString(l, ""); strings.Contains(l, "\x1b[8m") || textfmt.EscapeLine(text) != text {
			return l
		}
	}
	return ""
}

func hostileFake() hostile {
	f := newFake()
	f.presets = []app.PresetView{{Name: "core", Runtimes: []string{"claude", "codex"}}}
	f.rts[0].Lists[app.Skills] = app.ListView{Mode: "list", Preset: "core"}
	settings := "/h/.claude/settings.json"
	f.recs = append(f.recs, app.RecordView{Line: "merge|claude|s|" + settings + "|json", Kind: "merge", Owner: "claude", Source: "/cfg/settings.json", Destination: settings})
	f.verdicts = append(f.verdicts,
		app.VerdictView{Code: "INVALID", Owner: "claude", Destination: settings, Key: "/a/b", Reason: "no object"},
		app.VerdictView{Code: "STALE", Owner: "gone", Destination: "/h/.claude/skills/old/SKILL.md", Action: "delete"},
		app.VerdictView{Code: "MISSING", Owner: "claude", Destination: "/h/.claude/skills/beta2/SKILL.md", Origin: "own", Component: "beta", Installed: "beta2"})
	f.finds = append(f.finds, app.FindingView{Gate: "collision", Level: "error", Path: "install.yml", Message: "line 3: twice"})
	f.sources = append(f.sources, app.SourceView{Name: "src-b", Ref: "v1", StagedRef: "v2", Unpinned: true})
	f.lines = []string{"OVERWROTE /h/.claude/skills/alpha/SKILL.md"}
	f.vetViews = []app.VetView{
		{ID: "1", Key: "src-a/gamma", Type: app.Skills, Source: "src-a", Digest: "d1", Base: "snap", Files: hostile{}.diff().Files, Findings: f.finds},
		{Key: "src-a/link", Type: app.Skills, Source: "src-a", Refused: "holds a link"},
	}
	return hostile{f}
}

// No screen draws a string from a file as it is: not a name, a path, a key
// or a text, and not an error that quotes one. From each screen a walk
// starts with every key once and goes on with random ones, so it also
// finds a screen that is added later. The facade answers one walk, and
// refuses what the other asks.
func TestNoScreenDrawsARawString(t *testing.T) {
	const height = 40
	keys := append(strings.Split("12345abcdefghijklmnopqrstuvwxyzADGJKUVXY[]/?", ""),
		"enter", "space", "esc", "tab", "down", "backspace")
	for _, start := range []string{
		"1", "2", "3", "3 j ]", "4", "4 tab", "5", "V", "X",
		"5 A x enter", "5 v", // the add screen
		"U", "U esc 5 tab tab", // a report, and its list of changes
		"2 tab p", "2 r x enter", "2 r x enter w", "2 r x enter 5 u", // staged edits
	} {
		for _, size := range []struct {
			width   int
			refusal error
		}{
			{170, errors.New(evil)}, // panes side by side
			{100, errors.Join(app.ErrLocked, app.ErrNotAdoptable, app.ErrChangedOnDisk, app.ErrDigestChanged, errors.New(evil))}, // one pane at a time
		} {
			t.Run(fmt.Sprintf("%s at %d", start, size.width), func(t *testing.T) {
				t.Parallel()
				rnd := rand.New(rand.NewPCG(1, uint64(size.width)))
				for i := range 2 * len(keys) {
					f, refuse := hostileFake(), i%2 == 1
					if rnd.IntN(2) == 0 {
						f.planErr, f.cfgDir = "one\ntwo", spoil("/h/x/cfg")
					}
					h := drive(t, f, size.width, height)
					h.m.approval = true
					pressed := strings.Fields(start)
					check := func() {
						t.Helper()
						screen := h.m.render()
						if row := rawRow(screen); row != "" {
							t.Fatalf("after %q this row is raw: %q", pressed, row)
						}
						if n := strings.Count(screen, "\n") + 1; n != height {
							t.Fatalf("after %q a line break makes %d rows of %d:\n%s", pressed, n, height, h.screen())
						}
					}
					h.m.send = func(msg tea.Msg) { h.m.Update(msg); check() } // a verb's progress
					h.press(pressed...)
					if !strings.Contains(h.m.render(), `\x1b[8m`) {
						t.Fatalf("the first screen shows no hostile string, so this tests nothing:\n%s", h.screen())
					}
					for step, k := range []string{keys[i/2], keys[rnd.IntN(len(keys))], keys[rnd.IntN(len(keys))]} {
						if refuse && (step == 0 || rnd.IntN(2) == 0) {
							f.errNext, f.approveErr = size.refusal, size.refusal
						}
						pressed = append(pressed, k)
						h.press(k)
						check()
					}
				}
			})
		}
	}
}
