package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// reviewCommand is dotcrate review [<origin>/<name>] (ADR 0012). It goes through
// the facade, which takes the repo lock itself: shared while it shows a
// component, exclusive while it appends an approval, and none while the
// operator reads. It approves only on a terminal, after showing each
// component; off a terminal it shows and approves nothing, so no path
// approves content nobody saw.
func reviewCommand(key string, interactive bool) command {
	return func(cfg plan.Config, home string) error {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return err
		}
		return reviewRun(s, key, os.Stdin, os.Stdout, interactive)
	}
}

func reviewRun(s *app.Session, key string, in io.Reader, out io.Writer, interactive bool) error {
	views, err := s.Vet(key)
	if err != nil {
		return err
	}
	if len(views) == 0 {
		_, err := fmt.Fprintln(out, "nothing to review: every selected vendored component is approved")
		return err
	}
	w := &errWriter{w: out}
	answers := bufio.NewReader(in)
	left := 0
	for _, v := range views {
		printVet(w, v)
		if w.err != nil {
			return w.err
		}
		switch {
		case v.Refused != "":
			left++
			continue
		case v.Approved:
			w.printf("%s is already approved\n\n", textfmt.EscapeLine(v.Key))
			continue
		case !interactive:
			left++
			continue
		}
		w.printf("Approve %s (%s)? [y/N] ", textfmt.EscapeLine(v.Key), v.Type)
		line, err := answers.ReadString('\n')
		if err != nil && line == "" {
			w.printf("\n")
			return fmt.Errorf("no answer for %s: %w", textfmt.EscapeLine(v.Key), err)
		}
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			w.printf("%s not approved\n\n", textfmt.EscapeLine(v.Key))
			left++
			continue
		}
		if err := s.Approve(v.ID); err != nil {
			return err
		}
		w.printf("approved %s\n\n", textfmt.EscapeLine(v.Key))
	}
	switch {
	case left == 0:
		return nil
	case !interactive:
		return fmt.Errorf("%d component(s) not approved: dotcrate review approves only on a terminal, after showing each one", left)
	}
	return fmt.Errorf("%d component(s) not approved; install refuses them until they are", left)
}

// printVet writes what the operator reviews: where the component comes
// from, what the diff starts at, the content gates' findings, every
// changed file, and the digest an approval records.
func printVet(w *errWriter, v app.VetView) {
	w.printf("== %s (%s)", textfmt.EscapeLine(v.Key), v.Type)
	if v.Source != "" {
		w.printf(" from upstream/%s", textfmt.EscapeLine(v.Source))
	}
	w.printf("\n")
	if v.Refused != "" {
		w.printf("cannot be approved: %s\n\n", textfmt.EscapeLine(v.Refused))
		return
	}
	if v.Base == "" {
		w.printf("no approved snapshot of this component on this machine: showing every file\n")
	} else {
		w.printf("changes since snapshot %s, the newest this ledger approves\n", textfmt.EscapeLine(v.Base))
	}
	for _, f := range v.Findings {
		w.printf("%s\n", textfmt.EscapeLine(f.Level+"|"+f.Gate+"|"+f.Path+"|"+f.Message))
	}
	if len(v.Files) == 0 {
		w.printf("no file changed\n")
	}
	for _, f := range v.Files {
		w.printf("%s", f.Unified(3))
	}
	w.printf("digest %s\n", v.Digest)
}

// errWriter keeps the first write error, so a long report checks once.
// It escapes everything it writes: component names and content reach
// the terminal only as visible characters.
type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) printf(format string, args ...any) {
	if e.err == nil {
		_, e.err = io.WriteString(e.w, textfmt.Escape(fmt.Sprintf(format, args...)))
	}
}
