package ui

import (
	"context"

	"github.com/dboeter/dotcrate/internal/app"
)

// Facade is the part of *app.Session the server calls. It is declared
// here, on the consumer side, so tests can substitute a fake. A Session
// is not safe for concurrent use: the server makes every call under its
// session mutex.
type Facade interface {
	stateReader
	Pending() ([]app.FileDiff, error)
	Toggle(runtime string, typ app.ComponentType, name string, on bool) (app.Outcome, error)
	SetList(runtime string, typ app.ComponentType, names []string) (app.Outcome, error)
	SetExclude(runtime string, typ app.ComponentType, exclude []string) (app.Outcome, error)
	TogglePreset(preset, name string, on bool) (app.Outcome, error)
	ToggleOwn(runtime, name string, on bool) (app.Outcome, error)
	UsePreset(runtime, preset string) (app.Outcome, error)
	SetOverride(key, installed string) (app.Outcome, error)
	SetRef(source, ref string) error
	SetTags(id string, tags []string) error
	Save() error
	Discard() error
	Revert()
	Refresh() error
	File(path string) ([]byte, error)
	Search(ctx context.Context, query string) (app.SearchView, error)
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
	RunProgress(ctx context.Context, verb string, progress func(line string)) (app.Report, error)
	UpdateSource(ctx context.Context, source string, progress func(line string)) (app.Report, error)
	Vet(key string) ([]app.VetView, error)
	Approve(id string) error
	RunInstall(ctx context.Context, planDigest string, progress func(line string)) (app.Report, error)
	CheckUpdates(ctx context.Context, sources []string, progress func(line string)) ([]app.UpdateView, error)
	ReviewUpdate(id, key string, typ app.ComponentType) (app.VetView, error)
	MarkReviewed(id string) error
	DiscardUpdate(id string) error
	PostponeUpdate(id, note string) error
	ResumeUpdate(ctx context.Context, source string, progress func(line string)) ([]app.UpdateView, error)
	StageRevision(ctx context.Context, source, id string, progress func(line string)) (app.UpdateView, error)
	History(source string) ([]app.HistoryView, error)
	CanApplyUpdate(id string) error
	ApplyUpdate(ctx context.Context, id, note string, progress func(line string)) (app.Report, error)
	// Close removes what the session keeps outside the config (staged
	// updates); Serve calls it once every call has returned.
	Close()
}

var _ Facade = (*app.Session)(nil)
