package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/plan"
)

func parseReview(args []string, interactive bool) (invocation, error) {
	f := newFlags("review")
	key, err := f.parse(args, "one component")
	return invocation{part: key != "", run: reviewCommand(key, interactive, f.verbose)}, err
}

// reviewCommand is dotcrate review [<type>/<name>] (ADR 0012). It goes through
// the facade, which takes the repo lock itself: shared while it shows a
// component, exclusive while it appends an approval, and none while the
// operator reads. It approves only on a terminal, after showing each
// component; off a terminal it shows and approves nothing, so no path
// approves content nobody saw.
func reviewCommand(key string, interactive, verbose bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		return reviewRun(s, key, os.Stdin, printer{os.Stdout, takesColor(os.Stdout)}, interactive, verbose)
	}
}

// printer writes a review as it goes, and keeps the first write error, so
// that nothing is approved which was not shown.
type printer struct {
	w     io.Writer
	color bool
}

func (p printer) print(t text) error {
	out := string(t)
	if !p.color {
		out = ansi.Strip(out)
	}
	_, err := io.WriteString(p.w, out)
	return err
}

func (p printer) lines(ls []text) error {
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(string(l) + "\n")
	}
	return p.print(text(b.String()))
}

func reviewRun(s *app.Session, key string, in io.Reader, out printer, interactive, verbose bool) (screen, error) {
	views, names, err := vetViews(s, key)
	if err != nil {
		return screen{}, err
	}
	if len(views) == 0 {
		return screen{head: answer(fine, nothingToReview(s))}, nil
	}
	answers := bufio.NewReader(in)
	approved, left := 0, 0
	for i, v := range views {
		if i > 0 {
			if err := out.print("\n"); err != nil {
				return screen{}, err
			}
		}
		if err := out.lines(vetScreen(names[i], v, verbose).lines()); err != nil {
			return screen{}, err
		}
		if v.Approved {
			continue
		}
		if v.Refused != "" || !interactive {
			left++
			continue
		}
		if err := out.print("\nApprove " + plain(names[i]) + "? " + dim("[y/N]") + " "); err != nil {
			return screen{}, err
		}
		line, err := answers.ReadString('\n')
		if err != nil && line == "" {
			_ = out.print("\n")
			return screen{}, fmt.Errorf("no answer for %s: %w", names[i], err)
		}
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			left++
			continue
		}
		if err := s.Approve(v.ID); err != nil {
			return screen{}, err
		}
		approved++
	}
	if err := out.print("\n"); err != nil {
		return screen{}, err
	}
	return reviewed(s, approved, left, interactive)
}

// reviewed is the end of a review. It fails while something is left that
// it showed, since install refuses that.
func reviewed(s *app.Session, approved, left int, interactive bool) (screen, error) {
	if left > 0 {
		words := plural(left, "component") + " not approved, install refuses " + agree(left, "it", "them")
		if !interactive {
			words = plural(left, "component") + " to approve, which takes a terminal and your yes"
		}
		return screen{head: answer(attention, words), next: []hint{{"dotcrate review", ""}}}, errReported
	}
	waiting := 0
	for _, n := range s.Needs() {
		if n.Kind == app.NeedReview {
			waiting = n.Count
		}
	}
	switch {
	case approved == 0:
		return screen{head: answer(fine, "Approved already")}, nil
	case waiting > 0:
		return screen{head: answer(fine, "Approved, "+plural(waiting, "component")+" left to review"), next: []hint{{"dotcrate review", ""}}}, nil
	}
	return screen{head: answer(fine, "Approved, nothing left to review")}, nil
}

func nothingToReview(s *app.Session) string {
	n := 0
	for _, c := range s.Components() {
		if c.Vendored && c.Selected {
			n++
		}
	}
	switch n {
	case 0:
		return "Nothing to review, no runtime selects a borrowed component"
	case 1:
		return "Nothing to review, your borrowed component is approved"
	}
	return "Nothing to review, all " + plural(n, "borrowed component") + " are approved"
}

// vetViews finds what to review, and how the other commands name it: by its
// type and installed name. key can be that name, or origin/name.
func vetViews(s *app.Session, key string) (views []app.VetView, names []string, err error) {
	installed, asked := map[string]string{}, key
	var typ app.ComponentType
	found, own := key == "", false
	for _, c := range s.Components() {
		name := string(c.Type) + "/" + c.Installed
		installed[string(c.Type)+"/"+c.Origin+"/"+c.Name] = name
		if !found && (key == c.Origin+"/"+c.Name || key == name) {
			found, own = true, !c.Vendored
			if key == name {
				typ = c.Type
			}
			key = c.Origin + "/" + c.Name
		}
	}
	switch {
	case !found:
		err := fmt.Errorf("no component %s", key)
		return nil, nil, failure{screen{head: answer(stopped, "Your config has no component "+key), next: []hint{{"dotcrate status -v", "names them all"}}}, err}
	case own:
		return nil, nil, failure{screen{head: answer(stopped, asked+" is your own, only what you borrowed is reviewed")}, fmt.Errorf("%s is not vendored", key)}
	}
	all, err := s.Vet(key)
	for _, v := range all {
		if typ == "" || v.Type == typ {
			views = append(views, v)
			names = append(names, installed[string(v.Type)+"/"+v.Key])
		}
	}
	return views, names, err
}

// vetScreen is what the operator reads before an approval: whose the
// component is, what the checks found in it, and every change.
func vetScreen(name string, v app.VetView, verbose bool) screen {
	about := map[bool]string{true: "changed since you approved it", false: "shown in full"}[v.Base != ""]
	switch {
	case v.Refused != "":
		about = "cannot be approved"
	case v.Approved:
		about = "approved already"
	}
	s := screen{head: bold(name) + "   " + dim(v.Source+", "+about)}
	if v.Refused != "" {
		s.head = mark(stopped) + " " + s.head
		s.add("  " + plain(v.Refused))
		return s
	}
	var found []text
	for _, f := range v.Findings {
		m := attention
		if f.Level == check.LevelError {
			m = stopped
		}
		found = append(found, "  "+mark(m)+" "+plain(filepath.Base(f.Path))+"   "+dim(f.Message))
	}
	s.add(found...)
	for _, f := range v.Files {
		s.add(diff(f)...)
	}
	if len(v.Files) == 0 {
		s.add(dim("  No file changed"))
	}
	if verbose {
		since := "nothing, no approved copy of it is on this computer"
		if v.Base != "" {
			since = v.BaseLabel
		}
		s.add(dim("  digest          "+v.Digest), dim("  compared with   "+since))
	}
	return s
}

// diff shows every changed line of a file, with three lines around each. A
// new file has only new lines, so they need no mark.
func diff(f app.FileDiff) []text {
	out := []text{"  " + dim(f.Path)}
	switch f.Change {
	case "added":
		out[0] = "  " + mark(added) + " " + dim(f.Path)
	case "removed":
		out[0] = "  " + mark(gone) + " " + dim(f.Path)
	}
	for _, n := range f.BinaryNotes() {
		out = append(out, "    "+plain(n))
	}
	for i, h := range f.Hunks(3) {
		if f.Change == "changed" && (i > 0 || h.NewStart > 1) {
			out = append(out, dim(fmt.Sprintf("    line %d", h.NewStart)))
		}
		for _, l := range h.Lines {
			shown := l.Text
			switch {
			case l.EOL == "\r\n":
				shown += "\u240d" // so that a change of the line ending alone shows
			case l.EOL == "" && f.Change == "changed":
				shown += "  (no line break after this)"
			}
			switch {
			case l.Op == '-':
				out = append(out, "  "+content("31", "- "+shown))
			case l.Op == '+' && f.Change != "added":
				out = append(out, "  "+content("32", "+ "+shown))
			case shown == "":
				out = append(out, "")
			default:
				out = append(out, "    "+content("", shown))
			}
		}
	}
	return out
}
