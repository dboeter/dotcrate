package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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
		out, err := reviewRun(s, key, os.Stdin, printer{os.Stdout, takesColor(os.Stdout)}, interactive, verbose)
		if err != nil && !errors.Is(err, errReported) && !errors.As(err, new(failure)) {
			err = refusePlan(cfg, home, "Nothing reviewed, ", err, verbose)
		}
		return out, err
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
	views, err := vetViews(s, key, nil)
	if config, waits := known(s); len(waits) > 0 && !errors.Is(err, errOwn) {
		left := len(views) > 0 || err != nil // to review or to solve, as the config is here
		if key == "" {
			views, err = vetViews(s, key, waits)
		}
		views = slices.DeleteFunc(views, func(v toReview) bool { return !v.Approved && slices.Contains(waits, v.Source) })
		if len(views) == 0 && (err == nil || key != "") { // what was asked for can be in there
			return notYet(s, config, waits, left, err)
		}
	}
	if err != nil {
		return screen{}, err
	}
	if len(views) == 0 {
		return screen{head: nothingToReview(s)}, nil
	}
	answers := bufio.NewReader(in)
	end := reviewEnd{shown: len(views), interactive: interactive}
	over := false // what comes after the end of the input is only counted
	for i, v := range views {
		if over {
			end.unasked(v)
			continue
		}
		if i > 0 {
			if err := out.print("\n"); err != nil {
				return screen{}, err
			}
		}
		if over, err = end.review(s, v, answers, out, verbose); err != nil {
			return screen{}, err
		}
	}
	if err := out.print("\n"); err != nil {
		return screen{}, err
	}
	if len(end.left)+len(end.refused) > 0 {
		return end.unfinished(), errReported
	}
	return end.finished(s), nil
}

// review shows v and asks about it. ended is the end of the input.
func (r *reviewEnd) review(s *app.Session, v toReview, answers *bufio.Reader, out printer, verbose bool) (ended bool, err error) {
	if err := out.lines(vetScreen(v.name, v.VetView, verbose).lines()); err != nil {
		return false, err
	}
	if v.Approved || v.Refused != "" || !r.interactive {
		r.unasked(v)
		return false, nil
	}
	yes, ended, err := ask(v.name, answers, out)
	switch {
	case err != nil:
		return false, err
	case !yes:
		r.left = append(r.left, v)
		return ended, nil
	}
	if err := s.Approve(v.ID); err != nil {
		return false, err
	}
	r.approved++
	return ended, nil
}

// ask asks whether to approve name. ended is the end of the input, as by Ctrl-D.
func ask(name string, answers *bufio.Reader, out printer) (yes, ended bool, err error) {
	if err := out.print("\nApprove " + plain(name) + "? " + dim("[y/N]") + " "); err != nil {
		return false, false, err
	}
	line, rerr := answers.ReadString('\n')
	if rerr != nil && line == "" {
		return false, true, out.print("\n")
	}
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes", false, nil
}

// toReview is a component that a review shows.
type toReview struct {
	app.VetView
	name     string // as the other commands name it: its type and installed name
	selected bool   // by a runtime, so that install waits for it
}

// selected names those of list that install waits for.
func selected(list []toReview) []string {
	var out []string
	for _, v := range list {
		if v.selected {
			out = append(out, v.name)
		}
	}
	return out
}

// reviewEnd is how a review went.
type reviewEnd struct {
	shown, approved int
	left            []toReview // what nobody approved
	refused         []toReview // what can never be approved
	interactive     bool
}

// unasked counts a component that nobody was asked about.
func (r *reviewEnd) unasked(v toReview) {
	switch {
	case v.Approved:
	case v.Refused != "":
		r.refused = append(r.refused, v)
	default:
		r.left = append(r.left, v)
	}
}

// unfinished says what is left of what the review showed. Install refuses
// that, unless no runtime selects it. Another review does not help with a
// component that can never be approved.
func (r reviewEnd) unfinished() screen {
	refused := selected(r.refused)
	n := len(refused)
	wayOut := ", leave " + agree(n, "it", "them") + " out in install.yml or fix " + agree(n, "it", "them") + " in " + agree(n, "its", "their") + " source"
	if len(r.left) == 0 {
		if n == 0 {
			return r.stopsNothing()
		}
		which := some(refused, "component")
		if r.shown == 1 {
			which = "it"
		}
		s := screen{head: answer(stopped, "Install refuses "+which+wayOut), next: []hint{}}
		switch {
		case r.approved == 1:
			s.add("  The other one is approved")
		case r.approved > 1:
			s.add("  " + plain(fmt.Sprintf("The other %d are approved", r.approved)))
		}
		return s
	}
	s := screen{head: answer(attention, r.whatIsLeft()), next: []hint{{"dotcrate review", ""}}}
	if len(selected(r.left)) == 0 { // a review of everything passes over it
		s.next[0].command += " " + word(r.left[0].name, "<component>")
	}
	if n > 0 {
		s.add("  " + mark(stopped) + " " + plain(some(refused, "component")+" cannot be approved"+wayOut))
	}
	return s
}

// stopsNothing is the end when no runtime selects what cannot be approved.
func (r reviewEnd) stopsNothing() screen {
	var names []string
	for _, v := range r.refused {
		names = append(names, v.name)
	}
	which := some(names, "component")
	if r.shown == 1 {
		which = "it"
	}
	if r.approved == 0 {
		return screen{head: answer(attention, "No runtime selects "+which+", so that stops no install")}
	}
	s := screen{head: answer(attention, "Approved "+plural(r.approved, "component")+", "+which+" cannot be approved")}
	s.add("  " + plain("No runtime selects "+agree(len(names), "it", "them")+", so that stops no install"))
	return s
}

func (r reviewEnd) whatIsLeft() string {
	n := len(r.left)
	if !r.interactive {
		return plural(n, "component") + " to approve, which takes a terminal and your yes"
	}
	words, and := plural(n, "component")+" not approved", ", "
	if r.approved > 0 {
		words, and = fmt.Sprintf("Approved %s, %d %s left", plural(r.approved, "component"), n, agree(n, "is", "are")), " and "
	}
	switch waits := selected(r.left); len(waits) {
	case 0:
		return words
	case n:
		return words + and + "install refuses " + agree(n, "it", "them")
	default:
		return words + and + "install refuses " + some(waits, "component")
	}
}

// finished says what waits for a review after one that left nothing.
func (r reviewEnd) finished(s *app.Session) screen {
	config, away := known(s)
	switch waiting := toApprove(config); {
	case r.approved == 0:
		return screen{head: answer(fine, "Approved already")}
	case waiting > 0:
		return screen{head: answer(fine, "Approved, "+plural(waiting, "component")+" left to review"), next: []hint{{"dotcrate review", ""}}}
	}
	if len(away) > 0 { // what those have can need a review
		return screen{head: answer(fine, "Approved")}
	}
	return screen{head: answer(fine, "Approved, nothing left to review")}
}

// notYet says that it is too early for a review, since a source is not fetched.
// It fails when err does, or when something is left to review.
func notYet(s *app.Session, config app.ConfigView, sources []string, left bool, err error) (screen, error) {
	next := nextAfter(invocation{verb: "review"}, s.ConfigDir(), s.Home())
	if first := fetchesFirst(config, sources); len(first) > 0 && toApprove(config) > 0 { // another component can be approved, but not what was asked for
		next = []hint{fetchHint(s, first)}
	}
	if err != nil {
		return screen{}, failure{screen{head: answer(stopped, "Nothing to review yet"), next: next}, err}
	}
	if left {
		err = errReported
	}
	return screen{head: answer(attention, "Nothing to review yet"), next: next}, err
}

func nothingToReview(s *app.Session) text {
	n := 0
	for _, c := range s.Components() {
		if c.Vendored && c.Selected {
			n++
		}
	}
	switch n {
	case 0:
		return answer(fine, "Nothing to review, no runtime selects a borrowed component")
	case 1:
		return answer(fine, "Nothing to review, your borrowed component is approved")
	}
	return answer(fine, "Nothing to review, all "+plural(n, "borrowed component")+" are approved")
}

// errOwn: a review is about what is borrowed.
var errOwn = errors.New("not vendored")

// vetViews finds what to review. key is the type and installed name of a
// component, or origin/name, which a skill and an agent definition can share.
// Without a key it is what waits for a review, but for what waits brought.
func vetViews(s *app.Session, key string, waits []string) ([]toReview, error) {
	known, asked := map[string]toReview{}, key
	var typ app.ComponentType
	found, own := key == "", false
	for _, c := range s.Components() {
		name := string(c.Type) + "/" + c.Installed
		known[string(c.Type)+"/"+c.Origin+"/"+c.Name] = toReview{name: name, selected: c.Selected}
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
		return nil, failure{screen{head: answer(stopped, "Your config has no component "+key), next: []hint{{"dotcrate review", "shows what waits for you"}}}, err}
	case own:
		return nil, failure{screen{head: answer(stopped, asked+" is your own, only what you borrowed is reviewed")}, fmt.Errorf("%s is %w", key, errOwn)}
	}
	find := func() ([]app.VetView, error) { return s.Vet(key) }
	if key == "" {
		find = func() ([]app.VetView, error) { return s.VetBefore(waits) }
	}
	all, err := find()
	var out []toReview
	for _, v := range all {
		if typ == "" || v.Type == typ {
			r := known[string(v.Type)+"/"+v.Key]
			r.VetView = v
			out = append(out, r)
		}
	}
	return out, err
}

// vetScreen is what the operator reads before an approval: whose the
// component is, what the checks found in it, and every change.
func vetScreen(name string, v app.VetView, verbose bool) screen {
	about := ", shown in full"
	switch {
	case v.Refused != "":
		about = ", cannot be approved"
	case v.Base != "" && v.Approved: // the end says that
		about = ""
	case v.Base != "":
		about = ", changed since you approved it"
	}
	s := screen{head: bold(name) + "   " + dim(v.Source+about)}
	// a file is named by its path in the component
	_, shipped, _ := strings.Cut(v.Key, "/")
	root := filepath.Join("upstream", v.Source, string(v.Type), shipped) + string(filepath.Separator)
	if v.Refused != "" {
		s.head = mark(stopped) + " " + s.head
		why := v.Refused
		if _, rest, ok := strings.Cut(why, root); ok {
			why = rest
		}
		s.add("  " + plain(why))
		return s
	}
	var found []text
	for _, f := range v.Findings {
		m := attention
		if f.Level == check.LevelError {
			m = stopped
		}
		file := filepath.Base(f.Path)
		if _, rest, ok := strings.Cut(f.Path, root); ok {
			file = filepath.ToSlash(rest)
		}
		found = append(found, "  "+mark(m)+" "+plain(file)+"   "+dim(f.Message))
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
