package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/dboeter/dotcrate/internal/plan"
)

// do runs one command line off a terminal and returns what a person sees of
// it, stdout and then stderr, without the colors. dotcrate review prints
// what it shows on the way itself: capture os.Stdout for that part.
func do(cfg plan.Config, home string, args ...string) (string, error) {
	inv, err := route(args, false)
	if err != nil {
		return seen(explain("", err)), err
	}
	if inv.run == nil {
		return seen(inv.says), nil
	}
	s, err := inv.on(cfg, home)
	out := seen(s)
	if err != nil && !errors.Is(err, errReported) {
		out += seen(explain("", err))
	}
	return out, err
}

// outputOf is do for a command of which only the words count.
func outputOf(cfg plan.Config, home string, args ...string) string {
	out, _ := do(cfg, home, args...)
	return out
}

// seen is s as show prints it without colors.
func seen(s screen) string {
	var b strings.Builder
	for _, l := range s.lines() {
		b.WriteString(ansi.Strip(string(l)) + "\n")
	}
	return b.String()
}

// mustDo is do for a command that must succeed.
func mustDo(t *testing.T, cfg plan.Config, home string, args ...string) string {
	t.Helper()
	out, err := do(cfg, home, args...)
	if err != nil {
		t.Fatalf("dotcrate %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// mustSay compares all that a person sees with want, which has slashes in
// its paths.
func mustSay(t *testing.T, what, got, want string) {
	t.Helper()
	if got, want = filepath.ToSlash(got), filepath.ToSlash(want); got != want {
		t.Errorf("%s says\n%s\nwant\n%s", what, got, want)
	}
}

// mustHave checks that out holds each of want, which has slashes in its paths.
func mustHave(t *testing.T, what, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(filepath.ToSlash(out), filepath.ToSlash(w)) {
			t.Errorf("%s lacks %q:\n%s", what, w, out)
		}
	}
}
