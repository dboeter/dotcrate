package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
)

// fake is an in-memory Facade. It records each call with its
// arguments, and a hook set for a method runs at the start of that
// method: it can return an error, block on a barrier, or panic.
type fake struct {
	fakeState

	mu    sync.Mutex
	calls []string
	args  map[string][]any
	hooks map[string]func() error

	pending  []app.FileDiff
	file     []byte
	found    app.SearchView
	diff     app.DiffView
	backups  []string
	written  string
	history  []app.HistoryView
	changed  bool
	browsed  app.BrowseView
	addLines []app.AddLine
	report   app.Report
	reviews  []app.VetView
	phases   []string // RunProgress sends these as progress lines
	// run, when set, is the whole of RunProgress, Browse and Add: it
	// gets the job's context.
	run func(ctx context.Context) error
}

func newFake() *fake {
	return &fake{args: map[string][]any{}, hooks: map[string]func() error{}}
}

// on sets the hook of a method.
func (f *fake) on(method string, hook func() error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hooks[method] = hook
}

// fails makes a method return err.
func (f *fake) fails(method string, err error) { f.on(method, func() error { return err }) }

// called reports how often a method ran.
func (f *fake) called(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == method {
			n++
		}
	}
	return n
}

// argsOf returns the arguments of a method's last call.
func (f *fake) argsOf(method string) []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.args[method]
}

func (f *fake) do(method string, args ...any) error {
	f.mu.Lock()
	f.calls = append(f.calls, method)
	f.args[method] = args
	hook := f.hooks[method]
	f.mu.Unlock()
	if hook != nil {
		return hook()
	}
	return nil
}

// Dirty is hooked like a call, so a test can make a job start's checks
// panic; its error is not used.
func (f *fake) Dirty() []string {
	f.mu.Lock()
	hook := f.hooks["Dirty"]
	f.mu.Unlock()
	if hook != nil {
		_ = hook()
	}
	return f.DirtyNames
}

func (f *fake) Pending() ([]app.FileDiff, error) { return f.pending, f.do("Pending") }

func (f *fake) Toggle(runtime string, typ app.ComponentType, name string, on bool) (app.Outcome, error) {
	return app.Outcome{}, f.do("Toggle", runtime, typ, name, on)
}

func (f *fake) SetList(runtime string, typ app.ComponentType, names []string) (app.Outcome, error) {
	return app.Outcome{}, f.do("SetList", runtime, typ, names)
}

func (f *fake) SetExclude(runtime string, typ app.ComponentType, exclude []string) (app.Outcome, error) {
	return app.Outcome{}, f.do("SetExclude", runtime, typ, exclude)
}

func (f *fake) TogglePreset(preset, name string, on bool) (app.Outcome, error) {
	return app.Outcome{}, f.do("TogglePreset", preset, name, on)
}

func (f *fake) ToggleOwn(runtime, name string, on bool) (app.Outcome, error) {
	return app.Outcome{}, f.do("ToggleOwn", runtime, name, on)
}

func (f *fake) UsePreset(runtime, preset string) (app.Outcome, error) {
	return app.Outcome{}, f.do("UsePreset", runtime, preset)
}

func (f *fake) SetTags(id string, tags []string) error { return f.do("SetTags", id, tags) }

func (f *fake) SetOverride(key, installed string) (app.Outcome, error) {
	return app.Outcome{}, f.do("SetOverride", key, installed)
}

func (f *fake) SetRef(source, ref string) error { return f.do("SetRef", source, ref) }
func (f *fake) Save() error                     { return f.do("Save") }
func (f *fake) Discard() error                  { return f.do("Discard") }
func (f *fake) Revert()                         { _ = f.do("Revert") }
func (f *fake) Refresh() error                  { return f.do("Refresh") }

func (f *fake) File(path string) ([]byte, error) { return f.file, f.do("File", path) }

func (f *fake) Search(_ context.Context, query string) (app.SearchView, error) {
	return f.found, f.do("Search", query)
}

func (f *fake) Diff(dest string) (app.DiffView, error) { return f.diff, f.do("Diff", dest) }

func (f *fake) Backups(dest string) ([]string, error) { return f.backups, f.do("Backups", dest) }

func (f *fake) BackupDiff(dest, generation string) (app.DiffView, error) {
	return f.diff, f.do("BackupDiff", dest, generation)
}

func (f *fake) UpstreamDiff(source string) (app.DiffView, error) {
	return f.diff, f.do("UpstreamDiff", source)
}

func (f *fake) Adopt(dest string) (string, error) { return f.written, f.do("Adopt", dest) }

func (f *fake) Restore(dest, generation string) (bool, error) {
	return f.changed, f.do("Restore", dest, generation)
}

func (f *fake) long(ctx context.Context, method string, args ...any) error {
	if err := f.do(method, args...); err != nil {
		return err
	}
	if f.run != nil {
		return f.run(ctx)
	}
	return nil
}

func (f *fake) Browse(ctx context.Context, url, ref string) (app.BrowseView, error) {
	return f.browsed, f.long(ctx, "Browse", url, ref)
}

func (f *fake) BrowseSource(ctx context.Context, source string) (app.BrowseView, error) {
	return f.browsed, f.long(ctx, "BrowseSource", source)
}

func (f *fake) PlanAdd(b app.BrowseView, name string, paths []string) ([]app.AddLine, error) {
	return f.addLines, f.do("PlanAdd", b, name, paths)
}

func (f *fake) Add(ctx context.Context, b app.BrowseView, name string, paths []string) (app.Report, error) {
	return f.report, f.long(ctx, "Add", b, name, paths)
}

// RunProgress sends the fake's phases as progress lines before the
// call's hook and run.
func (f *fake) RunProgress(ctx context.Context, verb string, progress func(line string)) (app.Report, error) {
	rep := f.report
	rep.Verb = verb
	for _, p := range f.phases {
		progress(p)
	}
	return rep, f.long(ctx, "RunProgress", verb)
}

func (f *fake) UpdateSource(ctx context.Context, source string, progress func(line string)) (app.Report, error) {
	rep := f.report
	rep.Verb = "update"
	for _, p := range f.phases {
		progress(p)
	}
	return rep, f.long(ctx, "UpdateSource", source)
}

func (f *fake) Vet(key string) ([]app.VetView, error) { return f.reviews, f.do("Vet", key) }
func (f *fake) Approve(id string) error               { return f.do("Approve", id) }

func (f *fake) RunInstall(ctx context.Context, planDigest string, progress func(line string)) (app.Report, error) {
	rep := f.report
	rep.Verb = "install"
	for _, p := range f.phases {
		progress(p)
	}
	return rep, f.long(ctx, "RunInstall", planDigest)
}

func (f *fake) CheckUpdates(ctx context.Context, sources []string, progress func(line string)) ([]app.UpdateView, error) {
	for _, p := range f.phases {
		progress(p)
	}
	return f.UpdateViews, f.long(ctx, "CheckUpdates", sources)
}

func (f *fake) ReviewUpdate(id, key string, typ app.ComponentType) (app.VetView, error) {
	var v app.VetView
	if len(f.reviews) > 0 {
		v = f.reviews[0]
	}
	return v, f.do("ReviewUpdate", id, key, typ)
}

func (f *fake) MarkReviewed(id string) error         { return f.do("MarkReviewed", id) }
func (f *fake) PostponeUpdate(id, note string) error { return f.do("PostponeUpdate", id, note) }

func (f *fake) ResumeUpdate(ctx context.Context, source string, _ func(line string)) ([]app.UpdateView, error) {
	return f.UpdateViews, f.long(ctx, "ResumeUpdate", source)
}

func (f *fake) StageRevision(ctx context.Context, source, id string, _ func(line string)) (app.UpdateView, error) {
	var v app.UpdateView
	if len(f.UpdateViews) > 0 {
		v = f.UpdateViews[0]
	}
	return v, f.long(ctx, "StageRevision", source, id)
}

func (f *fake) History(source string) ([]app.HistoryView, error) {
	return f.history, f.do("History", source)
}

func (f *fake) DiscardUpdate(id string) error { return f.do("DiscardUpdate", id) }

func (f *fake) CanApplyUpdate(id string) error {
	if err := f.do("CanApplyUpdate", id); err != nil {
		return err
	}
	for _, u := range f.UpdateViews {
		if u.ID != id || u.Result != app.UpdateAvailable {
			continue
		}
		if u.Stale {
			return app.ErrStaleUpdate
		}
		if len(u.Blockers) > 0 {
			return fmt.Errorf("%w:\n  %s", app.ErrUpdateBlocked, strings.Join(u.Blockers, "\n  "))
		}
		return nil
	}
	return app.ErrUnknownUpdate
}

func (f *fake) ApplyUpdate(ctx context.Context, id, note string, progress func(line string)) (app.Report, error) {
	rep := f.report
	rep.Verb = "apply-update"
	if note != "" {
		return rep, f.long(ctx, "ApplyUpdate", id, note)
	}
	return rep, f.long(ctx, "ApplyUpdate", id)
}

func (f *fake) Close() { _ = f.do("Close") }

var _ Facade = (*fake)(nil)

// barrier holds a facade call open: the hook reports that the call
// entered, then waits until the test opens the barrier.
type barrier struct {
	entered chan struct{}
	open    chan struct{}
	once    sync.Once
}

func newBarrier() *barrier {
	return &barrier{entered: make(chan struct{}, 8), open: make(chan struct{})}
}

func (b *barrier) hook() error {
	b.entered <- struct{}{}
	<-b.open
	return nil
}

// release opens the barrier; it is safe to call twice.
func (b *barrier) release() { b.once.Do(func() { close(b.open) }) }

// waitEntered waits until a call is held at the barrier.
func (b *barrier) waitEntered(t *testing.T) {
	t.Helper()
	select {
	case <-b.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no call reached the barrier")
	}
}
