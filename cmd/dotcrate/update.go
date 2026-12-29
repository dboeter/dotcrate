package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// updateCommand is dotcrate update: it moves every pin, or with a source only
// that source's (after writing ref into its entries), and prints the
// change report. note is the operator's reason, kept with the outcome in
// the source history, which holds a failed run too. Ctrl-C stops vendir and returns, so a --ref the sync
// did not apply is put back in sources.yml.
func updateCommand(source, ref, note string) command {
	return func(cfg plan.Config, home string) error {
		if _, err := history.CleanNote(note); err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		snapshots := core.SnapshotDir(home, cfg.RepoRoot)
		var only []string
		if source != "" {
			only = []string{source}
		}
		rec := history.Start(cfg.RepoRoot, core.HistoryPath(home, cfg.RepoRoot), history.Update, note, only...)
		var report []fetch.Change
		var err error
		if source == "" {
			report, err = fetch.UpdateContext(ctx, cfg.RepoRoot, snapshots)
		} else {
			report, err = fetch.UpdateSource(ctx, cfg.RepoRoot, snapshots, source, ref)
		}
		for _, c := range report {
			fmt.Println(textfmt.EscapeLine(c.String()))
		}
		finishRecord(rec, err, note)
		return err
	}
}

// finishRecord writes a run's history record. A history that cannot be
// written changes nothing about the run, so it is a warning.
func finishRecord(rec *history.Recorder, runErr error, note string) {
	n, err := rec.Finish(runErr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: not recorded in the source history: "+textfmt.Escape(err.Error()))
	} else if n == 0 && note != "" {
		fmt.Fprintln(os.Stderr, "note: no source changed, so the reason was not recorded")
	}
}

// parseUpdate reads dotcrate update's arguments: an optional source, and
// --ref, which needs one, and --note.
func parseUpdate(args []string) (source, ref, note string, err error) {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&ref, "ref", "", "")
	fs.StringVar(&note, "note", "", "")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return "", "", "", err
		}
		if fs.NArg() == 0 {
			break
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
	switch {
	case len(rest) > 1:
		return "", "", "", errors.New("takes one source")
	case len(rest) == 1:
		source = rest[0]
	}
	if source == "" && ref != "" {
		return "", "", "", errors.New("--ref needs a source")
	}
	return source, ref, note, nil
}
