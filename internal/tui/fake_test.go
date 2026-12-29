package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dboeter/dotcrate/internal/app"
)

// fake is an in-memory Facade: canned views plus a log of mutating
// calls. Tests set the error fields to make the next call fail.
type fake struct {
	comps     []app.ComponentView
	rts       []app.RuntimeView
	recs      []app.RecordView
	finds     []app.FindingView
	verdicts  []app.VerdictView
	overrides []app.OverrideView
	presets   []app.PresetView
	sources   []app.SourceView
	dirty     []string
	files     map[string]string
	backups   map[string][]string // dest → generations, oldest first
	calls     []string

	errNext  error    // returned by the next mutating or locking call
	blockRun bool     // Run waits for its context to end
	lines    []string // what the next run prints, as core reports it
	pending  int      // Pending calls
	cfgDir   string
	planErr  string
	upDiff   app.DiffView // what UpstreamDiff returns

	vetViews   []app.VetView // what Vet("") returns; Vet(key) filters by key
	vetErr     error         // returned by the next Vet
	approveErr error         // returned by the next Approve
	vetBlock   chan struct{} // Vet waits for it to close, when set
	reads      int           // Diff, BackupDiff, UpstreamDiff, Backups and File calls
}

func (f *fake) take() error {
	err := f.errNext
	f.errNext = nil
	return err
}

func (f *fake) log(format string, args ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fake) Home() string      { return "/h" }
func (f *fake) BackupDir() string { return filepath.Join(f.Home(), ".dotcrate", "backups") }
func (f *fake) ConfigDir() string {
	if f.cfgDir != "" {
		return f.cfgDir
	}
	return "/cfg"
}
func (f *fake) Components() []app.ComponentView           { return f.comps }
func (f *fake) Runtimes() []app.RuntimeView               { return f.rts }
func (f *fake) Records() []app.RecordView                 { return f.recs }
func (f *fake) Findings() []app.FindingView               { return f.finds }
func (f *fake) PlanError() string                         { return f.planErr }
func (f *fake) Status() []app.VerdictView                 { return f.verdicts }
func (f *fake) Presets() []app.PresetView                 { return f.presets }
func (f *fake) Overrides() []app.OverrideView             { return f.overrides }
func (f *fake) Sources() []app.SourceView                 { return f.sources }
func (f *fake) Dirty() []string                           { return f.dirty }
func (f *fake) Backups(dest string) ([]string, error)     { f.reads++; return f.backups[dest], nil }
func (f *fake) UpstreamDiff(string) (app.DiffView, error) { f.reads++; return f.upDiff, nil }
func (f *fake) BackupDiff(string, string) (app.DiffView, error) {
	f.reads++
	return app.DiffView{}, nil
}
func (f *fake) Diff(string) (app.DiffView, error) { f.reads++; return app.DiffView{}, nil }

func (f *fake) Pending() ([]app.FileDiff, error) {
	f.pending++
	var out []app.FileDiff
	for _, d := range f.dirty {
		out = append(out, app.FileDiff{Path: d, Change: "changed", Lines: []app.DiffLine{{Op: '+', Text: "x", EOL: "\n", NewLine: 1}}})
	}
	return out, nil
}

func (f *fake) File(path string) ([]byte, error) {
	f.reads++
	if s, ok := f.files[path]; ok {
		return []byte(s), nil
	}
	return nil, fmt.Errorf("%s: no such file", path)
}

func (f *fake) stage(call string) (app.Outcome, error) {
	if err := f.take(); err != nil {
		return app.Outcome{}, err
	}
	f.calls = append(f.calls, call)
	if !slices.Contains(f.dirty, "install.yml") {
		f.dirty = append(f.dirty, "install.yml")
	}
	return app.Outcome{}, nil
}

func (f *fake) Toggle(rt string, typ app.ComponentType, name string, on bool) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("Toggle %s %s %s %v", rt, typ, name, on))
}
func (f *fake) SetList(rt string, typ app.ComponentType, names []string) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("SetList %s %s %v", rt, typ, names))
}
func (f *fake) SetExclude(rt string, typ app.ComponentType, ex []string) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("SetExclude %s %s %v", rt, typ, ex))
}
func (f *fake) TogglePreset(preset, name string, on bool) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("TogglePreset %s %s %v", preset, name, on))
}
func (f *fake) ToggleOwn(rt, name string, on bool) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("ToggleOwn %s %s %v", rt, name, on))
}
func (f *fake) UsePreset(rt, preset string) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("UsePreset %s=%s", rt, preset))
}
func (f *fake) SetOverride(key, installed string) (app.Outcome, error) {
	return f.stage(fmt.Sprintf("SetOverride %s=%s", key, installed))
}
func (f *fake) SetRef(source, ref string) error {
	if err := f.take(); err != nil {
		return err
	}
	f.log("SetRef %s=%s", source, ref)
	f.dirty = append(f.dirty, "sources.yml")
	return nil
}
func (f *fake) Save() error {
	if err := f.take(); err != nil {
		return err
	}
	f.log("Save")
	f.dirty = nil
	return nil
}
func (f *fake) Discard() error {
	if err := f.take(); err != nil {
		return err
	}
	f.log("Discard")
	f.dirty = nil
	return nil
}
func (f *fake) Refresh() error {
	if err := f.take(); err != nil {
		return err
	}
	f.log("Refresh")
	return nil
}
func (f *fake) Adopt(dest string) (string, error) {
	if err := f.take(); err != nil {
		return "", err
	}
	f.log("Adopt %s", dest)
	return "skills/x/SKILL.md", nil
}
func (f *fake) Restore(dest, generation string) (bool, error) {
	if err := f.take(); err != nil {
		return false, err
	}
	f.log("Restore %s %s", dest, generation)
	return true, nil
}
func (f *fake) Browse(_ context.Context, url, ref string) (app.BrowseView, error) {
	if err := f.take(); err != nil {
		return app.BrowseView{}, err
	}
	f.log("Browse %s %s", url, ref)
	return app.BrowseView{URL: url, Ref: "main", Commit: "cccccccccccccccccccc", Name: "acme", Candidates: []app.CandidateView{
		{Type: app.Skills, Name: "pdf", Path: "skills/pdf", Description: "reads PDFs", Preview: "---\nname: pdf\n---\n# PDF body\n"},
		{Type: app.Skills, Name: "tdd", Path: "skills/tdd", Description: "tests first", Preview: "# TDD body\n"},
		{Type: app.Agents, Name: "odd", Path: "agents/odd.md", Problem: "frontmatter name differs from file stem"},
	}}, nil
}
func (f *fake) BrowseSource(ctx context.Context, source string) (app.BrowseView, error) {
	b, err := f.Browse(ctx, "https://x/"+source, "")
	if err != nil {
		return b, err
	}
	f.calls[len(f.calls)-1] = "BrowseSource " + source
	b.Source, b.Name, b.Commit = source, source+"-2", "aaaaaaaaaaaaaaaa"
	b.Candidates[0].Vendored = source
	return b, nil
}
func (f *fake) PlanAdd(b app.BrowseView, name string, paths []string) ([]app.AddLine, error) {
	if name == "" {
		name = b.Name
	}
	var out []app.AddLine
	for _, p := range paths {
		if b.Source != "" && strings.HasPrefix(p, "skills/") {
			out = append(out, app.AddLine{Path: p, Source: b.Source, Extends: true})
		} else {
			out = append(out, app.AddLine{Path: p, Source: name})
		}
	}
	return out, nil
}
func (f *fake) Add(_ context.Context, b app.BrowseView, name string, paths []string) (app.Report, error) {
	f.log("Add %s %s %v", b.URL, name, paths)
	rep := app.Report{Verb: "add"}
	if err := f.take(); err != nil {
		rep.Failed = true
		return rep, err
	}
	rep.Changes = []app.ChangeView{{Kind: "added", Path: "upstream/" + name + "/skills/pdf/SKILL.md"}}
	if name == "clash" {
		rep.Findings = []app.FindingView{{Gate: "collision", Level: "error", Path: "install.yml", Message: "skill pdf installed twice"}}
	}
	return rep, nil
}
func (f *fake) Vet(key string) ([]app.VetView, error) {
	if f.vetBlock != nil {
		<-f.vetBlock
	}
	f.log("Vet %s", key)
	if err := f.vetErr; err != nil {
		f.vetErr = nil
		return nil, err
	}
	var out []app.VetView
	for _, v := range f.vetViews {
		if (key == "" && !v.Approved) || v.Key == key {
			out = append(out, v)
		}
	}
	return out, nil
}

// Approve marks the view approved and drops its vetted finding, as the
// session's recompute does.
func (f *fake) Approve(id string) error {
	f.log("Approve %s", id)
	if err := f.approveErr; err != nil {
		f.approveErr = nil
		return err
	}
	for i, v := range f.vetViews {
		if v.ID == id {
			f.vetViews[i].Approved = true
			f.finds = slices.DeleteFunc(f.finds, func(fv app.FindingView) bool {
				return fv.Gate == "vetted" && strings.Contains(fv.Message, v.Key)
			})
		}
	}
	return nil
}

// RunProgress reports the verb's phases synchronously, as the facade
// does on its caller's goroutine, so the tests stay synchronous.
func (f *fake) RunProgress(ctx context.Context, verb string, progress func(line string)) (app.Report, error) {
	f.log("Run %s", verb)
	rep := app.Report{Verb: verb}
	phases := []string{verb}
	if verb == "install" { // as when upstream/ is out of sync
		phases = []string{"fetch", "check", "install"}
	}
	for _, p := range phases {
		progress(p)
	}
	if f.blockRun {
		<-ctx.Done()
		rep.Failed = true
		return rep, ctx.Err()
	}
	if err := f.take(); err != nil {
		rep.Failed = true
		return rep, err
	}
	if verb == "update" {
		rep.Changes = []app.ChangeView{{Kind: "changed", Path: "upstream/src-a/skills/gamma/SKILL.md"}}
	}
	rep.Lines = f.lines
	return rep, nil
}

func (f *fake) UpdateSource(ctx context.Context, source string, progress func(line string)) (app.Report, error) {
	f.log("UpdateSource %s", source)
	progress("update")
	if err := f.take(); err != nil {
		return app.Report{Verb: "update", Failed: true}, err
	}
	return app.Report{Verb: "update", Changes: []app.ChangeView{{Kind: "changed", Path: "upstream/" + source + "/skills/gamma/SKILL.md"}}}, nil
}

// newFake is a config with two runtimes, three skills (one renamed, one
// vendored), one drifted own file and one drifted vendored file.
func newFake() *fake {
	all := app.ListView{Mode: "all"}
	return &fake{
		rts: []app.RuntimeView{
			{Name: "claude", Types: []app.ComponentType{app.Skills, app.Agents}, Lists: map[app.ComponentType]app.ListView{app.Skills: all, app.Agents: all}},
			{Name: "codex", Types: []app.ComponentType{app.Skills}, Lists: map[app.ComponentType]app.ListView{app.Skills: {Mode: "list", Names: []string{"alpha"}}, app.Agents: {Mode: "none"}}},
		},
		comps: []app.ComponentView{
			{Type: app.Skills, Origin: "own", Name: "alpha", Installed: "alpha", Preview: "/cfg/skills/alpha/SKILL.md",
				Runtimes: map[string]app.RuntimeState{"claude": app.Included, "codex": app.Included}},
			{Type: app.Skills, Origin: "own", Name: "beta", Installed: "beta2", Preview: "/cfg/skills/beta/SKILL.md",
				Runtimes: map[string]app.RuntimeState{"claude": app.Included, "codex": app.Excluded}},
			{Type: app.Skills, Origin: "src-a", Name: "gamma", Installed: "gamma", Preview: "/cfg/upstream/src-a/skills/gamma/SKILL.md",
				Runtimes: map[string]app.RuntimeState{"claude": app.Included, "codex": app.Excluded}},
			{Type: app.Agents, Origin: "own", Name: "helper", Installed: "helper", Preview: "/cfg/agents/helper.md",
				Runtimes: map[string]app.RuntimeState{"claude": app.Included, "codex": app.Unsupported}},
		},
		recs: []app.RecordView{
			{Line: "render|claude|a|/h/.claude/skills/alpha/SKILL.md|managed", Kind: "render", Owner: "claude", Destination: "/h/.claude/skills/alpha/SKILL.md", Origin: "own", Component: "alpha", Installed: "alpha", Renderer: "identity"},
			{Line: "render|claude|g|/h/.claude/skills/gamma/SKILL.md|managed", Kind: "render", Owner: "claude", Destination: "/h/.claude/skills/gamma/SKILL.md", Origin: "src-a", Component: "gamma", Installed: "gamma", Renderer: "identity"},
			{Line: "render|codex|a|/h/.codex/skills/alpha/SKILL.md|managed", Kind: "render", Owner: "codex", Destination: "/h/.codex/skills/alpha/SKILL.md", Origin: "own", Component: "alpha", Installed: "alpha", Renderer: "identity"},
		},
		verdicts: []app.VerdictView{
			{Code: "DRIFTED", Owner: "claude", Destination: "/h/.claude/skills/alpha/SKILL.md", Origin: "own", Component: "alpha", Installed: "alpha"},
			{Code: "DRIFTED", Owner: "claude", Destination: "/h/.claude/skills/gamma/SKILL.md", Origin: "src-a", Component: "gamma", Installed: "gamma"},
			{Code: "OK", Owner: "codex", Destination: "/h/.codex/skills/alpha/SKILL.md", Origin: "own", Component: "alpha", Installed: "alpha"},
		},
		finds:     []app.FindingView{{Gate: "static", Level: "warning", Path: "skills/alpha/run.py", Message: "Code file: review before install"}},
		overrides: []app.OverrideView{{Key: "own/beta", Installed: "beta2"}},
		sources:   []app.SourceView{{Name: "src-a", ContentPath: "src-a", Ref: "v1", Pin: "aaaaaaaaaaaaaaaa"}},
		files:     map[string]string{"/cfg/skills/alpha/SKILL.md": "---\nname: alpha\n---\n# Alpha body\n"},
	}
}

// harness drives a Model synchronously: each key goes through Update
// and any command it returns runs to completion, as Bubble Tea would.
type harness struct {
	t    *testing.T
	m    *Model
	quit bool
	// frames holds the screen after each message a running command sent
	// (a progress line), which the screen shows only while it runs
	frames []string
}

func drive(t *testing.T, f Facade, w, h int) *harness {
	m := New(f)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	hr := &harness{t: t, m: m}
	m.send = func(msg tea.Msg) {
		_, cmd := hr.m.Update(msg)
		hr.exec(cmd)
		hr.frames = append(hr.frames, hr.screen())
	}
	return hr
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r := []rune(k)
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// press sends keys; a key that is not a named key is sent rune by rune
// only when typed with type_.
func (h *harness) press(keys ...string) {
	h.t.Helper()
	for _, k := range keys {
		_, cmd := h.m.Update(keyMsg(k))
		h.exec(cmd)
	}
}

func (h *harness) type_(s string) {
	for _, r := range s {
		h.press(string(r))
	}
}

func (h *harness) exec(cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		cmd = nil
		switch msg := msg.(type) {
		case tea.QuitMsg:
			h.quit = true
		case tea.BatchMsg: // Init batches the background query with its own command
			for _, c := range msg {
				h.exec(c)
			}
		case nil:
		default:
			_, cmd = h.m.Update(msg)
		}
	}
}

func (h *harness) screen() string { return ansi.Strip(h.m.render()) }

func (h *harness) contains(want ...string) {
	h.t.Helper()
	s := h.screen()
	for _, w := range want {
		if !strings.Contains(s, w) {
			h.t.Fatalf("screen lacks %q:\n%s", w, s)
		}
	}
}

func (f *fake) called(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(f.calls, w) {
			t.Fatalf("no call %q in %q", w, f.calls)
		}
	}
}
