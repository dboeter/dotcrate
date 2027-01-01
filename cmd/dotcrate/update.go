package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// updateArgs is dotcrate update's command line: update [<source>] [--ref R]
// [--note N].
type updateArgs struct {
	source, ref, note string
	verbose           bool
}

func parseUpdate(args []string, _ bool) (invocation, error) {
	a, err := readUpdateArgs(args)
	return invocation{part: a.source != "", run: updateCommand(a)}, err
}

func readUpdateArgs(args []string) (updateArgs, error) {
	var a updateArgs
	f := newFlags("update")
	f.StringVar(&a.ref, "ref", "", "")
	f.StringVar(&a.note, "note", "", "")
	source, err := f.parse(args, "one source")
	if err == nil && source == "" && a.ref != "" {
		err = f.misuse("--ref needs a source")
	}
	a.source, a.verbose = source, f.verbose
	return a, err
}

// updateCommand is dotcrate update: it moves every pin, or with a source only
// that source's (after writing the ref into its entries), and says which
// components that changed. The note is the operator's reason, kept with the
// outcome in the source history, which holds a failed run too. Ctrl-C stops
// vendir and returns, so a --ref the sync did not apply is put back in
// sources.yml.
func updateCommand(a updateArgs) command {
	return withRepoLock(func(cfg plan.Config, home string) (screen, error) {
		if _, err := history.CleanNote(a.note); err != nil {
			return screen{}, err
		}
		names, err := manifest.LoadSourceNames(cfg.RepoRoot)
		if err != nil {
			return screen{}, err
		}
		if len(names) == 0 && a.source == "" {
			return screen{head: answer(fine, "No sources to update yet"), otherwise: []hint{borrowHint}}, nil
		}
		if a.source != "" && !slices.Contains(names, a.source) {
			return screen{}, failure{noSource(a.source), errors.New("no source " + a.source)}
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		snapshots := core.SnapshotDir(home, cfg.RepoRoot)
		var only []string
		if a.source != "" {
			only = []string{a.source}
		}
		rec := history.Start(cfg.RepoRoot, core.HistoryPath(home, cfg.RepoRoot), history.Update, a.note, only...)
		gone := undeclared(cfg, a.verbose)
		var report []fetch.Change
		if a.source == "" {
			report, err = fetch.UpdateContext(ctx, cfg.RepoRoot, snapshots)
		} else {
			report, err = fetch.UpdateSource(ctx, cfg.RepoRoot, snapshots, a.source, a.ref)
		}
		gone = takenOut(cfg.RepoRoot, gone)
		warnings := recorded(rec, err, a.note, gone)
		s := updated(a.source, names, gone, rec, report, a.verbose)
		s.add(warnings...)
		if err != nil {
			f := failure{explain(home, downloadFailed(home, err, a.verbose)), err}
			if errors.Is(err, fetch.ErrNoLock) {
				f.says = screen{head: answer(stopped, "Nothing updated, "+manifest.LockName+" is missing"), next: []hint{{"dotcrate update", "pins every source"}}}
			}
			if len(report) > 0 { // it stopped after it had changed something
				f.says.add(dim("  What changed before that"))
				f.says.blocks = append(f.says.blocks, s.blocks...)
			} else {
				f.says.add(warnings...)
			}
			return screen{}, f
		}
		return s, nil
	})
}

// changedSource is a source that a run moved or removed.
type changedSource struct {
	name  string
	says  text // what became of it
	comps []text
	files []text // for -v
}

// updated shows each source that moved, with the components that changed, and
// those that went. names are the sources in sources.yml.
func updated(source string, names []string, gone []changedSource, rec *history.Recorder, report []fetch.Change, verbose bool) screen {
	moved := map[string]bool{} // also when the history has no entry for it
	files := map[string][]text{}
	for _, c := range report {
		name, _, isFile := strings.Cut(strings.TrimPrefix(c.Path, "upstream/"), "/")
		if !slices.Contains(names, name) {
			continue
		}
		moved[name] = true
		if verbose && isFile && c.Kind != fetch.ChangePin {
			files[name] = append(files[name], changeMark(c.Kind)+" "+plain(c.Path))
		}
	}
	var all []changedSource
	for _, r := range rec.Records {
		moved[r.Source] = true
		e := app.HistoryEntry{Kind: string(r.Kind), Outcome: string(r.Outcome), Ref: r.Ref, RefFrom: r.RefFrom, From: pinViews(r.From), To: pinViews(r.To)}
		all = append(all, changedSource{r.Source, pinMove(e, verbose), changedComponents(r.Components, verbose), files[r.Source]})
	}
	s := screen{head: answer(fine, updatedHead(source, len(names), len(moved), gone))}
	s.blocks = blocksOf(append(all, gone...))
	for _, c := range report {
		if c.Kind == fetch.ChangeNoSnapshot {
			s.add("  " + mark(attention) + " " + plain(strings.TrimPrefix(c.Path, "upstream/")+": its old files were not kept, so the review shows every file"))
		}
	}
	return s
}

func updatedHead(source string, sources, moved int, gone []changedSource) string {
	out := "Updated " + plural(moved, "source")
	switch {
	case moved == 0 && len(gone) > 0:
		return "Removed " + namesOf(gone)
	case moved == 0 && source != "":
		return source + " is up to date"
	case moved == 0 && sources == 1:
		return "Your source is up to date"
	case moved == 0:
		return "All " + plural(sources, "source") + " are up to date"
	case source != "":
		out = "Updated " + source
	case moved < sources:
		out = fmt.Sprintf("Updated %d of %s", moved, plural(sources, "source"))
	}
	return out + andRemoved(gone)
}

func namesOf(sources []changedSource) string {
	var names []string
	for _, c := range sources {
		names = append(names, c.name)
	}
	return some(names, "source")
}

// andRemoved ends the answer of a run that also took out the sources gone.
func andRemoved(gone []changedSource) string {
	if len(gone) == 0 {
		return ""
	}
	return ", removed " + namesOf(gone)
}

// blocksOf is a block for each of sources, with their names lined up.
func blocksOf(sources []changedSource) [][]text {
	w := 0
	for _, c := range sources {
		w = max(w, width(plain(c.name)))
	}
	var out [][]text
	for _, c := range sources {
		block := append([]text{"  " + pad(plain(c.name), w+3) + c.says}, c.comps...)
		for _, f := range c.files {
			block = append(block, "      "+f)
		}
		out = append(out, block)
	}
	return out
}

// here are the sources in dotcrate.lock and in upstream/, whatever sources.yml
// says. The lock comes first.
func here(repo string) (locked, all []string) {
	locked, _ = manifest.LoadLockNames(repo) // the run fails on what cannot be read
	all = slices.Clone(locked)
	dirs, _ := os.ReadDir(filepath.Join(repo, "upstream"))
	for _, d := range dirs {
		if d.IsDir() && !slices.Contains(all, d.Name()) {
			all = append(all, d.Name())
		}
	}
	return locked, all
}

// undeclared are the sources that are here while sources.yml does not have them,
// in the words for when a run has taken them out. Each sync of all sources does.
func undeclared(cfg plan.Config, verbose bool) []changedSource {
	locked, all := here(cfg.RepoRoot)
	declared, err := manifest.LoadSourceNames(cfg.RepoRoot)
	all = slices.DeleteFunc(all, func(name string) bool { return slices.Contains(declared, name) })
	if err != nil || len(all) == 0 {
		return nil
	}
	at, _ := manifest.LoadLockPins(cfg.RepoRoot)
	comps, _ := cfg.Discover()
	slices.Sort(all)
	var out []changedSource
	for _, name := range all {
		says := "not in sources.yml"
		if slices.Contains(locked, name) {
			says = "no longer in sources.yml"
		}
		var was []app.PinView
		for _, p := range slices.Sorted(maps.Keys(at)) {
			if path := strings.TrimPrefix(p, "upstream/"); path == name || strings.HasPrefix(path, name+"/") {
				was = append(was, app.PinView{Path: path, SHA: at[p]})
			}
		}
		if len(was) > 0 {
			says += ", was at " + pins(was, verbose)
		}
		c := changedSource{name: name, says: dim(says)}
		var had []history.Component
		for _, h := range comps {
			if h.Origin == name {
				had = append(had, history.Component{ID: h.Type.Dir() + "/" + h.Key(), Change: fetch.ChangeRemoved})
			}
		}
		c.comps, _ = componentRows(had, verbose)
		if verbose {
			files, _ := fetch.TreeHashes(cfg.RepoRoot, name)
			for _, f := range slices.Sorted(maps.Keys(files)) {
				c.files = append(c.files, changeMark(fetch.ChangeRemoved)+" "+plain("upstream/"+name+"/"+f))
			}
		}
		out = append(out, c)
	}
	return out
}

// takenOut are those of sources that are here no longer.
func takenOut(repo string, sources []changedSource) []changedSource {
	_, left := here(repo)
	return slices.DeleteFunc(sources, func(c changedSource) bool { return slices.Contains(left, c.name) })
}

// changedComponents lists what a run changed in one source.
func changedComponents(comps []history.Component, verbose bool) []text {
	rows, counted := componentRows(comps, verbose)
	switch {
	case counted:
		return append(rows, dim("  dotcrate history -v names each of them"))
	case len(rows) == 0:
		return []text{dim("  no component changed")}
	}
	return rows
}

// componentRows is a row for each of comps, or a count of them when they are many.
func componentRows(comps []history.Component, verbose bool) (rows []text, counted bool) {
	if verbose || len(comps) <= foldAbove {
		for _, c := range comps {
			rows = append(rows, "  "+changedComponent(c.ID, c.Change))
		}
		return rows, false
	}
	var items []item
	for _, c := range comps {
		items = append(items, changedItem(c.ID, c.Change))
	}
	for _, what := range perChange(items) {
		rows = append(rows, "  "+what)
	}
	return rows, true
}

// recorded writes a run's history record. A history that cannot be written
// changes nothing about the run, so it is a warning. It has no entry for the
// sources gone.
func recorded(rec *history.Recorder, runErr error, note string, gone []changedSource) []text {
	n, err := rec.Finish(runErr)
	switch {
	case err != nil && runErr != nil && err.Error() == runErr.Error(): // that stops the command
	case err != nil:
		return []text{"  " + mark(attention) + " " + plain("This is not in the history: "+textfmt.EscapeError(err))}
	case n == 0 && note != "" && len(gone) > 0:
		return []text{"  " + mark(attention) + " " + "The history has no entry for that, so your reason is not kept"}
	case n == 0 && note != "":
		return []text{"  " + mark(attention) + " " + "No source changed, so your reason is not kept"}
	}
	return nil
}
