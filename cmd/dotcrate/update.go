package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/components"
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
		had, _ := cfg.Discover() // it only names what goes with a source
		var report []fetch.Change
		if a.source == "" {
			report, err = fetch.UpdateContext(ctx, cfg.RepoRoot, snapshots)
		} else {
			report, err = fetch.UpdateSource(ctx, cfg.RepoRoot, snapshots, a.source, a.ref)
		}
		warnings := recorded(rec, err, a.note, report)
		s := updated(a.source, names, had, rec, report, a.verbose)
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

// changedSource is a source that an update moved or removed.
type changedSource struct {
	name  string
	says  text // what became of it
	comps []text
}

// updated shows each source that moved or went, with the components that
// changed. names are those in sources.yml, and had is what there was before.
func updated(source string, names []string, had []components.Component, rec *history.Recorder, report []fetch.Change, verbose bool) screen {
	var all []changedSource
	for _, r := range rec.Records {
		e := app.HistoryEntry{Kind: string(r.Kind), Outcome: string(r.Outcome), Ref: r.Ref, RefFrom: r.RefFrom, From: pinViews(r.From), To: pinViews(r.To)}
		all = append(all, changedSource{r.Source, pinMove(e, verbose), changedComponents(r.Components, verbose)})
	}
	gone := takenOut(names, had, report, verbose)
	all = append(all, gone...)
	s := screen{head: answer(fine, updatedHead(source, len(names), len(rec.Records), gone, len(report) == 0))}
	w := 0
	for _, c := range all {
		w = max(w, width(plain(c.name)))
	}
	for _, c := range all {
		block := append([]text{"  " + pad(plain(c.name), w+3) + c.says}, c.comps...)
		if verbose {
			for _, f := range report {
				if strings.HasPrefix(f.Path, "upstream/"+c.name+"/") && f.Kind != fetch.ChangePin {
					block = append(block, "      "+changeMark(f.Kind)+" "+plain(f.Path))
				}
			}
		}
		s.add(block...)
	}
	for _, c := range report {
		if c.Kind == fetch.ChangeNoSnapshot {
			s.add("  " + mark(attention) + " " + plain(strings.TrimPrefix(c.Path, "upstream/")+": its old files were not kept, so the review shows every file"))
		}
	}
	return s
}

func updatedHead(source string, sources, moved int, gone []changedSource, nothing bool) string {
	var names []string
	for _, c := range gone {
		names = append(names, c.name)
	}
	switch {
	case nothing && moved == 0 && source != "":
		return source + " is up to date"
	case nothing && moved == 0 && sources == 1:
		return "Your source is up to date"
	case nothing && moved == 0:
		return "All " + plural(sources, "source") + " are up to date"
	case source != "":
		return "Updated " + source
	case moved == 0 && len(gone) > 0:
		return "Removed " + some(names, "source")
	}
	out := "Updated " + plural(moved, "source")
	if moved < sources {
		out = fmt.Sprintf("Updated %d of %s", moved, plural(sources, "source"))
	}
	if len(gone) > 0 {
		out += ", removed " + some(names, "source")
	}
	return out
}

// takenOut are the sources that an update took out of upstream/ and the lock,
// since they are not in names. had holds the components they had.
func takenOut(names []string, had []components.Component, report []fetch.Change, verbose bool) []changedSource {
	was := map[string][]app.PinView{}
	for _, c := range report {
		at := strings.TrimPrefix(c.Path, "upstream/")
		name, _, _ := strings.Cut(at, "/")
		if slices.Contains(names, name) {
			continue
		}
		commits := was[name]
		if c.Kind == fetch.ChangePin {
			commits = append(commits, app.PinView{Path: at, SHA: c.Old})
		}
		was[name] = commits
	}
	var out []changedSource
	for _, name := range slices.Sorted(maps.Keys(was)) {
		c := changedSource{name: name, says: dim("no longer in sources.yml")}
		if len(was[name]) > 0 {
			c.says = dim("no longer in sources.yml, was at " + pins(was[name], verbose))
		}
		var comps []history.Component
		for _, h := range had {
			if h.Origin == name {
				comps = append(comps, history.Component{ID: h.Type.Dir() + "/" + h.Key(), Change: fetch.ChangeRemoved})
			}
		}
		c.comps, _ = componentRows(comps, verbose)
		out = append(out, c)
	}
	return out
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
// changes nothing about the run, so it is a warning. report is what the run did:
// the history has no entry for a source that went.
func recorded(rec *history.Recorder, runErr error, note string, report []fetch.Change) []text {
	n, err := rec.Finish(runErr)
	switch {
	case err != nil && runErr != nil && err.Error() == runErr.Error(): // that stops the command
	case err != nil:
		return []text{"  " + mark(attention) + " " + plain("This is not in the history: "+textfmt.EscapeError(err))}
	case n == 0 && note != "" && len(report) > 0:
		return []text{"  " + mark(attention) + " " + "The history has no entry for that, so your reason is not kept"}
	case n == 0 && note != "":
		return []text{"  " + mark(attention) + " " + "No source changed, so your reason is not kept"}
	}
	return nil
}
