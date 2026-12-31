package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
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
			next := hint{"dotcrate add", "lists your sources"}
			return screen{}, failure{screen{head: answer(stopped, "Your config has no source "+a.source), next: []hint{next}}, errors.New("no source " + a.source)}
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		snapshots := core.SnapshotDir(home, cfg.RepoRoot)
		var only []string
		if a.source != "" {
			only = []string{a.source}
		}
		rec := history.Start(cfg.RepoRoot, core.HistoryPath(home, cfg.RepoRoot), history.Update, a.note, only...)
		var report []fetch.Change
		if a.source == "" {
			report, err = fetch.UpdateContext(ctx, cfg.RepoRoot, snapshots)
		} else {
			report, err = fetch.UpdateSource(ctx, cfg.RepoRoot, snapshots, a.source, a.ref)
		}
		warnings := recorded(rec, err, a.note)
		s := updated(a.source, len(names), rec, report, a.verbose)
		s.add(warnings...)
		if err != nil {
			f := failure{explain(home, downloadFailed(home, err, a.verbose)), err}
			if errors.Is(err, fetch.ErrNoLock) {
				f.says.next = []hint{{"dotcrate update", "pins every source"}}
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

// updated shows each source that moved, with the components that changed.
func updated(source string, sources int, rec *history.Recorder, report []fetch.Change, verbose bool) screen {
	var s screen
	moved := rec.Records
	switch {
	case len(report) == 0 && len(moved) == 0 && source != "":
		s.head = answer(fine, source+" is up to date")
	case len(report) == 0 && len(moved) == 0 && sources == 1:
		s.head = answer(fine, "Your source is up to date")
	case len(report) == 0 && len(moved) == 0:
		s.head = answer(fine, "All "+plural(sources, "source")+" are up to date")
	case source != "":
		s.head = answer(fine, "Updated "+source)
	default:
		s.head = answer(fine, "Updated "+plural(len(moved), "source"))
		if n := len(moved); n < sources {
			s.head = answer(fine, fmt.Sprintf("Updated %d of %s", n, plural(sources, "source")))
		}
	}
	w := 0
	for _, r := range moved {
		w = max(w, width(plain(r.Source)))
	}
	for _, r := range moved {
		e := app.HistoryEntry{Kind: string(r.Kind), Outcome: string(r.Outcome), Ref: r.Ref, RefFrom: r.RefFrom, From: pinViews(r.From), To: pinViews(r.To)}
		block := []text{"  " + pad(plain(r.Source), w+3) + pinMove(e, verbose)}
		block = append(block, changedComponents(r.Components, verbose)...)
		if verbose {
			for _, c := range report {
				if strings.HasPrefix(c.Path, "upstream/"+r.Source+"/") {
					block = append(block, "      "+changeMark(c.Kind)+" "+plain(c.Path))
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

// changedComponents lists what a run changed in one source.
func changedComponents(comps []history.Component, verbose bool) []text {
	var out []text
	if verbose || len(comps) <= foldAbove {
		for _, c := range comps {
			out = append(out, "  "+changedComponent(c.ID, c.Change))
		}
		if len(comps) == 0 {
			out = append(out, dim("  no component changed"))
		}
		return out
	}
	var items []item
	for _, c := range comps {
		items = append(items, changedItem(c.ID, c.Change))
	}
	for _, what := range perChange(items) {
		out = append(out, "  "+what)
	}
	return append(out, dim("  dotcrate history -v names each of them"))
}

// recorded writes a run's history record. A history that cannot be written
// changes nothing about the run, so it is a warning.
func recorded(rec *history.Recorder, runErr error, note string) []text {
	n, err := rec.Finish(runErr)
	switch {
	case err != nil && runErr != nil && err.Error() == runErr.Error(): // that stops the command
	case err != nil:
		return []text{"  " + mark(attention) + " " + plain("This is not in the history: "+textfmt.EscapeError(err))}
	case n == 0 && note != "":
		return []text{"  " + mark(attention) + " " + "No source changed, so your reason is not kept"}
	}
	return nil
}
