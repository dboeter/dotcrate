package main

import (
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/tui"
)

// runTUI is tui.Run; a test replaces it to see the options dotcrate passes.
var runTUI = tui.Run

func parseTUI(args []string, interactive bool) (invocation, error) {
	_, err := newFlags("tui").parse(args, "")
	return invocation{run: tuiCommand(interactive)}, err
}

// tuiCommand opens the TUI. Unlike every other verb it is not wrapped
// in a repo lock: the facade takes the lock per call, so an idle TUI
// never blocks dotcrate in another terminal (TUI spec story 4). The vet
// review approves only when dotcrate was started on a terminal.
func tuiCommand(interactive bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		fetch.NoPrompts()
		return screen{}, runTUI(s, tui.Options{Approval: interactive})
	}
}
