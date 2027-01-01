package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/tui"
)

// addArgs is dotcrate add's command line: add [<url>|<source>] [--ref R]
// [--name N] [--pick P,...]. An empty url lists the sources.
type addArgs struct {
	url, ref, name string
	picks          []string
	verbose        bool
}

func parseAdd(args []string, interactive bool) (invocation, error) {
	a, err := readAddArgs(args)
	return invocation{part: true, run: addCommand(a, interactive)}, err
}

func readAddArgs(args []string) (addArgs, error) {
	var a addArgs
	f := newFlags("add")
	f.StringVar(&a.ref, "ref", "", "")
	f.StringVar(&a.name, "name", "", "")
	pick := f.String("pick", "", "")
	url, err := f.parse(args, "one git address or source")
	if err == nil && url == "" && (a.ref != "" || a.name != "" || *pick != "") {
		err = f.misuse("--ref, --name and --pick need a git address or a source")
	}
	a.url = url
	for _, p := range strings.Split(*pick, ",") {
		if p = strings.TrimSpace(p); p != "" {
			a.picks = append(a.picks, p)
		}
	}
	a.verbose = f.verbose
	return a, err
}

// addCommand browses a repository and vendors the picked components
// through the facade, which takes the repo lock itself (so, like tui,
// it is not wrapped in one). With no argument it lists the sources; an
// argument naming a declared source browses that source again at its
// pin (a name wins over a URL or path that happens to match); with no
// picks it opens the TUI's add overlay on a terminal and lists the
// candidates otherwise.
func addCommand(a addArgs, interactive bool) command {
	return func(cfg plan.Config, home string) (screen, error) {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		if a.url == "" {
			return sourcesScreen(s, a.verbose), nil
		}
		source := ""
		if slices.ContainsFunc(s.Sources(), func(src app.SourceView) bool { return src.Name == a.url }) {
			if a.ref != "" {
				return screen{}, misuse("dotcrate add does not move a source that you have", hint{"dotcrate update " + word(a.url, "<source>") + " --ref " + word(a.ref, "<ref>"), "does"})
			}
			source = a.url
		}
		had, gone := s.Components(), undeclared(cfg, a.verbose)
		if len(a.picks) == 0 && interactive {
			if source != "" {
				err = runAddSource(s, tui.Options{Approval: interactive}, source, a.name)
			} else {
				err = runAdd(s, tui.Options{Approval: interactive}, a.url, a.ref, a.name)
			}
			if err != nil {
				return screen{}, err
			}
			return pickedScreen(cfg, home, had, takenOut(cfg.RepoRoot, gone), a.verbose)
		}
		var b app.BrowseView
		if source != "" {
			b, err = s.BrowseSource(context.Background(), source)
		} else {
			b, err = s.Browse(context.Background(), a.url, a.ref)
		}
		if err != nil {
			return screen{}, a.unknownSource(source, unreadable(a.url, a.ref, err, a.verbose))
		}
		if len(a.picks) == 0 {
			out := candidatesScreen(b, a, had)
			v, waits := known(s)
			waits = slices.DeleteFunc(waits, func(name string) bool { return !slices.Contains(b.Vendored, name) })
			if len(waits) > 0 { // so what the config has of it cannot be told
				out.next = []hint{fetchHint(s, waits)}
				if slices.ContainsFunc(v.Needs, func(n app.Need) bool { return n.Kind == app.NeedUnpinned }) {
					out.next = []hint{{"dotcrate update", ""}} // install fetches nothing before that
				}
			}
			return out, nil
		}
		paths, err := pickPaths(b, a, had)
		if err != nil {
			return screen{}, err
		}
		lines, err := s.PlanAdd(b, a.name, paths)
		if err != nil {
			return screen{}, err
		}
		// the first Ctrl-C undoes the add and cleans up, a second one kills
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		context.AfterFunc(ctx, stop)
		rep, err := s.Add(ctx, b, a.name, paths)
		if err != nil {
			return screen{}, downloadFailed(home, err, a.verbose)
		}
		f, err := finderFor(cfg, home)
		if err != nil {
			return screen{}, err
		}
		rep.Findings = s.Findings() // these know what no runtime selects
		out := addedScreen(f, s.Components(), b, lines, rep, takenOut(cfg.RepoRoot, gone), a.verbose)
		if rep.Errors() > 0 {
			return out, errReported
		}
		return out, nil
	}
}

// unreadable words an error of git about the repository at url, most often a
// mistake in the address. verbose shows all that git printed.
func unreadable(url, ref string, err error, verbose bool) error {
	first, rest, _ := strings.Cut(withoutPassword(textfmt.EscapeError(err)), "\n")
	if !strings.HasPrefix(first, "git ") {
		return err
	}
	at := repository(url)
	if ref != "" {
		at += " at " + ref
	}
	s := screen{head: answer(stopped, "Cannot read "+at)}
	var printed strings.Builder
	for l := range strings.Lines(rest) {
		if l, ok := strings.CutPrefix(l, "  | "); ok { // the others name a git command
			printed.WriteString(l)
		}
	}
	said, all := fetch.Reasons(printed.String())
	if verbose || len(said) == 0 {
		s.add(errorLines(cmp.Or(rest, first))...)
		all = true
	} else {
		var lines []text
		for _, l := range said {
			lines = append(lines, "  | "+plain(l))
		}
		s.add(lines...)
	}
	s.add(signIn(said)...)
	if !all {
		s.add(dim("  -v shows all that git printed"))
	}
	return failure{s, err}
}

// unknownSource words err, an error of git about a.url, when that is no address
// and no source has the name. Then a source was meant, most likely. -v shows what
// git said.
func (a addArgs) unknownSource(source string, err error) error {
	f := failure{}
	if source != "" || strings.ContainsAny(a.url, `/\:`) || !errors.As(err, &f) {
		return err
	}
	said := f.says.blocks
	if f.says = noSource(a.url); a.verbose {
		f.says.blocks = said
	}
	return f
}

// runAdd and runAddSource open the picker; a test replaces them.
var runAdd, runAddSource = tui.RunAdd, tui.RunAddSource

// addedScreen says what an add brought, and that it took out the sources gone.
// comps is what the config has now.
func addedScreen(f finder, comps []app.ComponentView, b app.BrowseView, lines []app.AddLine, rep app.Report, gone []changedSource, verbose bool) screen {
	s := screen{head: answer(fine, "Added "+plural(len(lines), "component")+" from "+repository(b.URL)+andRemoved(gone)) + "   " + dim(b.Ref+" @ "+short(b.Commit))}
	var items []item
	var brought []app.ComponentView
	for _, l := range lines {
		c := b.Candidates[slices.IndexFunc(b.Candidates, func(c app.CandidateView) bool { return c.Path == l.Path })]
		it := item{kind: string(c.Type), name: l.Path, what: component(string(c.Type), c.Name), where: l.Source, mark: added}
		root := "upstream/" + l.Source + "/" + string(c.Type) + "/" + c.Name
		for _, ch := range rep.Changes {
			if ch.Path == root+".md" || strings.HasPrefix(ch.Path, root+"/") {
				it.files = append(it.files, mark(added)+" "+plain(ch.Path))
			}
		}
		items = append(items, it)
		if i := slices.IndexFunc(comps, func(v app.ComponentView) bool {
			return v.Vendored && v.Type == c.Type && v.Origin == l.Source && v.Name == c.Name
		}); i >= 0 {
			brought = append(brought, comps[i])
		}
	}
	s.list(items, verbose, "") // the review shows each of them
	s.blocks = append(s.blocks, blocksOf(gone)...)
	s.noteUnselected(brought)
	s.noteErrors(f, rep.Findings, "", verbose)
	return s
}

// noteErrors says which errors the config has now. What was added is there: the
// user fixes those (with an override, say) rather than doing the add again. instead
// names another way out. One in a component that no runtime selects stops no
// install until a runtime does.
func (s *screen) noteErrors(f finder, vs []app.FindingView, instead text, verbose bool) {
	note := func(errs []item, until string) {
		if len(errs) > 0 {
			s.add(table(merged(errs), verbose)...)
			s.add("  " + bold(plural(len(errs), "error")+" to fix before "+until) + instead)
		}
	}
	note(f.errors(vs), "dotcrate install")
	var idle []item
	in := map[text]bool{}
	for _, v := range f.once(vs) {
		if v.Level == check.LevelError && v.Unselected {
			v.Unselected = false // until says it
			it := f.item(v)
			idle, in[it.what] = append(idle, it), true
		}
	}
	note(idle, "a runtime selects "+agree(len(in), "it", "them"))
}

// pickedScreen says what the user picked in the terminal interface, once
// that has closed. had is what the config had before, and gone are the sources
// that it took out.
func pickedScreen(cfg plan.Config, home string, had []app.ComponentView, gone []changedSource, verbose bool) (screen, error) {
	s, err := app.Load(cfg.RepoRoot, home)
	if err != nil {
		return screen{}, err
	}
	f, err := finderFor(cfg, home)
	if err != nil {
		return screen{}, err
	}
	var items []item
	var brought []app.ComponentView
	for _, c := range s.Components() {
		if !c.Vendored || slices.ContainsFunc(had, func(h app.ComponentView) bool { return h.ID == c.ID }) {
			continue
		}
		brought = append(brought, c)
		it := item{kind: string(c.Type), name: c.ID, what: component(string(c.Type), c.Name), where: c.Origin, mark: added}
		if verbose {
			it.files = f.files(c)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return screen{head: answer("", "Nothing added")}, nil
	}
	out := screen{head: answer(fine, "Added "+plural(len(items), "component")+andRemoved(gone))}
	out.list(items, verbose, "")
	out.blocks = append(out.blocks, blocksOf(gone)...)
	out.noteUnselected(brought)
	out.noteErrors(f, s.Findings(), "", verbose)
	return out, nil
}

// files are those of c, which an add has just brought.
func (f finder) files(c app.ComponentView) []text {
	var out []text
	for _, o := range f.comps {
		if o.Type.Dir() != string(c.Type) || o.Origin != c.Origin || o.Name != c.Name {
			continue
		}
		_ = filepath.WalkDir(o.Path, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				out = append(out, mark(added)+" "+plain(filepath.ToSlash(inside(f.cfg.RepoRoot, f.home, path))))
			}
			return nil
		})
	}
	return out
}

// noteUnselected says which of the components that an add brought no runtime
// selects. A review and an install pass over those, so when that is all of
// them, neither is the next step.
func (s *screen) noteUnselected(brought []app.ComponentView) {
	var names []string
	for _, c := range brought {
		if !c.Selected {
			names = append(names, string(c.Type)+"/"+c.Installed)
		}
	}
	n := len(names)
	which := some(names, "component")
	switch n {
	case 0:
		return
	case len(brought):
		which = agree(n, "it", "them")
		s.next = []hint{}
	}
	s.add(unselected(which, n))
}

// unselected says what to do for the n components that which names.
func unselected(which string, n int) text {
	return "  " + mark(attention) + " " + plain("No runtime selects "+which+" yet, name "+agree(n, "it", "them")+" in install.yml")
}

// pickPaths maps each pick, a candidate path or a candidate name that only one
// candidate has, to its path. have is what the config has already.
func pickPaths(b app.BrowseView, a addArgs, have []app.ComponentView) ([]string, error) {
	var out, missing []string
	for i, p := range a.picks {
		var match []string
		for _, c := range b.Candidates {
			if c.Path == p {
				match = []string{c.Path}
				break
			}
			if p == c.Name || p == listed(c) {
				match = append(match, c.Path)
			}
		}
		switch len(match) {
		case 0:
			missing = append(missing, strconv.Quote(p))
		case 1:
			at := slices.IndexFunc(b.Candidates, func(c app.CandidateView) bool { return c.Path == match[0] })
			if v := b.Candidates[at].Vendored; v != "" {
				return nil, misuse("You have "+match[0]+" already, from "+v, hint{"dotcrate update " + word(v, "<source>"), whatIsNew})
			}
			if !slices.Contains(out, match[0]) {
				out = append(out, match[0])
			}
		default:
			picks := slices.Clone(a.picks)
			picks[i] = "" // which leaves the choice open
			if at := slices.IndexFunc(b.Candidates, func(c app.CandidateView) bool { return slices.Contains(match, c.Path) && fits(have, c) }); at >= 0 {
				picks[i] = b.Candidates[at].Path
			}
			for i := range picks {
				picks[i] = word(picks[i], "<path>")
			}
			return nil, misuse(strconv.Quote(p)+" can be "+textfmt.Join(match, "or")+", pick one by its path", hint{"dotcrate add " + addressOf(b, a) + " --pick " + strings.Join(picks, ","), ""})
		}
	}
	if len(missing) > 0 {
		return nil, misuse(repository(b.URL)+" has no "+textfmt.Join(missing, "or"), hint{"dotcrate add " + addressOf(b, a), "lists what it has"})
	}
	return out, nil
}

// candidatesScreen is what dotcrate add shows when nothing is picked. have is
// what the config has already.
func candidatesScreen(b app.BrowseView, a addArgs, have []app.ComponentView) screen {
	all, pin := plural(len(b.Candidates), "component"), "   "+dim(b.Ref+" @ "+short(b.Commit))
	s := screen{head: bold(all+" in "+repository(b.URL)) + pin}
	if len(b.Candidates) == 0 {
		s.head = answer(attention, "No "+app.ComponentKinds+" in "+repository(b.URL)) + pin
		return s
	}
	var rows []row
	had := 0
	for _, c := range b.Candidates {
		if c.Problem == "" && c.Vendored != "" && !a.verbose {
			had++
			continue
		}
		r := row{mark: unmarked, what: component(string(c.Type), c.Name), where: dim(cut(textfmt.FirstLine(c.Description, 0), 48))}
		if a.verbose {
			r.where = dim(textfmt.FirstLine(c.Description, 0))
		} else if hasTwin(b, c, func(o app.CandidateView) bool { return o.Type == c.Type }) { // the path tells them apart
			r.where = dim(c.Path)
		}
		if c.Path != "." && c.Path != listed(c) {
			r.more = []text{plain(c.Path)}
		}
		switch {
		case c.Problem != "":
			r.mark, r.where = stopped, plain(strings.TrimSuffix(c.Problem, "; dotcrate check would reject it"))
		case c.Vendored != "":
			r.mark, r.where = fine, dim("you have it, from "+c.Vendored)
		}
		rows = append(rows, r)
	}
	s.add(table(rows, a.verbose)...)
	switch {
	case had == 1 && len(b.Candidates) == 1:
		s.head = answer(fine, "You have the only component of "+repository(b.URL)) + pin
	case had == len(b.Candidates):
		s.head = answer(fine, "You have all "+all+" of "+repository(b.URL)) + pin
	case had > 0:
		s.add(dim(fmt.Sprintf("  %d more that you have already, -v lists %s", had, agree(had, "it", "them"))))
	}
	if pick := example(b, have); pick != "" {
		s.next = append(s.next, hint{"dotcrate add " + addressOf(b, a) + " --pick " + word(pick, "<name>"), ""})
	}
	if b.Source != "" { // it is browsed at its pin
		s.next = append(s.next, hint{"dotcrate update " + word(b.Source, "<source>"), whatIsNew})
	}
	return s
}

// listed is c as the list names it.
func listed(c app.CandidateView) string { return string(c.Type) + "/" + c.Name }

// isNew reports whether an add takes c.
func isNew(c app.CandidateView) bool { return c.Problem == "" && c.Vendored == "" }

// fits reports whether an add takes c and the config, which holds have, has
// nothing else of its type and name. Two of those clash.
func fits(have []app.ComponentView, c app.CandidateView) bool {
	return isNew(c) && !slices.ContainsFunc(have, func(h app.ComponentView) bool { return h.Type == c.Type && h.Installed == c.Name })
}

// hasTwin reports whether another candidate has the name of c, and is as like
// says.
func hasTwin(b app.BrowseView, c app.CandidateView, like func(app.CandidateView) bool) bool {
	return slices.ContainsFunc(b.Candidates, func(o app.CandidateView) bool { return o.Name == c.Name && o.Path != c.Path && like(o) })
}

// example is the first of b that fits, as --pick takes it. It leaves the choice
// open when none of the new ones fits, and it is empty when none is new.
func example(b app.BrowseView, have []app.ComponentView) string {
	pick := ""
	for _, c := range b.Candidates {
		switch {
		case !isNew(c):
		case !fits(have, c):
			pick = "<name>"
		case hasTwin(b, c, func(app.CandidateView) bool { return true }):
			return c.Path
		default:
			return c.Name
		}
	}
	return pick
}

const whatIsNew = "gets what is new there"

// addressOf is what dotcrate add takes to do the same with b again. Without
// the ref it takes the default branch, and without the name another source.
func addressOf(b app.BrowseView, a addArgs) string {
	at := word(b.URL, "<git-url>")
	switch {
	case b.Source != "": // browsed at its pin
		at = word(b.Source, "<source>")
	case a.ref != "":
		at += " --ref " + word(a.ref, "<ref>")
	}
	if a.name != "" {
		at += " --name " + word(a.name, "<name>")
	}
	return at
}

// sourcesScreen lists the declared sources: what bare dotcrate add prints.
func sourcesScreen(s *app.Session, verbose bool) screen {
	count := map[string]int{}
	total := 0
	for _, c := range s.Components() {
		if c.Vendored {
			count[c.Origin]++
			total++
		}
	}
	var rows []row
	seen := map[string]bool{}
	w := 0
	for _, src := range s.Sources() {
		w = max(w, len(strconv.Itoa(count[src.Name])))
	}
	for _, src := range s.Sources() {
		if seen[src.Name] {
			continue
		}
		seen[src.Name] = true
		r := row{what: plain(src.Name), where: plain(fmt.Sprintf("%*d", w, count[src.Name]))}
		switch {
		case src.Unpinned:
			r.why = dim("not pinned yet")
		case src.Pin == "":
			r.why = dim("no git repository")
		default:
			r.why = dim(src.Ref + " @ " + short(src.Pin))
		}
		if src.URL != "" {
			r.more = []text{plain(withoutPassword(src.URL) + " @ " + src.Pin)}
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return screen{head: answer("", "No sources yet"), next: []hint{{"dotcrate add <git-url>", "shows what a repository holds"}}}
	}
	out := screen{head: answer("", plural(len(rows), "source")+", "+plural(total, "component")), next: []hint{{"dotcrate add <source or git-url>", "see what it holds"}}}
	out.add(table(rows, verbose)...)
	return out
}

// repository is the short name of an address, as owner/name.
func repository(url string) string {
	parts := strings.FieldsFunc(strings.TrimSuffix(strings.TrimRight(withoutPassword(url), "/"), ".git"), func(r rune) bool { return r == '/' || r == ':' })
	if len(parts) < 3 || !strings.Contains(url, ":") {
		return withoutPassword(url)
	}
	return strings.Join(parts[len(parts)-2:], "/")
}

// userInfo and query are where a password or a token stands in an address.
var userInfo, query = regexp.MustCompile(`//[^/@]*@`), regexp.MustCompile(`(://[^\s?'"]+)\?[^\s'"]*`)

func withoutPassword(url string) string {
	return query.ReplaceAllString(userInfo.ReplaceAllString(url, "//"), "$1")
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./:@+-]*$`)

// word is s when every shell takes it as one plain word and it holds no
// password, else what stands for it. People paste the commands that
// dotcrate names, and the names in them come from other people.
func word(s, otherwise string) string {
	if plainWord.MatchString(s) && withoutPassword(s) == s {
		return s
	}
	return otherwise
}
