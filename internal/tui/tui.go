// Package tui is dotcrate's terminal interface: five tabs over one facade
// session (docs/designs/tui-spec.md, docs/architecture/tui.md). It
// imports internal/app and nothing below it; every read and every
// mutation goes through the Facade, so tests drive it with a fake.
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// Facade is the part of *app.Session the TUI calls. It is declared here,
// on the consumer side, so tests can substitute a fake.
type Facade interface {
	ConfigDir() string
	BackupDir() string
	Home() string
	Components() []app.ComponentView
	Runtimes() []app.RuntimeView
	Records() []app.RecordView
	Findings() []app.FindingView
	PlanError() string
	Status() []app.VerdictView
	Overrides() []app.OverrideView
	Presets() []app.PresetView
	Sources() []app.SourceView
	Dirty() []string
	Pending() ([]app.FileDiff, error)
	Toggle(runtime string, typ app.ComponentType, name string, on bool) (app.Outcome, error)
	SetList(runtime string, typ app.ComponentType, names []string) (app.Outcome, error)
	SetExclude(runtime string, typ app.ComponentType, exclude []string) (app.Outcome, error)
	TogglePreset(preset, name string, on bool) (app.Outcome, error)
	ToggleOwn(runtime, name string, on bool) (app.Outcome, error)
	UsePreset(runtime, preset string) (app.Outcome, error)
	SetOverride(key, installed string) (app.Outcome, error)
	SetRef(source, ref string) error
	Save() error
	Discard() error
	Refresh() error
	Diff(dest string) (app.DiffView, error)
	Backups(dest string) ([]string, error)
	BackupDiff(dest, generation string) (app.DiffView, error)
	UpstreamDiff(source string) (app.DiffView, error)
	Adopt(dest string) (string, error)
	Restore(dest, generation string) (bool, error)
	Browse(ctx context.Context, url, ref string) (app.BrowseView, error)
	BrowseSource(ctx context.Context, source string) (app.BrowseView, error)
	PlanAdd(b app.BrowseView, name string, paths []string) ([]app.AddLine, error)
	Add(ctx context.Context, b app.BrowseView, name string, paths []string) (app.Report, error)
	File(path string) ([]byte, error)
	RunProgress(ctx context.Context, verb string, progress func(line string)) (app.Report, error)
	UpdateSource(ctx context.Context, source string, progress func(line string)) (app.Report, error)
	Vet(key string) ([]app.VetView, error)
	Approve(id string) error
}

var _ Facade = (*app.Session)(nil)

// Run opens the TUI on f and blocks until the operator quits.
func Run(f Facade, o Options) error {
	return runProgram(New(f).with(o))
}

// runProgram runs m in a Bubble Tea program. A verb's progress lines
// reach the model through the program's Send, from the command's
// goroutine.
func runProgram(m *Model) error {
	p := tea.NewProgram(m)
	send, stop := queued(p.Send)
	defer stop()
	m.send = send
	_, err := p.Run()
	return err
}

// queued returns a send that never blocks, and a stop for its
// goroutine. RunProgress calls progress with the repo lock held, and
// the program's Send waits until Update is free, so one goroutine
// forwards the messages in order. A message that finds the queue full
// is dropped: a progress line is only a hint, and the report follows.
func queued(forward func(tea.Msg)) (send func(tea.Msg), stop func()) {
	q, done := make(chan tea.Msg, 64), make(chan struct{})
	go func() {
		for {
			select {
			case msg := <-q:
				forward(msg)
			case <-done:
				return
			}
		}
	}()
	send = func(msg tea.Msg) {
		select {
		case q <- msg:
		default:
		}
	}
	return send, func() { close(done) }
}

// Options are what the caller knows and the TUI cannot see. Approval is
// set only when dotcrate runs on a terminal, as for dotcrate review (ADR 0012); a
// model built without Options never approves.
type Options struct {
	Approval bool
}

// cancellable reports whether ctrl+c can stop the running call: Vet
// takes no context and runs without a cancel function.
func (m *Model) cancellable() bool { return m.cancel != nil }

func (m *Model) with(o Options) *Model {
	m.approval = o.Approval
	return m
}

type tab int

const (
	tabOverview   tab = iota // 1: what goes where, what needs the operator, last run
	tabComponents            // 2: component by runtime matrix, preview
	tabStatus                // 3: verdicts, diff, backups, adopt and install
	tabPlan                  // 4: check findings by gate, plan records
	tabSources               // 5: sources and pins, overrides, change review
)

// tabNames is in the GUI's sidebar order, so a number names the same
// screen in both interfaces.
var tabNames = []string{"Overview", "Components", "Status", "Plan & check", "Sources"}

// tabLabel is a tab as the tab bar shows it: its key and its name.
func tabLabel(t tab) string { return fmt.Sprintf("%d %s", int(t)+1, tabNames[t]) }

type overlay int

const (
	ovNone overlay = iota
	ovSave
	ovQuit
	ovUninstall
	ovDiscard
	ovHelp
	ovLog
	ovAdd
	ovVet
	ovPreset
)

// input is the one-line editor behind filters and inline edits. apply
// runs on Enter; with live set it also runs on every keystroke.
type input struct {
	active bool
	label  string
	buf    string
	live   bool
	apply  func(m *Model, v string)
}

// runDone carries a finished Run back into Update; the run itself
// executes in a tea.Cmd so the screen can show it is running.
type runDone struct {
	rep app.Report
	err error
}

// progressMsg is one progress line of the run numbered run: the phase
// that starts. A line of an earlier run is dropped.
type progressMsg struct {
	run  int
	line string
}

// Model is the root Bubble Tea model.
type Model struct {
	f        Facade
	w, h     int
	approval bool // the vet review may approve (Options.Approval)
	// send hands a message to the running program; nil in tests that
	// set their own (see runProgram)
	send   func(tea.Msg)
	runs   int      // the number of the latest run, for its progress lines
	phases []string // the progress lines of the running verb

	tab     tab
	focus   [5]int // focused pane per tab
	detail  bool   // detail pane full-width (narrow terminals, Plan & check)
	overlay overlay
	in      input
	scroll  int // detail or overlay scroll offset

	msg     string
	msgErr  bool
	lock    string             // repo lock as last observed: free, shared, exclusive, held
	running string             // verb in flight
	cancel  context.CancelFunc // ends the running verb's context
	ending  bool               // ctrl+c pressed; waiting for the verb to return
	ctrlC   bool               // ctrl+c pressed during a call with no cancel (nil cancel)
	report  *app.Report
	repErr  error

	afterSave string // what Save is for: "", a verb, "quit"
	updating  string // the one source an update moves; empty: every source
	saveFile  int
	pending   []app.FileDiff // Pending() as of opening the save overlay
	pendErr   error

	cache map[string][]string // rendered detail panes, dropped on every reload

	comps     []app.ComponentView
	rts       []app.RuntimeView
	recs      []app.RecordView
	finds     []app.FindingView
	planErr   string
	verdicts  []app.VerdictView
	overrides []app.OverrideView
	presets   []app.PresetView
	sources   []app.SourceView
	dirty     []string

	// Status tab
	stCur    int
	expanded map[string]bool
	okOpen   map[string]bool
	// compare is the backup generation the Status detail compares with
	// the installed file ("": installed vs plan). It is held by name, not
	// number: a backup taken since the pick shifts every number, and both
	// the pane and b must keep meaning the generation picked.
	compare string
	// addName is dotcrate add --name, the name the first browse starts with
	addName string

	// Components tab
	cType   app.ComponentType
	cCur    int
	cCol    int
	cFilter string
	ask     presetAsk // what the preset overlay asks

	// Plan & check tab
	fCur, rCur     int
	ownerF, kindF  string
	pFilter        string
	detailFinding  bool
	detailRecordAt string // the record's canonical line

	// Sources tab
	sCur, oCur, chCur int

	review string // source or change path open in the detail pane
	// reviewFromSource: review was opened from the source list, so Esc
	// returns there; a change-list path can also read "upstream/<name>".
	reviewFromSource bool

	// Overview tab
	ovCur    int    // the highlighted item of Needs you
	ovScroll int    // rows scrolled off the top on a short terminal
	ovFollow bool   // ovCur moved: the next draw scrolls it into view
	ovCurAt  [2]int // the rows of Needs you the highlighted item spans
	ovMore   int    // rows that did not fit when it was last drawn (overviewView sets it)

	vet     vetState // the vet review overlay
	add     addState // the add overlay
	lastAdd addState // the overlay as it was when Add started, for a retry
	added   int      // components the running or last add picked
	next    tea.Cmd  // a command an inline edit started, returned after the key
	initCmd tea.Cmd  // what Init starts (dotcrate add opens browsing)
}

// New builds the model and reads the session's current state.
func New(f Facade) *Model {
	m := &Model{
		f: f, w: 120, h: 40, lock: "free", cType: app.Skills,
		expanded: map[string]bool{}, okOpen: map[string]bool{},
	}
	m.reload()
	return m
}

// reload re-reads every view from the facade after a call changed it.
func (m *Model) reload() {
	m.comps = m.f.Components()
	m.rts = m.f.Runtimes()
	m.recs = m.f.Records()
	m.finds = m.f.Findings()
	m.planErr = m.f.PlanError()
	m.verdicts = m.f.Status()
	m.overrides = m.f.Overrides()
	m.presets = m.f.Presets()
	m.sources = m.f.Sources()
	m.dirty = m.f.Dirty()
	m.cache = map[string][]string{}
}

// Init asks the terminal for its background, so the palette can match
// it, and starts what the caller asked for (dotcrate add opens browsing).
func (m *Model) Init() tea.Cmd { return tea.Batch(tea.RequestBackgroundColor, m.initCmd) }

// say sets the footer message; fail sets it as an error, naming a lock
// holder per story 5.
func (m *Model) say(format string, args ...any) {
	m.msg, m.msgErr = fmt.Sprintf(format, args...), false
}

func (m *Model) fail(err error) {
	m.msgErr = true
	if errors.Is(err, app.ErrLocked) {
		m.lock = "held"
		m.msg = fmt.Sprintf("✗ %s. Nothing changed. Press the key again to retry.", errLine(err))
		return
	}
	m.msg = "✗ " + errLine(err)
}

// ok records that a facade call got its lock, so the top bar no longer
// reports a holder.
func (m *Model) ok() { m.lock = "free" }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.cache = map[string][]string{} // no cached pane outlives the width it was drawn for
		m.checkSeen()                   // a taller window can bring the end into view
	case tea.BackgroundColorMsg:
		setTheme(msg.IsDark())
		m.cache = map[string][]string{} // cached panes hold rendered colours
		m.vet.rows = nil                // and so do the review's wrapped rows
		return m, nil
	case browseDone:
		m.finishBrowse(msg)
		m.clampCursors()
		return m, nil
	case vetDone:
		m.finishVet(msg)
		return m, nil
	case progressMsg:
		if msg.run == m.runs && m.running != "" {
			m.phases = append(m.phases, msg.line)
		}
		return m, nil
	case runDone:
		cmd := m.finishRun(msg)
		m.clampCursors()
		return m, cmd
	case tea.KeyPressMsg:
		cmd := m.key(msg)
		m.clampCursors()
		m.checkSeen()
		return m, cmd
	}
	return m, nil
}

// clampCursors keeps every cursor on a row after the rows change: a
// reload, a fold, a filter. Keys act on the row the cursor shows.
func (m *Model) clampCursors() {
	clamp := func(c *int, n int) { *c = max(0, min(*c, n-1)) }
	clamp(&m.stCur, len(m.statusRows()))
	clamp(&m.cCur, len(m.shownComponents()))
	clamp(&m.fCur, len(m.finds))
	clamp(&m.rCur, len(m.shownRecords()))
	clamp(&m.sCur, len(m.sources))
	clamp(&m.oCur, len(m.overrides))
	clamp(&m.chCur, len(m.changes()))
	clamp(&m.ovCur, len(m.needs()))
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if m.running != "" {
		// the session is busy in the run's goroutine; quitting now would
		// orphan vendir, so ctrl+c cancels and the run returns first
		if s == "ctrl+c" && !m.ending {
			if !m.cancellable() { // Vet takes no context: it runs to its end
				m.ctrlC = true
				return nil
			}
			m.ending = true
			m.cancel()
		}
		return nil
	}
	if m.in.active {
		m.editKey(k)
		cmd := m.next
		m.next = nil
		return cmd
	}
	if m.overlay != ovNone {
		return m.overlayKey(s)
	}
	switch s {
	case "1", "2", "3", "4", "5":
		m.tab, m.detail, m.scroll = tab(s[0]-'1'), false, 0
		return nil
	case "tab", "shift+tab":
		n := panes(m.tab)
		d := 1
		if s == "shift+tab" {
			d = n - 1
		}
		m.focus[m.tab] = (m.focus[m.tab] + d) % n
		return nil
	case "q", "ctrl+c":
		if len(m.dirty) > 0 {
			m.overlay = ovQuit
			return nil
		}
		return tea.Quit
	case "?":
		m.overlay, m.scroll = ovHelp, 0
		return nil
	case "V":
		return m.startReview()
	case "w":
		return m.askSave("")
	case "i":
		return m.start("install")
	case "X":
		m.overlay = ovUninstall
		return nil
	case "U":
		m.updating = ""
		return m.start("update")
	case "D":
		if len(m.dirty) == 0 {
			m.say("Nothing staged to discard.")
			return nil
		}
		m.overlay = ovDiscard
		return nil
	case "c":
		if err := m.f.Refresh(); err != nil {
			m.fail(err)
			return nil
		}
		m.ok()
		m.reload()
		m.say("Rechecked: %s.", m.findingSummary())
		return nil
	case "/":
		m.startFilter()
		return nil
	case "esc":
		// a wide detail is a focused pane; leaving it returns to the list
		// it was opened from
		fromSource := m.tab == tabSources && m.review != "" && m.reviewFromSource && m.focus[tabSources] == 2
		if m.tab == tabStatus || m.tab == tabComponents || fromSource {
			m.focus[m.tab] = 0
		}
		m.detail, m.review, m.scroll = false, "", 0
		return nil
	}
	switch m.tab {
	case tabOverview:
		m.overviewKey(s)
	case tabStatus:
		m.statusKey(s)
	case tabComponents:
		m.componentsKey(s)
	case tabPlan:
		m.planKey(s)
	case tabSources:
		m.sourcesKey(s)
	}
	cmd := m.next // a key that started background work (v browses)
	m.next = nil
	return cmd
}

func panes(t tab) int {
	switch t {
	case tabOverview:
		return 1
	case tabPlan:
		return 2
	case tabSources:
		return 3
	}
	return 2
}

// openDetail shows the detail pane of a master-detail tab: focused
// beside the list on a wide terminal, full-width on a narrow one.
func (m *Model) openDetail(t tab) {
	m.scroll = 0
	if m.w >= wideAt {
		m.focus[t] = 1
		return
	}
	m.detail = true
}

// edit opens the one-line editor.
func (m *Model) edit(label, initial string, live bool, apply func(m *Model, v string)) {
	m.in = input{active: true, label: label, buf: initial, live: live, apply: apply}
}

func (m *Model) editKey(k tea.KeyPressMsg) {
	switch k.String() {
	case "esc":
		if m.in.live {
			m.in.apply(m, "")
		}
		m.in = input{}
		return
	case "enter":
		in := m.in
		m.in = input{}
		in.apply(m, in.buf)
		return
	case "backspace":
		if r := []rune(m.in.buf); len(r) > 0 {
			m.in.buf = string(r[:len(r)-1])
		}
	case "space":
		m.in.buf += " "
	default:
		if k.Text == "" {
			return
		}
		m.in.buf += k.Text
	}
	if m.in.live {
		m.in.apply(m, m.in.buf)
	}
}

func (m *Model) startFilter() {
	switch m.tab {
	case tabComponents:
		m.edit("filter", m.cFilter, true, func(m *Model, v string) { m.cFilter, m.cCur = v, 0 })
	case tabPlan:
		m.edit("filter", m.pFilter, true, func(m *Model, v string) { m.pFilter, m.rCur = v, 0 })
	default:
		m.say("This view has no filter.")
	}
}

// askSave opens the save overlay; after names what follows the save.
func (m *Model) askSave(after string) tea.Cmd {
	if len(m.dirty) == 0 {
		if after == "" {
			m.say("Nothing to save.")
			return nil
		}
		return m.start(after)
	}
	m.overlay, m.afterSave, m.saveFile, m.scroll = ovSave, after, 0, 0
	m.pending, m.pendErr = m.f.Pending()
	return nil
}

func (m *Model) save() bool {
	if err := m.f.Save(); err != nil {
		if errors.Is(err, app.ErrChangedOnDisk) {
			m.msgErr = true
			m.msg = fmt.Sprintf("✗ %s. Nothing was written. Press D to discard staged edits, then redo them.", errLine(err))
			return false
		}
		m.fail(err)
		return false
	}
	m.ok()
	saved := strings.Join(m.dirty, " and ")
	m.reload()
	m.say("Saved %s.", saved)
	return true
}

// start runs a verb in the background. With staged edits it opens the
// save overlay first (story 31); check and update need a saved config
// too, since Run reads the files.
func (m *Model) start(verb string) tea.Cmd {
	if len(m.dirty) > 0 {
		return m.askSave(verb)
	}
	m.running, m.overlay, m.scroll = verb, ovLog, 0
	m.report, m.repErr = nil, nil
	switch verb {
	case "update", "install": // install may fetch
		m.lock = "exclusive"
	default:
		m.lock = "shared"
	}
	f := m.f
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel, m.ending = cancel, false
	m.runs++
	m.phases = nil
	run, send := m.runs, m.send
	// progress runs on the command's goroutine with the repo lock held;
	// it only hands the line to the program
	progress := func(line string) {
		if send != nil {
			send(progressMsg{run, line})
		}
	}
	if source := m.updating; verb == "update" && source != "" {
		m.updating = ""
		return func() tea.Msg {
			defer cancel()
			rep, err := f.UpdateSource(ctx, source, progress)
			return runDone{rep, err}
		}
	}
	return func() tea.Msg {
		defer cancel()
		rep, err := f.RunProgress(ctx, verb, progress)
		return runDone{rep, err}
	}
}

func (m *Model) finishRun(d runDone) tea.Cmd {
	verb := m.running
	m.running, m.ending = "", false
	m.phases = nil
	m.lock = "free"
	m.report, m.repErr = &d.rep, d.err
	m.reload()
	if errors.Is(d.err, context.Canceled) {
		m.say("Cancelled %s. Nothing after the step it stopped in ran.", verb)
		return nil
	}
	if d.err != nil {
		if errors.Is(d.err, app.ErrLocked) {
			m.overlay = ovNone
		}
		if verb == "add" { // Add undoes a failed add, so the picks stay valid
			m.reopenAdd()
		}
		m.fail(d.err)
		if app.IsUnapproved(d.err) { // too long for the footer; the run log has it all
			m.msg = refusedMsg
		}
		return nil
	}
	m.lastAdd = addState{}
	m.say("%s", runTitle(verb, &d.rep, nil, m.verdicts, m.added))
	return nil
}

func (m *Model) overlayKey(s string) tea.Cmd {
	switch m.overlay {
	case ovVet:
		return m.vetKey(s)
	case ovAdd:
		return m.addKey(s)
	case ovPreset:
		m.presetKey(s)
	case ovSave:
		switch s {
		case "esc":
			m.overlay = ovNone
		case "tab":
			m.saveFile++
			m.scroll = 0
		case "j", "down":
			m.scroll++
		case "k", "up":
			m.scroll = max(0, m.scroll-1)
		case "enter":
			m.overlay = ovNone
			if !m.save() {
				return nil
			}
			switch m.afterSave {
			case "quit":
				return tea.Quit
			case "":
				return nil
			}
			return m.start(m.afterSave)
		}
	case ovQuit:
		switch s {
		case "s":
			return m.askSave("quit")
		case "d":
			return tea.Quit
		case "esc":
			m.overlay = ovNone
		}
	case ovUninstall:
		switch s {
		case "y":
			m.overlay = ovNone
			return m.start("uninstall")
		case "esc":
			m.overlay = ovNone
		}
	case ovDiscard:
		switch s {
		case "y":
			m.overlay = ovNone
			if err := m.f.Discard(); err != nil {
				m.fail(err)
				return nil
			}
			m.ok()
			m.reload()
			m.say("Discarded staged edits.")
		case "esc":
			m.overlay = ovNone
		}
	case ovHelp, ovLog:
		switch s {
		case "V": // after an install the gate refused
			if m.overlay == ovLog {
				return m.startReview()
			}
		case "esc", "q", "?":
			m.overlay = ovNone
		case "j", "down":
			m.scroll++
		case "k", "up":
			m.scroll = max(0, m.scroll-1)
		}
	}
	return nil
}

// move steps a cursor within n rows.
func move(cur *int, s string, n int) bool {
	switch s {
	case "j", "down":
		*cur = min(*cur+1, max(0, n-1))
	case "k", "up":
		*cur = max(*cur-1, 0)
	case "g", "home":
		*cur = 0
	case "G", "end":
		*cur = max(0, n-1)
	default:
		return false
	}
	return true
}

func (m *Model) findingSummary() string {
	var e, w int
	for _, f := range m.finds {
		if f.Level == "error" {
			e++
		} else {
			w++
		}
	}
	return fmt.Sprintf("%s, %s", textfmt.Plural(e, "error"), textfmt.Plural(w, "warning"))
}

// owners is the order verdicts and records group in: runtimes by name,
// then shared, then anything else.
func (m *Model) owners() []string {
	var out []string
	for _, rt := range m.rts {
		out = append(out, rt.Name)
	}
	out = append(out, "shared")
	for _, v := range m.verdicts {
		if !slices.Contains(out, v.Owner) {
			out = append(out, v.Owner)
		}
	}
	return out
}
