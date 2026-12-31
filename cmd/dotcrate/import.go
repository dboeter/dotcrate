package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/plan"
)

// importArgs is dotcrate import's command line: import [<type>/<name>]
// [--from <runtime>] [--apply <preview>]. An empty name lists what there
// is.
type importArgs struct {
	typ, name, from, apply string
	verbose                bool
}

func (a importArgs) id() string { return a.typ + "/" + a.name }

// unknownPlace refuses a --from that holds no such component at all.
func (a importArgs) unknownPlace() error {
	if a.from == "" || a.from == app.CommonPlace {
		return nil
	}
	words := "No runtime is called " + a.from
	for _, rt := range adapters.Runtimes() {
		if rt.Name != a.from {
			continue
		}
		if slices.ContainsFunc(components.Types, func(t components.Type) bool { return t.Dir() == a.typ && rt.Supports(t) }) {
			return nil
		}
		words = a.from + " takes no " + a.typ
	}
	return failure{screen{head: answer(stopped, words), next: []hint{{"dotcrate import", "says where each component is"}}}, errors.New(words)}
}

func parseImport(args []string, _ bool) (invocation, error) {
	a, err := readImportArgs(args)
	return invocation{run: importCommand(a)}, err
}

func readImportArgs(args []string) (importArgs, error) {
	var a importArgs
	f := newFlags("import")
	f.StringVar(&a.from, "from", "", "")
	f.StringVar(&a.apply, "apply", "", "")
	what, err := f.parse(args, "one component, import them one at a time")
	empty := ""
	f.Visit(func(fl *flag.Flag) {
		if fl.Value.String() == "" {
			empty = fl.Name
		}
	})
	switch {
	case err != nil:
	case empty != "":
		err = f.misuse("--" + empty + " needs a value")
	case what == "" && (a.from != "" || a.apply != ""):
		err = f.misuse("--from and --apply need a component")
	case what != "":
		var ok bool
		a.typ, a.name, ok = strings.Cut(what, "/")
		if !ok || a.name == "" || !slices.Contains([]string{kindSkill, kindAgent, kindHook}, a.typ) {
			err = f.misuse(fmt.Sprintf("%q is not skills/<name>, agents/<name> or hooks/<name>", what))
		}
	}
	a.verbose = f.verbose
	return a, err
}

// importCommand lists what the runtimes' directories hold, previews the
// import of one component, or, with the ID a preview printed, copies that
// component into the config. It goes through the facade, which takes the
// locks itself. It never installs.
func importCommand(a importArgs) command {
	return func(cfg plan.Config, home string) (screen, error) {
		// each of them ends the run in order, which removes the staged copy
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return screen{}, err
		}
		if err := a.unknownPlace(); err != nil {
			return screen{}, err
		}
		w := importWords{home: home, verbose: a.verbose}
		if a.name == "" {
			l, err := s.Imports(ctx)
			if err != nil {
				return screen{}, err
			}
			out := w.listing(l)
			if len(s.Components()) == 0 && len(out.blocks) == 0 {
				out.otherwise = []hint{borrowHint}
			}
			return out, nil
		}
		if a.apply != "" {
			rep, err := s.Import(ctx, app.ComponentType(a.typ), a.name, a.from, a.apply)
			if err != nil {
				return screen{}, w.refused(ctx, s, a, err)
			}
			f, err := finderFor(cfg, home)
			if err != nil {
				return screen{}, err
			}
			return w.imported(f, a, rep)
		}
		p, err := s.PreviewImport(ctx, app.ComponentType(a.typ), a.name, a.from)
		if err != nil {
			return screen{}, w.refused(ctx, s, a, err)
		}
		return w.preview(p), nil
	}
}

type importWords struct {
	home    string
	verbose bool
}

// refused words why a component cannot be imported. When its copies only
// differ, it shows how, and the command that takes each.
func (w importWords) refused(ctx context.Context, s *app.Session, a importArgs, err error) error {
	if errors.Is(err, app.ErrStaleImport) {
		again := "dotcrate import " + word(a.id(), "<component>")
		if a.from != "" {
			again += " --from " + word(a.from, "<runtime>")
		}
		return failure{screen{head: answer(stopped, "Nothing imported, something changed since the preview"), next: []hint{{again, "shows it again"}}}, err}
	}
	if !errors.Is(err, app.ErrNotImportable) {
		return err
	}
	if a.from == "" {
		if l, lerr := s.Imports(ctx); lerr == nil {
			for _, c := range l.Components {
				if all := sides(c); c.Type == app.ComponentType(a.typ) && c.Name == a.name && c.Config == nil && len(all) > 1 && len(usable(all)) > 0 {
					return failure{w.choice(a.id(), all), err}
				}
			}
		}
	}
	says := screen{head: answer(stopped, a.id()+" cannot be imported"), next: []hint{{"dotcrate import", "lists what can"}}}
	if e := (*app.NotImportableError)(nil); errors.As(err, &e) && len(e.Copies) > 0 {
		says.blocks = w.reasons(e.Copies)
		if same := e.Copies[0].SameAs; same != "" && a.from != "" {
			says.next = []hint{{"dotcrate import " + word(a.id(), "<component>") + " --from " + same, ""}}
		}
		return failure{says, err}
	}
	why := strings.TrimPrefix(err.Error(), "cannot import "+a.id()+": ")
	why = strings.TrimSuffix(why, "; dotcrate import lists what there is")
	says.add("  " + plain(shortened(w.home, why)))
	return failure{says, err}
}

// reasons says why none of copies can be imported, each reason once, and what
// to do about it.
func (w importWords) reasons(copies []app.ImportCopy) [][]text {
	var order, steps []string
	where := map[string][]string{}
	for _, p := range copies {
		why, step := whyNot(p)
		if where[why] == nil {
			order = append(order, why)
		}
		if !slices.Contains(where[why], p.Runtime) {
			where[why] = append(where[why], p.Runtime)
		}
		if step != "" && !slices.Contains(steps, step) {
			steps = append(steps, step)
		}
	}
	var rows []row
	for _, why := range order {
		rows = append(rows, row{what: plain(strings.Join(where[why], ", ")), where: dim(shortened(w.home, why))})
	}
	out := [][]text{table(rows, false)}
	for _, step := range steps {
		out = append(out, []text{"  " + plain(sentence(step))})
	}
	return out
}

// whyNot is why a copy cannot be imported, and what to do about it.
func whyNot(p app.ImportCopy) (why, step string) {
	switch {
	case p.SameAs != "":
		return "a link to the copy of " + p.SameAs, ""
	case p.State == app.FoundLinked && p.Spelled == "":
		return "a link to " + p.Target, "an import follows no link, so put a real copy in its place first"
	case p.State == app.FoundOK && p.Spelled == "" && !p.Translated && (p.Ownership == app.OwnerMixed || p.Ownership == app.OwnerUncertain):
		return strings.TrimPrefix(p.Owner, "unknown: "), ""
	}
	why, step, _ = strings.Cut(p.Blocked, "; ")
	if p.Translated && p.State == app.FoundOK && p.Ownership != app.OwnerManaged {
		why = "in the form of that runtime, and DotCrate converts only from the form of a config"
	}
	return why, step
}

// side is the runtimes that have equal copies of a component, or one whose
// copy is not known to equal another. An import without --from takes a
// component only when there is one side.
type side struct {
	where   []string
	from    string // the first of them that an import can read
	differs string // from the first side, or why that is not known
	unread  bool
}

func sides(c app.ImportComponent) []side {
	var out []side
	at := map[int]int{}
	for _, p := range c.Copies {
		i, seen := at[p.Variant]
		if !seen || p.Variant == 0 {
			i = len(out)
			at[p.Variant] = i
			words, unread := howItDiffers(p)
			out = append(out, side{differs: words, unread: unread})
		}
		out[i].where = append(out[i].where, p.Runtime)
		if p.Blocked == "" && out[i].from == "" {
			out[i].from = p.Runtime
		}
	}
	return out
}

func howItDiffers(p app.ImportCopy) (words string, unread bool) {
	switch {
	case p.Variant > 0:
		return strings.Join(p.Differs, ", "), false
	case p.State == app.FoundLinked:
		return "a link to " + p.Target, true
	case p.State != app.FoundOK:
		return p.Reason, true
	case len(p.Lost)+len(p.Changed) > 0:
		return "in its own form, which would" + keysLine(p.Lost, p.Changed), false
	}
	return "in its own form, not compared: " + p.TranslateError, true
}

// usable names a runtime for each side that an import can take.
func usable(all []side) []string {
	var out []string
	for _, s := range all {
		if s.from != "" {
			out = append(out, s.from)
		}
	}
	return out
}

func (w importWords) choice(id string, all []side) screen {
	s := screen{head: answer(stopped, id+" is not the same everywhere, pick one")}
	var rows []row
	for i, d := range all {
		r := row{what: plain(strings.Join(d.where, ", "))}
		if i > 0 || d.unread {
			r.where = dim(shortened(w.home, d.differs))
		}
		if d.unread {
			s.head = answer(stopped, "Not every copy of "+id+" can be compared, pick one")
		}
		rows = append(rows, r)
	}
	s.add(table(rows, false)...)
	for _, from := range usable(all) {
		s.next = append(s.next, hint{"dotcrate import " + word(id, "<component>") + " --from " + from, ""})
	}
	return s
}

// listing is what bare dotcrate import shows: what can be imported, what
// npx skills installed, and a count of the rest.
func (w importWords) listing(l app.ImportListing) screen {
	if l.RecordsError != "" {
		s := screen{head: answer(stopped, "Nothing can be imported, DotCrate cannot read what it placed itself")}
		s.add("  " + plain(l.RecordsError))
		return s
	}
	borrow := map[string]bool{} // by path, of what dotcrate add can get
	for _, src := range l.Add {
		for _, p := range src.Paths {
			borrow[src.URL+"\n"+src.Ref+"\n"+p] = true
		}
	}
	var rows []row
	var theirs []app.ImportComponent
	var rest []app.ImportComponent
	example, easy := "", false // one that needs no choice, when there is one
	for _, c := range l.Components {
		from := usable(sides(c))
		switch {
		case c.Npx != nil && c.Npx.URL != "" && borrow[c.Npx.URL+"\n"+c.Npx.Ref+"\n"+c.Npx.Path] && c.Config == nil:
			theirs = append(theirs, c)
		case c.Config == nil && len(from) > 0:
			r := w.importable(c)
			switch id := word(string(c.Type)+"/"+c.Name, "<type>/<name>"); {
			case r.mark == unmarked && !easy:
				example, easy = id, true
			case example == "":
				example = id + " --from " + from[0]
			}
			rows = append(rows, r)
		default:
			rest = append(rest, c)
		}
	}
	s := screen{head: answer("", plural(len(rows), "component")+" to import")}
	if len(rows) == 0 {
		s.head = answer(fine, "Nothing to import")
	}
	s.add(table(rows, w.verbose)...)
	s.add(w.unread(l)...)
	s.add(w.inTheWay(l)...)
	s.add(w.borrowable(l, theirs)...)
	for _, b := range w.handover(l) {
		s.add(b...)
	}
	if l.NpxError != "" {
		s.add("  " + mark(attention) + " " + plain("The list of npx skills cannot be read, so what it installed is not named: "+l.NpxError))
	}
	s.add(w.leftOut(l, rest)...)
	s.add(w.managed(l.Managed)...)
	if len(rows) > 0 {
		s.next = []hint{{"dotcrate import " + example, "preview one"}}
	}
	return s
}

// managed counts what DotCrate placed itself. ids are type/name.
func (w importWords) managed(ids []string) []text {
	if len(ids) == 0 {
		return nil
	}
	out := []text{dim("  DotCrate manages " + plural(len(ids), "component") + " here already")}
	if w.verbose {
		var items []item
		for _, id := range ids {
			typ, name, _ := strings.Cut(id, "/")
			items = append(items, item{kind: typ, name: name, mark: unmarked})
		}
		out = append(out, names(items)...)
	}
	return out
}

func (w importWords) importable(c app.ImportComponent) row {
	r := row{mark: unmarked, what: component(string(c.Type), c.Name), more: w.copies(c, "")}
	all := sides(c)
	var where []string
	for _, d := range all {
		where = append(where, strings.Join(d.where, ", "))
	}
	r.where = plain(strings.Join(where, " ≠ "))
	if len(all) > 1 {
		r.mark, r.why = attention, yellow("pick with --from")
	} else if c.Npx != nil {
		r.why = dim("npx skills installed it")
	}
	return r
}

// copies are the paths behind a component and where it comes from. It is what
// -v adds. heading stands above the component.
func (w importWords) copies(c app.ImportComponent, heading string) []text {
	out := w.paths(c, heading)
	if c.Npx != nil {
		from := ""
		if c.Npx.From != "" {
			from = " from " + c.Npx.From
		}
		out = append(out, dim("npx skills installed it"+from))
	}
	if c.Config != nil {
		out = append(out, dim(configNote(c)))
	}
	return out
}

// paths says of each copy whose it is and how it differs from the first one, or
// which copy before it is the same.
func (w importWords) paths(c app.ImportComponent, heading string) []text {
	var rows []row
	for i, p := range c.Copies {
		at := slices.IndexFunc(c.Copies[:i], func(q app.ImportCopy) bool {
			return len(p.Differs) > 0 && q.Variant == p.Variant && slices.Equal(q.Differs, p.Differs)
		})
		if at >= 0 {
			p.Differs = []string{"equal to the copy of " + c.Copies[at].Runtime}
		}
		rows = append(rows, row{what: plain(tilde(w.home, p.Path)), where: dim(w.copyNotes(p, heading))})
	}
	var out []text
	for _, l := range table(rows, false) {
		out = append(out, l[len("  "):])
	}
	return out
}

func (w importWords) copyNotes(p app.ImportCopy, heading string) string {
	var notes []string
	read := p.State == app.FoundOK && p.Spelled == ""
	switch {
	case heading == leftTranslated && p.Translated, heading == leftOurs && strings.HasSuffix(p.OwnershipReason, "changed since"): // the heading says it
	case read && p.Ownership == app.OwnerManaged:
		notes = append(notes, "DotCrate placed it")
	case read && p.Translated:
		notes = append(notes, "in its own form")
	case p.Blocked != "":
		why, _ := whyNot(p)
		notes = append(notes, why)
	case p.Ownership != app.OwnerUnmanaged:
		notes = append(notes, p.Owner)
	}
	if len(p.Differs) > 0 && p.SameAs == "" {
		notes = append(notes, strings.Join(p.Differs, ", "))
	}
	if len(p.Lost)+len(p.Changed) > 0 {
		notes = append(notes, "written from the first copy, it would"+keysLine(p.Lost, p.Changed))
	}
	if p.TranslateError != "" {
		notes = append(notes, "written from the first copy: "+p.TranslateError)
	}
	if p.InTheWay {
		notes = append(notes, "in the way of dotcrate install")
	}
	return shortened(w.home, strings.Join(notes, "; "))
}

func keysLine(lost, changed []string) string {
	out := ""
	if len(lost) > 0 {
		out += " lose " + strings.Join(lost, ", ")
	}
	if len(changed) > 0 {
		if out != "" {
			out += " and"
		}
		out += " change " + strings.Join(changed, ", ")
	}
	return out
}

// configNote says which copies are equal to what the config has, or how that
// differs from the first one.
func configNote(c app.ImportComponent) string {
	own, says := c.Config, "your config has its own"
	if own.Origin != "own" {
		says = "your config has the one of " + own.Origin
	}
	if own.Name != "" {
		says += " as " + own.Name
	}
	var equal []string
	for _, p := range c.Copies {
		if own.Variant > 0 && p.Variant == own.Variant {
			equal = append(equal, p.Runtime)
		}
	}
	n := len(equal)
	switch {
	case n == 0 && len(own.Differs) == 0:
		return strings.TrimSuffix(says+", not compared: "+own.Reason, ": ")
	case n == 0 && c.Variants > 1:
		return says + ", compared with the first copy: " + strings.Join(own.Differs, ", ")
	case n == 0:
		return says + ": " + strings.Join(own.Differs, ", ")
	case n == len(c.Copies):
		says += ", which is equal"
	default:
		says += ", equal to the " + agree(n, "copy", "copies") + " of " + list(equal)
	}
	if len(own.Differs) > 0 { // in what is executable
		says += ", but " + strings.Join(own.Differs, ", ")
	}
	return says
}

// inTheWay names the links that install refuses to write through: it sends
// the user here for them.
func (w importWords) inTheWay(l app.ImportListing) []text {
	var rows []row
	add := func(path, runtime, target string) {
		r := row{mark: stopped, what: plain(tilde(w.home, path)), where: plain(runtime)}
		if target != "" {
			r.why = dim("leads to " + tilde(w.home, target))
		}
		rows = append(rows, r)
	}
	for _, c := range l.Components {
		for _, p := range c.Copies {
			if p.InTheWay {
				add(p.Path, p.Runtime, p.Target)
			}
		}
	}
	for _, n := range l.Notes {
		if n.InTheWay {
			add(n.Path, n.Runtime, n.Target)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return append([]text{"  " + bold(plural(len(rows), "link")+" in the way of dotcrate install, remove "+agree(len(rows), "it", "them")+" with the tool that made "+agree(len(rows), "it", "them"))}, table(rows, false)...)
}

// unread names the directories that DotCrate did not look in, since what is
// there is not in the list.
func (w importWords) unread(l app.ImportListing) []text {
	var rows []row
	for _, n := range l.Notes {
		if !n.Unread || n.InTheWay {
			continue
		}
		r := row{mark: attention, what: plain(tilde(w.home, n.Path)), where: plain(n.Runtime), why: dim("not read: " + shortened(w.home, n.Text))}
		if rest, ok := strings.CutPrefix(n.Text, n.Path+" "); ok {
			r.why = dim("not read, it " + rest)
		}
		if n.Target != "" {
			r.why = dim("not read, since it is a link to " + tilde(w.home, n.Target))
		}
		// several places can lie behind one link
		if !slices.ContainsFunc(rows, func(o row) bool { return o.what == r.what && o.where == r.where }) {
			rows = append(rows, r)
		}
	}
	return table(rows, false)
}

// borrowable says how to bring over what npx skills installed: add it from
// its source, and once the config has it, take it out of npx skills.
func (w importWords) borrowable(l app.ImportListing, theirs []app.ImportComponent) []text {
	n := 0
	var out []text
	for _, s := range l.Add {
		n += len(s.Paths)
		out = append(out, "  "+accent("→ "+addLine(s)))
		for _, c := range theirs {
			if !w.verbose || c.Npx.URL != s.URL || c.Npx.Ref != s.Ref || !slices.Contains(s.Paths, c.Npx.Path) {
				continue
			}
			out = append(out, "    "+component(string(c.Type), c.Name))
			for _, m := range w.paths(c, "") {
				out = append(out, "      "+m)
			}
		}
	}
	if n == 0 {
		return nil
	}
	them := agree(n, "it", "them")
	out = append([]text{"  " + bold(plural(n, "skill")+" of npx skills, add "+them+" from the source to keep getting updates")}, out...)
	if w.verbose {
		out = append(out, dim("  Then run dotcrate import again, it says how to take "+them+" out of npx skills"),
			dim("  Does a repository no longer have one? Leave it out, and import your copy: dotcrate import skills/<name>"))
	}
	return out
}

// handover says how to take the skills out of npx skills that the config
// has too. It names the command only for a skill that install then puts
// back, since npx skills takes it away first.
func (w importWords) handover(l app.ImportListing) [][]text {
	if len(l.Handover) == 0 {
		return nil
	}
	var same, more, unselected []string
	for _, h := range l.Handover {
		switch {
		case h.Unselected:
			unselected = append(unselected, h.Name)
		case h.Differs:
			more = append(more, h.Name)
		default:
			same = append(same, h.Name)
		}
	}
	all := len(l.Handover)
	first := []text{"  " + bold(plural(all, "skill")+" of your config "+agree(all, "is", "are")+" managed by npx skills too, and one of the two must stop")}
	note := func(m, words string) { first = append(first, "  "+mark(m)+" "+plain(words)) }
	if n := len(unselected); n > 0 {
		note(attention, "No runtime selects "+list(unselected)+", so dotcrate install would not put "+agree(n, "it", "them")+" back. Name "+agree(n, "it", "them")+" in install.yml first.")
	}
	n := len(same) + len(more)
	if n == 0 {
		return [][]text{first}
	}
	them := agree(n, "it", "them")
	if len(l.Waits) > 0 {
		note(attention, "Not yet: dotcrate install must be able to put "+them+" back, and cannot run now")
		for _, m := range l.Waits { // the next step is the command of the first
			first = append(first, "    "+plain(waitWords(m)))
		}
		return [][]text{append(first, dim("  Then run dotcrate import again, it names the command"))}
	}
	note(attention, "npx skills takes "+them+" away from every runtime, also from those that DotCrate does not know, such as Cursor")
	if len(l.NpxUnread) > 0 {
		var at []string
		for _, p := range l.NpxUnread {
			at = append(at, tilde(w.home, p))
		}
		note(attention, "It can also delete from "+list(at)+", where DotCrate did not look. Save what you changed there first.")
	}
	out := [][]text{first}
	if len(same) > 0 {
		out[0] = append(out[0], "  "+accent("→ "+removeLine(same...)))
	}
	if len(more) > 0 {
		out[0] = append(out[0], "  "+mark(attention)+" "+plain("The copy of "+list(more)+" is not what your config has, most often an older version. Save your own changes to it first."),
			"  "+accent("→ "+removeLine(more...)))
	}
	out[0] = append(out[0], "  "+accent("→ dotcrate install")+"   "+dim("puts "+them+" back, after that"))
	return out
}

func waitWords(n app.Need) string {
	if n.Kind == app.NeedReview || n.Kind == app.NeedCheck {
		return reason(n)
	}
	return n.Text
}

// addLine and removeLine are commands to paste into a shell. The facade
// gives only parts that are plain words there (app.NpxOrigin).
func addLine(s app.ImportSource) string {
	ref := ""
	if s.Ref != "" {
		ref = " --ref " + s.Ref
	}
	return "dotcrate add " + s.URL + ref + " --pick " + strings.Join(s.Paths, ",")
}

func removeLine(names ...string) string {
	return "npx skills remove -g " + strings.Join(names, " ")
}

// The reasons to leave a component out of the list, in the order that the
// list has them.
const (
	leftHas        = "that your config has already"
	leftOurs       = "that DotCrate placed and you changed"
	leftShapeless  = "without a SKILL.md or HOOK.md"
	leftLinked     = "that another installer linked"
	leftTranslated = "in a runtime's own form, which DotCrate does not convert"
	leftUnread     = "that could not be read"
)

func whyLeftOut(c app.ImportComponent) string {
	is := func(f func(app.ImportCopy) bool) bool { return slices.ContainsFunc(c.Copies, f) }
	switch {
	case c.Config != nil:
		return leftHas
	case is(func(p app.ImportCopy) bool { return p.Translated && p.State == app.FoundOK }):
		return leftTranslated
	case is(func(p app.ImportCopy) bool {
		return p.Ownership == app.OwnerManaged || p.Ownership == app.OwnerMixed || p.Ownership == app.OwnerUncertain && p.State != app.FoundLinked
	}):
		return leftOurs
	case is(func(p app.ImportCopy) bool { return p.State == app.FoundUnsupported }):
		return leftShapeless
	case is(func(p app.ImportCopy) bool { return p.State == app.FoundLinked }):
		return leftLinked
	}
	return leftUnread
}

// leftOut counts what is there and cannot be imported, by reason.
func (w importWords) leftOut(l app.ImportListing, rest []app.ImportComponent) []text {
	groups := map[string][]app.ImportComponent{}
	for _, c := range rest {
		why := whyLeftOut(c)
		groups[why] = append(groups[why], c)
	}
	var out []text
	for _, why := range []string{leftHas, leftOurs, leftShapeless, leftLinked, leftTranslated, leftUnread} {
		if n := len(groups[why]); n > 0 {
			out = append(out, dim(fmt.Sprintf("    %d %s", n, why)))
		}
		if !w.verbose {
			continue
		}
		for _, c := range groups[why] {
			if why == leftShapeless { // so it is a directory, no component
				for _, p := range c.Copies {
					out = append(out, "      "+plain(tilde(w.home, p.Path)))
				}
				continue
			}
			out = append(out, "      "+component(string(c.Type), c.Name))
			for _, m := range w.copies(c, why) {
				out = append(out, "        "+m)
			}
		}
	}
	if n, notes := w.otherFiles(l); n > 0 {
		out = append(out, dim("    "+plural(n, "file")+" of other kinds, such as settings"))
		if w.verbose {
			out = append(out, notes...)
		}
	}
	if len(out) == 0 {
		return nil
	}
	head := "  Left out, -v lists them"
	if w.verbose {
		head = "  Left out"
	}
	return append([]text{dim(head)}, out...)
}

// otherFiles counts and names the files that hold no component. What is true of
// several stands above them.
func (w importWords) otherFiles(l app.ImportListing) (n int, lines []text) {
	var files, order []string
	of := map[string][]row{}
	for _, n := range l.Notes {
		if n.InTheWay || n.Unread {
			continue
		}
		own, common, ok := strings.Cut(n.Text, "; ")
		if !ok || strings.HasPrefix(n.Text, "not imported") { // which is true of each
			own, common = "", n.Text
		}
		if of[common] == nil {
			order = append(order, common)
		}
		what, where := plain(tilde(w.home, n.Path)), dim(own)
		if !slices.ContainsFunc(of[common], func(r row) bool { return r.what == what && r.where == where }) {
			of[common] = append(of[common], row{what: what, where: where})
		}
		if !slices.Contains(files, n.Path) {
			files = append(files, n.Path)
		}
	}
	for _, common := range order {
		lines = append(lines, "      "+dim(sentence(shortened(w.home, common))))
		for _, l := range table(of[common], false) {
			lines = append(lines, "      "+l)
		}
	}
	return len(files), lines
}

// imported says what an import did. It fails when that brought an error.
func (w importWords) imported(f finder, a importArgs, rep app.ImportReport) (screen, error) {
	dest := tilde(w.home, filepath.Join(rep.Preview.ConfigDir, filepath.FromSlash(rep.Preview.Dest)))
	if rep.Already {
		s := screen{head: answer(fine, "Your config has "+a.id()+" already, nothing copied")}
		return s, nil
	}
	s := screen{
		head: answer(fine, "Imported "+a.id()+", "+plural(len(rep.Preview.Files), "file")),
		next: []hint{{"dotcrate install --dry-run", "what an install does with it"}},
	}
	if w.verbose {
		var files []text
		for _, file := range rep.Preview.Files {
			files = append(files, "  "+mark(added)+" "+plain(tilde(w.home, filepath.Join(rep.Preview.ConfigDir, filepath.FromSlash(file.To)))))
		}
		s.add(files...)
		s.add(dim("  To undo it, delete " + dest))
	}
	errs, warnings := 0, 0
	var rows []item
	for _, v := range rep.Findings {
		if v.Level == check.LevelError {
			errs++
			rows = append(rows, f.item(v))
		} else {
			warnings++
		}
	}
	s.add(table(merged(rows), w.verbose)...)
	if warnings > 0 {
		s.add(dim("  " + plural(warnings, "warning") + " about it, dotcrate check shows " + agree(warnings, "it", "them")))
	}
	if errs == 0 {
		return s, nil
	}
	s.next = []hint{} // dotcrate check says the same
	s.add("  " + bold(plural(errs, "error")+" to fix before dotcrate install") + dim(", or delete "+dest))
	return s, errReported
}
