package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// Report is what Run did: the change report of update or install, the
// findings of check, and the lines install or uninstall print (backups,
// drift left in place). Failed is set when the verb returned an error.
type Report struct {
	Verb     string
	Changes  []ChangeView
	Findings []FindingView
	Lines    []string
	Failed   bool
	// Unrecorded says why the source history does not hold this run, and
	// so not the reason given for it. Empty when it does, or when there
	// was nothing to record.
	Unrecorded string
}

// Errors counts the error-level findings in the report.
func (r Report) Errors() int {
	n := 0
	for _, f := range r.Findings {
		if f.Level == check.LevelError {
			n++
		}
	}
	return n
}

// Run runs one verb (update, check, install, uninstall) on the saved
// config with the CLI's semantics and locks: update and install (which
// may fetch) hold the repo lock exclusively, the rest shared; install
// and uninstall take the machine lock inside core. It refuses with
// ErrUnsaved while edits are staged. Afterwards the session re-reads
// the config.
func (s *Session) Run(verb string) (Report, error) {
	return s.RunContext(context.Background(), verb)
}

// RunContext is Run that can be cancelled: ending ctx stops vendir
// during update and install's fetch, and stops install before it applies.
// check, uninstall, and install's apply are local and run to the end;
// core keeps its install state consistent either way.
func (s *Session) RunContext(ctx context.Context, verb string) (Report, error) {
	return s.RunProgress(ctx, verb, nil)
}

// RunProgress is RunContext that reports each phase as it starts:
// within install "fetch" (only when upstream/ is out of sync), "check"
// and "install"; the one phase of any other verb. progress may be nil. It is called on the
// caller's goroutine with the repo lock held, so it must not block.
// Install and uninstall lines stay in the report: core returns them
// only when it finishes.
func (s *Session) RunProgress(ctx context.Context, verb string, progress func(line string)) (Report, error) {
	if progress == nil {
		progress = func(string) {}
	}
	rep := Report{Verb: verb}
	var acquire func(string) (func(), error)
	switch verb {
	case "update", "install":
		acquire = flock.Acquire
	case "check", "uninstall":
		acquire = flock.AcquireShared
	default:
		return rep, fmt.Errorf("unknown verb %q (want update, check, install, or uninstall)", verb)
	}
	return s.runSaved(acquire, rep, func(rep *Report) error { return s.run(ctx, verb, rep, progress) })
}

// UpdateSource is RunProgress("update") for one source: only that
// source's pins move (fetch.UpdateSource), every other pin and tree stays.
// A new ref goes through SetRef and Save first, like any manifest edit.
// The report's verb is "update"; progress gets that one phase.
func (s *Session) UpdateSource(ctx context.Context, source string, progress func(line string)) (Report, error) {
	if progress == nil {
		progress = func(string) {}
	}
	return s.runSaved(flock.Acquire, Report{Verb: "update"}, func(rep *Report) error {
		progress("update")
		rec := s.record(history.Update, "", source)
		return finish(rec, rep, s.sync(ctx, func(ctx context.Context, repoRoot, snapshots string) ([]fetch.Change, error) {
			return fetch.UpdateSource(ctx, repoRoot, snapshots, source, "")
		}, rep))
	})
}

// runSaved runs fn on the saved config holding the repo lock acquire
// takes, then re-reads the config. It refuses with ErrUnsaved while edits
// are staged, and marks the report failed when fn fails.
func (s *Session) runSaved(acquire func(string) (func(), error), rep Report, fn func(rep *Report) error) (Report, error) {
	if len(s.Dirty()) > 0 {
		return rep, ErrUnsaved
	}
	var runErr error
	err := s.withLock(acquire, func() error {
		runErr = fn(&rep)
		return s.reload()
	})
	if runErr != nil {
		rep.Failed = true
		return rep, runErr
	}
	return rep, err
}

func (s *Session) run(ctx context.Context, verb string, rep *Report, progress func(string)) error {
	cfg := plan.Config{RepoRoot: s.repo}
	switch verb {
	case "update":
		progress(verb)
		rec := s.record(history.Update, "")
		return finish(rec, rep, s.sync(ctx, fetch.UpdateContext, rep))
	case "check":
		progress(verb)
		findings, err := check.Run(cfg, s.home)
		return s.report(findings, err, rep)
	case "uninstall":
		progress(verb)
		records, err := plan.Compose(cfg, s.home)
		if err != nil {
			return err
		}
		lines, err := core.ApplyUninstall(cfg, s.home, records)
		rep.Lines = append(rep.Lines, lines...)
		return err
	}
	return s.install(ctx, rep, progress, "")
}

// install fetches when upstream/ is out of sync, checks the selected
// components, then gates and applies as the CLI does. A non-empty want
// is the PlanDigest the caller previewed: a plan that differs from it
// is refused before the gate and before any runtime mutation.
func (s *Session) install(ctx context.Context, rep *Report, progress func(string), want string) error {
	cfg := plan.Config{RepoRoot: s.repo}
	if _, err := cfg.LoadInstall(); err != nil {
		return err // before the fetch, which writes upstream/
	}
	var rec *history.Recorder
	changes, _, err := fetch.ForInstall(ctx, s.repo, core.SnapshotDir(s.home, s.repo), func(stale []string) {
		progress("fetch")
		rec = s.record(history.Fetch, "", stale...)
	})
	if rec != nil {
		err = finish(rec, rep, err)
	}
	for _, c := range changes {
		rep.Changes = append(rep.Changes, ChangeView{Kind: c.Kind, Path: c.Path, Old: c.Old, New: c.New})
	}
	if err != nil {
		return err
	}
	progress("check")
	findings, err := check.ForInstall(cfg, s.home)
	if err := s.report(findings, err, rep); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	progress("install")
	records, err := plan.Compose(cfg, s.home)
	if err != nil {
		return err
	}
	if want != "" {
		if err := core.Validate(cfg, s.home, records); err != nil {
			return err
		}
		verdicts, err := core.Status(cfg, s.home, records)
		if err != nil {
			return err
		}
		if planDigest(cfg, records, verdicts) != want {
			return ErrPlanChanged
		}
	}
	if err := vet.Gate(cfg); err != nil {
		return err
	}
	notes := adapters.InstallNotes(s.home)
	lines, err := core.ApplyInstall(cfg, s.home, records)
	rep.Lines = append(rep.Lines, lines...)
	for _, n := range notes() {
		rep.Lines = append(rep.Lines, n.String())
	}
	return err
}

func (s *Session) sync(ctx context.Context, fn func(ctx context.Context, repoRoot, snapshots string) ([]fetch.Change, error), rep *Report) error {
	changes, err := fn(ctx, s.repo, core.SnapshotDir(s.home, s.repo))
	for _, c := range changes {
		rep.Changes = append(rep.Changes, ChangeView{Kind: c.Kind, Path: c.Path, Old: c.Old, New: c.New})
	}
	return err
}

// report adds check's findings to rep and fails when one is an error.
func (s *Session) report(findings []check.Finding, err error, rep *Report) error {
	if err != nil {
		return err
	}
	rep.Findings = findingViews(findings)
	if slices.ContainsFunc(findings, func(f check.Finding) bool { return f.Level == check.LevelError }) {
		return errors.New("check failed")
	}
	return nil
}

// managed returns the staged plan's record for dest, and whether dest is
// planned or stated (STALE) at all; the diff and backup views read only
// such destinations.
func (s *Session) managed(dest string) (plan.Record, bool, error) {
	dest = filepath.Clean(dest)
	for _, r := range s.records {
		if filepath.Clean(r.Destination) == dest {
			return r, true, nil
		}
	}
	for _, v := range s.verdicts {
		if v.Destination == dest {
			return plan.Record{}, false, nil
		}
	}
	return plan.Record{}, false, fmt.Errorf("%s is not a managed destination", dest)
}

// isSettingsFile reports whether dest's verdicts are per owned path.
func (s *Session) isSettingsFile(dest string) bool {
	return slices.ContainsFunc(s.verdicts, func(v core.Verdict) bool {
		return v.Destination == filepath.Clean(dest) && v.Key != ""
	})
}

// mergeRecords is every staged merge record of dest: they share it.
func (s *Session) mergeRecords(dest string) []plan.Record {
	var out []plan.Record
	for _, r := range s.records {
		if r.Kind == plan.KindMerge && filepath.Clean(r.Destination) == filepath.Clean(dest) {
			out = append(out, r)
		}
	}
	return out
}

// Diff compares the installed file at dest (old) with what the staged
// plan renders there (new). A STALE destination has no new side; an
// existing seed reads as unchanged, since install leaves it alone; a
// settings file shows what the merge would leave there.
func (s *Session) Diff(dest string) (DiffView, error) {
	r, planned, err := s.managed(dest)
	if err != nil {
		return DiffView{}, err
	}
	cur, err := readInstalled(dest)
	if err != nil {
		return DiffView{}, err
	}
	v := DiffView{New: "rendered"}
	if cur != nil {
		v.Old = "installed"
	}
	var want []byte
	if planned {
		switch {
		case r.Kind == plan.KindSeed && cur != nil:
			want = cur // install never overwrites an existing seed: it is user-owned
		case r.Kind == plan.KindSeed:
			want, err = os.ReadFile(r.Source)
		case r.Kind == plan.KindMerge:
			want, err = core.MergePreview(s.cfg(), s.home, dest, s.mergeRecords(dest))
		default:
			want, err = core.Render(s.cfg(), r)
		}
		if err != nil {
			return DiffView{}, err
		}
	} else if s.isSettingsFile(dest) {
		// a dropped settings file loses only its owned keys
		if want, err = core.MergePreview(s.cfg(), s.home, dest, nil); err != nil {
			return DiffView{}, err
		}
		planned = true
	} else {
		v.New = ""
	}
	v.Files = []FileDiff{diffFile(dest, cur, want, cur != nil, planned)}
	return v, nil
}

// readInstalled is the file at dest, or nil when there is none.
func readInstalled(dest string) ([]byte, error) {
	data, err := core.ReadInstalled(dest)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// Backups lists dest's backup generations, oldest first, by name (a UTC
// timestamp).
func (s *Session) Backups(dest string) ([]string, error) {
	if _, _, err := s.managed(dest); err != nil {
		return nil, err
	}
	paths, err := core.Backups(s.home, dest)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = filepath.Base(p)
	}
	return out, nil
}

// BackupDiff compares one backup generation of dest (old) with the
// installed file (new).
func (s *Session) BackupDiff(dest, generation string) (DiffView, error) {
	if _, _, err := s.managed(dest); err != nil {
		return DiffView{}, err
	}
	paths, err := core.Backups(s.home, dest)
	if err != nil {
		return DiffView{}, err
	}
	i := slices.IndexFunc(paths, func(p string) bool { return filepath.Base(p) == generation })
	if i < 0 {
		return DiffView{}, fmt.Errorf("%s has no backup generation %q", dest, generation)
	}
	old, err := os.ReadFile(paths[i])
	if err != nil {
		return DiffView{}, err
	}
	cur, err := readInstalled(dest)
	if err != nil {
		return DiffView{}, err
	}
	v := DiffView{Old: generation}
	if cur != nil {
		v.New = "installed"
	}
	v.Files = []FileDiff{diffFile(dest, old, cur, true, cur != nil)}
	return v, nil
}

// UpstreamDiff compares source's newest snapshot (old: the tree before
// the last update or install fetch that changed it) with upstream/<source>/ now,
// so a change can be reviewed without git. With no snapshot, Old is
// empty and every file reads as added. Paths are relative to the
// source's directory.
func (s *Session) UpstreamDiff(source string) (DiffView, error) {
	if !slices.ContainsFunc(s.sources, func(src manifest.Source) bool { return src.Name == source }) {
		return DiffView{}, fmt.Errorf("sources.yml declares no source %q", source)
	}
	v := DiffView{New: "upstream/" + source}
	err := s.withLock(flock.AcquireShared, func() error {
		snap, ok, err := fetch.LatestSnapshot(core.SnapshotDir(s.home, s.repo), source)
		if err != nil {
			return err
		}
		old := map[string][]byte{}
		if ok {
			v.Old = filepath.Base(snap)
			if old, err = fetch.ReadTree(snap); err != nil {
				return err
			}
		}
		cur, err := fetch.ReadTree(filepath.Join(s.repo, "upstream", source))
		if err != nil {
			return err
		}
		v.Files = diffTrees(old, cur)
		return nil
	})
	return v, err
}
