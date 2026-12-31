package main

import (
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

func TestNextFor(t *testing.T) {
	review := app.Need{Kind: app.NeedReview, Count: 2, Command: "dotcrate review"}
	drift := app.Need{Kind: app.NeedDrift, Count: 1, Command: "dotcrate install"}
	links := app.Need{Kind: app.NeedDrift, Count: 1, Command: "dotcrate import"}
	check := app.Need{Kind: app.NeedCheck, Count: 1, Command: "dotcrate check"}
	plan := app.Need{Kind: app.NeedPlan, Count: 1}
	unpinned := app.Need{Kind: app.NeedUnpinned, Count: 1, Command: "dotcrate update"}
	for _, c := range []struct {
		name  string
		verb  string
		part  bool
		needs []app.Need
		want  hint
	}{
		{"nothing to do", "status", false, nil, hint{}},
		{"most urgent first", "add", true, []app.Need{review, drift}, hint{"dotcrate review", ""}},
		{"drift after status", "status", false, []app.Need{drift}, hint{"dotcrate install", ""}},
		// the output of these two does not show what is left to do
		{"after check", "check", false, []app.Need{review}, hint{"dotcrate review", "2 components wait for your approval"}},
		{"after history", "history", false, []app.Need{drift}, hint{"dotcrate install", "1 installed file differs from the config"}},
		// install does not write through a link
		{"a link", "status", false, []app.Need{links}, hint{"dotcrate import", whoseLinks}},
		// naming the verb just run sends the operator in a circle; its own
		// output already says what is wrong
		{"same verb", "check", false, []app.Need{check, review}, hint{}},
		// these show the errors themselves
		{"check after install", "install", false, []app.Need{check, review}, hint{}},
		{"check after add", "add", true, []app.Need{check, review}, hint{}},
		{"check after status", "status", false, []app.Need{check, review}, hint{}},
		{"an error that a command solves", "status", false, []app.Need{check, unpinned}, hint{"dotcrate update", ""}},
		{"check after review", "review", false, []app.Need{check, review}, hint{"dotcrate check", ""}},
		// a dry run applied nothing, so install is still the next step
		{"drift after dry run", "install", true, []app.Need{drift}, hint{"dotcrate install", ""}},
		// a need no command does was already printed as the verb's error
		{"no command", "install", false, []app.Need{plan, drift}, hint{}},
		{"bare update", "update", false, []app.Need{unpinned}, hint{}},
		// one source updated; another is still unpinned
		{"update of one source", "update", true, []app.Need{unpinned}, hint{"dotcrate update", ""}},
	} {
		if got := nextFor(c.verb, c.part, c.needs); got != c.want {
			t.Errorf("%s: nextFor(%q) = %+v, want %+v", c.name, c.verb, got, c.want)
		}
	}
}

// What did not do all it can still leaves room for the same verb.
func TestPartialVerbsCanSuggestThemselves(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"install", "--dry-run"}, true},
		{[]string{"install", "--dry-run", "-v"}, true},
		{[]string{"install"}, false},
		{[]string{"update", "acme"}, true},
		{[]string{"update"}, false},
		{[]string{"review", "skills/tdd"}, true},
		{[]string{"review"}, false},
	} {
		inv, err := route(c.args, false)
		if err != nil || inv.part != c.want {
			t.Errorf("route(%q): part %v, %v; want %v", c.args, inv.part, err, c.want)
		}
	}
}
