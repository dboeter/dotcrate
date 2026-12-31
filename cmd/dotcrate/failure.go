package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// failure is an error with the screen that words it.
type failure struct {
	says screen
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

// misuse is a command line that dotcrate does not understand.
func misuse(words string, next hint) error {
	return failure{screen{head: answer(stopped, words), next: []hint{next}}, errors.New(words)}
}

// explain is the screen of an error. One that no command worded shows its
// own text: the first line as the answer, the others below it.
func explain(home string, err error) screen {
	if f := (failure{}); errors.As(err, &f) {
		return f.says
	}
	words := shortened(home, textfmt.EscapeError(err))
	if e := (*fetch.SyncError)(nil); errors.As(err, &e) {
		s := screen{head: answer(stopped, "The download failed")}
		s.add(errorLines(words)...)
		return s
	}
	first, rest, _ := strings.Cut(words, "\n")
	s := screen{head: answer(stopped, first)}
	if rest != "" {
		s.add(errorLines(rest)...)
	}
	return s
}

// cause is the first line of err, and the others. The record of the plan that
// it is about stays out: it is long, and the path in the reason says it.
func cause(home string, err error) (first string, rest []text) {
	if r := (*core.RecordError)(nil); errors.As(err, &r) {
		err = r.Err
	}
	first, more, _ := strings.Cut(shortened(home, textfmt.EscapeError(err)), "\n")
	if _, why, ok := strings.Cut(first, ": "); ok && strings.HasPrefix(first, "prune ") { // it names the path again
		first = why
	}
	if more != "" {
		rest = errorLines(more)
	}
	return first, rest
}

func errorLines(s string) []text {
	var out []text
	for _, l := range strings.Split(s, "\n") {
		out = append(out, "  "+plain(strings.TrimPrefix(l, "  ")))
	}
	return out
}

// noConfig says where dotcrate looked for a config.
func noConfig(err error, home, userConfig string) error {
	next := []hint{{"dotcrate init", ""}}
	if errors.Is(err, configdir.ErrNone) {
		at := tilde(home, filepath.Join(userConfig, configdir.Name))
		return failure{screen{head: answer(stopped, "No config in this folder or in "+at), next: next}, err}
	}
	s := explain(home, err)
	s.next = next
	return failure{s, err}
}
