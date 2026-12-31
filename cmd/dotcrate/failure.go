package main

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/history"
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
	if e := (*core.StateError)(nil); errors.As(err, &e) {
		why, _, _ := strings.Cut(e.Err.Error(), "; ") // and then what to do
		s := screen{head: answer(stopped, tilde(home, e.Path)+" cannot be used, "+why), next: []hint{{"dotcrate install", ""}}}
		s.add("  It says what DotCrate placed. Move it away, and an install makes a new one")
		return s
	}
	first, rest, _ := strings.Cut(shortened(home, withoutPassword(textfmt.EscapeError(err))), "\n")
	first, next := cutCommand(first)
	s := screen{head: answer(stopped, first), next: next}
	if rest != "" {
		s.add(errorLines(rest)...)
	}
	return s
}

// lastCommand is what the facade and core end an error with, when a command
// solves it. The other interfaces have no other place for that.
var lastCommand = regexp.MustCompile(`; (?:re-)?run (dotcrate [a-z]+)(?: first| again)?$`)

// cutCommand is words without that command, and the command as the next step.
func cutCommand(words string) (string, []hint) {
	at := lastCommand.FindStringSubmatchIndex(words)
	if at == nil {
		return words, nil
	}
	return words[:at[0]], []hint{{words[at[2]:at[3]], ""}}
}

// noSource says that the config has no source called name.
func noSource(name string) screen {
	return screen{head: answer(stopped, "Your config has no source "+name), next: []hint{{"dotcrate add", "lists your sources"}}}
}

// downloadFailed words a run of vendir that failed: why, what git said about
// which source, and what else went wrong after it. verbose shows all that vendir
// printed, which starts with the config. Another error stays as it is.
func downloadFailed(home string, err error, verbose bool) error {
	e := (*fetch.SyncError)(nil)
	if !errors.As(err, &e) {
		return err
	}
	head := "The download failed"
	_, after, _ := strings.Cut(err.Error(), e.Error())
	if rest, undone := strings.CutSuffix(after, "; nothing was added"); undone {
		head, after = "Nothing added, the download failed", rest
	}
	if why := history.Why(e); why != "" {
		head += ", " + why
	}
	s := screen{head: answer(stopped, head)}
	switch source, said := e.Said(); {
	case verbose:
		s.add(errorLines(withoutPassword(shortened(home, textfmt.EscapeError(e))))...)
	case len(said) == 0:
		s.add("  " + plain("vendir sync: "+e.Err.Error()))
	default:
		s.addReason(home, source, said)
	}
	for l := range strings.Lines(after) { // the output of a second run is marked
		l = strings.TrimSpace(strings.TrimPrefix(l, ";"))
		if first, ok := strings.CutSuffix(l, "vendir sync: "+e.Err.Error()); ok { // that stopped both
			l = strings.TrimSuffix(strings.TrimSuffix(first, "fetch: "), ": ")
		}
		l = withoutPassword(shortened(home, l))
		switch {
		case l == "":
		case !strings.HasPrefix(l, "|"):
			s.add("  " + mark(attention) + " " + plain(sentence(l)))
		case verbose:
			last := len(s.blocks) - 1
			s.blocks[last] = append(s.blocks[last], "  "+plain(l))
		}
	}
	if !verbose && len(e.Output) > 0 {
		s.add(dim("  -v shows all that vendir printed"))
	}
	return failure{s, err}
}

// addReason shows what git or vendir said of source, if it named one.
func (s *screen) addReason(home, source string, said []string) {
	var rows []row
	var lines []text
	for i, l := range said {
		r := row{what: plain(source), where: plain(withoutPassword(shortened(home, l)))}
		if i > 0 {
			r.what = ""
		}
		rows, lines = append(rows, r), append(lines, "  | "+r.where)
	}
	if source == "" {
		s.add(lines...)
	} else {
		s.add(table(rows, false)...)
	}
	s.add(signIn(said)...)
}

// signIn explains what git says of a repository that it needs a login for.
func signIn(said []string) []text {
	if !slices.ContainsFunc(said, asksLogin.MatchString) {
		return nil
	}
	return []text{"  It is not there, or it is private and git cannot sign in"}
}

var asksLogin = regexp.MustCompile("could not read (Username|Password)")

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
