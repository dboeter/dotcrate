package main

import (
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

func TestNextFor(t *testing.T) {
	review := app.Need{Kind: app.NeedReview, Count: 2, Text: "2 vendored components await approval", Command: "dotcrate review"}
	drift := app.Need{Kind: app.NeedDrift, Count: 1, Text: "1 installed file differs from the plan: 1 missing", Command: "dotcrate install"}
	check := app.Need{Kind: app.NeedCheck, Count: 1, Text: "1 check error blocks install", Command: "dotcrate check"}
	plan := app.Need{Kind: app.NeedPlan, Count: 1, Text: "The staged config does not compose"}
	unpinned := app.Need{Kind: app.NeedUnpinned, Count: 1, Text: "1 source is not pinned", Command: "dotcrate update"}
	cases := []struct {
		name  string
		verb  string
		arg   string
		needs []app.Need
		want  string
	}{
		{"nothing to do", "status", "", nil, ""},
		{"most urgent first", "add", "", []app.Need{review, drift}, "next: dotcrate review (2 vendored components await approval)"},
		{"drift after status", "status", "", []app.Need{drift}, "next: dotcrate install (1 installed file differs from the plan: 1 missing)"},
		// naming the verb just run sends the operator in a circle; its own
		// output already says what is wrong
		{"same verb", "check", "", []app.Need{check, review}, ""},
		// install and add print check's findings, or an error that names
		// the fix (dotcrate update), themselves
		{"check after install", "install", "", []app.Need{check, review}, ""},
		{"check after add", "add", "", []app.Need{check, review}, ""},
		{"check after status", "status", "", []app.Need{check, review}, ""},
		// a dry run applied nothing, so install is still the next step
		{"drift after dry run", "install", "--dry-run", []app.Need{drift}, "next: dotcrate install (1 installed file differs from the plan: 1 missing)"},
		// a need no command does was already printed as the verb's error
		{"no command", "install", "", []app.Need{plan, drift}, ""},
		{"bare update", "update", "", []app.Need{unpinned}, ""},
		// one source updated; another is still unpinned
		{"update of one source", "update", "src-a", []app.Need{unpinned}, "next: dotcrate update (1 source is not pinned)"},
	}
	for _, c := range cases {
		if got := nextFor(c.verb, c.arg, c.needs); got != c.want {
			t.Errorf("%s: nextFor(%q) = %q, want %q", c.name, c.verb, got, c.want)
		}
	}
}

// route hands the dry run's flag on as arg, so the next-step line can
// still name dotcrate install after it.
func TestDryRunCanSuggestInstall(t *testing.T) {
	for _, args := range [][]string{{"dotcrate", "install", "--dry-run"}, {"dotcrate", "install", "--dry-run", "--explain"}} {
		_, verb, arg, _ := route(args, false)
		if verb != "install" || arg == "" {
			t.Errorf("route(%q) = verb %q, arg %q: nextFor would hide dotcrate install", args, verb, arg)
		}
	}
}
