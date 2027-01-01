package main

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// refusal is why install does not start. The dry run words it the same.
type refusal struct {
	why   string // what follows "Nothing installed, "
	items []item
	next  []hint
	err   error
}

func (r refusal) Error() string { return r.err.Error() }
func (r refusal) Unwrap() error { return r.err }

func (r refusal) screen(head string, verbose bool) screen {
	s := screen{head: answer(stopped, head+r.why), next: r.next}
	items := slices.Clone(r.items)
	for i := range items {
		if items[i].why == dim(notApproved) { // the answer says it of all of them
			items[i].why = ""
		}
	}
	s.list(items, verbose, "-v")
	return s
}

// refuseUnpinned refuses a source without a pin, or one to fetch that has an
// entry without a pin. Install does not pin it, since nobody has read what that
// would bring.
func refuseUnpinned(repoRoot, home string) error {
	declared, err := manifest.LoadSourceNames(repoRoot)
	if err != nil || len(declared) == 0 {
		return err
	}
	next := []hint{{"dotcrate update", ""}}
	if _, err := os.Stat(manifest.LockPath(repoRoot)); errors.Is(err, fs.ErrNotExist) {
		return refusal{why: manifest.LockName + " is missing", next: next, err: fetch.ErrNoLock}
	}
	pinned, err := manifest.LoadLockNames(repoRoot)
	if err != nil {
		return err
	}
	slices.Sort(declared)
	missing, what := slices.DeleteFunc(declared, func(name string) bool { return slices.Contains(pinned, name) }), "source"
	if len(missing) == 0 {
		missing, err = unpinnedEntries(repoRoot, home)
		what = "content path"
	}
	if err != nil || len(missing) == 0 {
		return err
	}
	return refusal{why: some(missing, what) + " " + agree(len(missing), "has", "have") + " no pin yet", next: next, err: errors.New("no pin for " + list(missing))}
}

// unpinnedEntries names the entries of sources.yml without a pin, of the sources
// that install has to fetch. vendir gets all of a source or nothing.
func unpinnedEntries(repoRoot, home string) ([]string, error) {
	sources, err := manifest.LoadSources(repoRoot)
	if err != nil {
		return nil, err
	}
	if err := manifest.MarkUnpinned(repoRoot, sources); err != nil {
		return nil, err
	}
	sources = slices.DeleteFunc(sources, func(s manifest.Source) bool { return !s.Unpinned })
	if len(sources) == 0 {
		return nil, nil
	}
	stale, err := fetch.Stale(repoRoot, core.SnapshotDir(home, repoRoot))
	var out []string
	for _, s := range sources {
		if slices.Contains(stale, s.Name) {
			out = append(out, s.ContentPath)
		}
	}
	return out, err
}

// refuseErrors refuses a config with an error in what install.yml selects.
func refuseErrors(cfg plan.Config, home string) error {
	found, err := check.ForInstall(cfg, home)
	if err != nil {
		return err
	}
	f, err := finderFor(cfg, home)
	if err != nil {
		return err
	}
	var views []app.FindingView
	for _, v := range found {
		views = append(views, findingView(v))
	}
	errs := f.errors(views)
	if len(errs) == 0 {
		return nil
	}
	declared, err := manifest.LoadSourceNames(cfg.RepoRoot)
	if err != nil {
		return err
	}
	return refusal{why: plural(len(errs), "error") + " to fix first", items: errs, next: updateRemoves(views, len(declared)), err: errors.New("check failed")}
}

// refuseUnapproved refuses a borrowed component that nobody approved (ADR
// 0012). One that can never be approved is an error, so refuseErrors has it.
func refuseUnapproved(cfg plan.Config) error {
	err := vet.Gate(cfg)
	if !errors.Is(err, vet.ErrUnapproved) {
		return err
	}
	pending, perr := vet.Pending(cfg)
	if perr != nil || len(pending) == 0 {
		return err
	}
	r := refusal{items: unapproved(pending), next: []hint{{"dotcrate review", ""}}, err: err}
	if len(pending) == 1 {
		c := pending[0].Component
		r.why, r.items = c.Type.Dir()+"/"+installedName(c)+" is not approved", nil
	} else {
		r.why = plural(len(pending), "component") + " " + agree(len(pending), "is", "are") + " not approved"
	}
	return r
}

// refuseBlocked refuses when something stands where install must write.
func refuseBlocked(items []item) error {
	stops := slices.DeleteFunc(slices.Clone(items), func(it item) bool { return it.mark != stopped })
	if len(stops) == 0 {
		return nil
	}
	r := refusal{why: "something is in the way", items: stops}
	if slices.ContainsFunc(stops, func(it item) bool { return it.linked }) {
		r.next = []hint{{"dotcrate import", whoseLinks}}
	}
	return r
}

func parseInstall(args []string, _ bool) (invocation, error) {
	if slices.Contains(args, "--explain") {
		return invocation{}, misuse("dotcrate install --explain is gone", hint{"dotcrate install --dry-run --verbose", ""})
	}
	f := newFlags("install")
	dry := f.Bool("dry-run", false, "")
	_, err := f.parse(args, "")
	if *dry {
		return invocation{run: dryRunCommand(f.verbose), part: true}, err
	}
	return invocation{run: installCommand(f.verbose)}, err
}

// installCommand is the one apply verb: fetch when upstream/ is out of sync
// with the lock (never moving a pin), the gates over the selected
// components, the approval gate, then compose, validate, apply and
// verify. The facade's Run("install") runs the same steps.
func installCommand(verbose bool) command {
	return withRepoLock(func(cfg plan.Config, home string) (screen, error) {
		s, err := install(cfg, home, verbose)
		if r := (refusal{}); errors.As(err, &r) {
			err = failure{r.screen("Nothing installed, ", verbose), err}
		}
		if err != nil && s.head == "" && len(s.blocks) > 0 { // it fetched before that
			f := failure{explain(home, err), err}
			f.says.blocks = slices.Concat(f.says.blocks, s.blocks)
			return screen{}, f
		}
		return s, err
	})
}

func install(cfg plan.Config, home string, verbose bool) (screen, error) {
	if _, err := cfg.LoadInstall(); err != nil {
		return screen{}, err // before the fetch, which writes upstream/
	}
	if err := refuseUnpinned(cfg.RepoRoot, home); err != nil {
		return screen{}, err
	}
	fetched, err := fetchFirst(cfg, home, verbose)
	if err != nil {
		return fetched, err
	}
	if err := refuseErrors(cfg, home); err != nil {
		return fetched, err
	}
	records, err := plan.Compose(cfg, home)
	if err != nil {
		return fetched, err
	}
	if err := refuseUnapproved(cfg); err != nil {
		return fetched, err
	}
	f, err := foresee(cfg, home, records)
	if err != nil {
		return fetched, err
	}
	notes := adapters.InstallNotes(home)
	w := changes{home: home, ran: true}
	if _, err := core.ApplyInstall(cfg, home, records); err != nil {
		if r := (refusal{}); errors.As(refuseBlocked(changes{home: home}.items(f)), &r) {
			r.err = err
			return fetched, r
		}
		still, serr := foresee(cfg, home, records)
		return fetched, stop{w, "install", f, still, serr, notes()}.words(err, verbose)
	}
	s := screen{blocks: fetched.blocks}
	items := w.items(f)
	if len(records) <= 1 && onlyOwn(items) {
		who, err := finderFor(cfg, home)
		none := who.nothingYet(nil)
		none.blocks = slices.Concat(s.blocks, none.blocks)
		return none, err
	}
	if did := w.sum(items); did != "" {
		s.head = answer(fine, did)
	} else {
		s.head = answer(fine, strings.TrimSuffix("Already up to date, "+inPlace(home, records), ", "))
	}
	later := ""
	if allThere(home, records, items) {
		later = "dotcrate status -v"
	}
	s.listDone(items, verbose, later)
	s.noteTakenOver(items, verbose)
	s.addNotes(home, notes())
	return s, nil
}

// allThere reports whether items are all that the plan has at their runtimes.
// Then status names them, since it lists what is there.
func allThere(home string, records []plan.Record, items []item) bool {
	changed, runtimes := map[place]bool{}, map[string]bool{}
	for _, it := range items {
		switch {
		case it.own || it.follows:
			continue
		case it.mark == gone || it.kind == kindSetting:
			return false
		}
		changed[placeOf(it)], runtimes[it.where] = true, true
	}
	return !slices.ContainsFunc(records, func(r plan.Record) bool {
		at := placedAt(home, r.Destination, r.From.Type, r.From.Installed)
		at.where = r.Owner
		return runtimes[r.Owner] && r.Kind != plan.KindMerge && !changed[placeOf(at)]
	})
}

func (s *screen) addNotes(home string, notes []adapters.Note) {
	for _, n := range notes {
		s.add("  " + mark(attention) + " " + plain(tilde(home, n.Path)+" "+n.Message))
	}
}

// stop is an install or uninstall that failed. before is what it was to do and
// still what is left of that, so the difference is what it did.
type stop struct {
	changes
	verb          string
	before, still forecast
	unknown       error // why still cannot be told
	notes         []adapters.Note
}

func (p stop) words(err error, verbose bool) error {
	if e := (*core.VerifyError)(nil); errors.As(err, &e) {
		return p.notAsPlanned(e, verbose)
	}
	first, rest := cause(p.home, err)
	first, again := cutCommand(first)
	past := map[string]string{"install": "installed", "uninstall": "removed"}[p.verb]
	name := sentence(p.verb)
	why := append([]text{"  " + mark(stopped) + " " + plain(first)}, rest...)
	items := p.done()
	switch {
	case p.unknown != nil:
		s := screen{head: answer(stopped, name+" stopped"), next: []hint{{"dotcrate status", "what is in place now"}}}
		s.add(why...)
		return failure{s, err}
	case onlyOwn(items):
		s := screen{head: answer(stopped, "Nothing "+past+", "+first)}
		s.add(rest...)
		if again != nil { // core names an install, also when this is an uninstall
			s.next = []hint{{"dotcrate " + p.verb, ""}}
		}
		return failure{s, err}
	}
	s := screen{head: answer(stopped, name+" stopped halfway"), next: []hint{{"dotcrate " + p.verb, "does the rest, once that is solved"}}}
	if what, n := tally(slices.DeleteFunc(slices.Clone(items), func(it item) bool { return !it.writes || it.partly })); n > 0 {
		s.head = answer(stopped, name+" stopped halfway, "+what+" "+strings.Replace(past, "installed", "changed", 1))
	}
	s.add(why...)
	s.listDone(items, verbose, "")
	s.noteTakenOver(items, verbose)
	if files := p.lackHooks(items); len(files) > 0 {
		s.add("  " + mark(attention) + " " + plain("A hook does nothing until it is in "+list(files)))
	}
	s.addNotes(p.home, p.notes)
	return failure{s, err}
}

// notAsPlanned words an install that did all of it, after which e found some of it
// to be something else.
func (p stop) notAsPlanned(e *core.VerifyError, verbose bool) error {
	var files []text
	for _, v := range e.Verdicts {
		if l := "  " + mark(stopped) + " " + plain(tilde(p.home, v.Destination)); !slices.Contains(files, l) {
			files = append(files, l)
		}
	}
	n := len(files)
	s := screen{head: answer(stopped, "Installed, but "+plural(n, "file")+" "+agree(n, "is", "are")+" not as planned"), next: []hint{{"dotcrate status", "says what differs"}}}
	s.add(files...)
	items := p.items(p.before)
	s.listDone(items, verbose, "")
	s.noteTakenOver(items, verbose)
	s.addNotes(p.home, p.notes)
	return failure{s, e}
}

// lackHooks lists the settings files that a hook is still missing from,
// although done has its files.
func (p stop) lackHooks(done []item) []string {
	var out []string
	places := func(it item) bool { return it.fate.writes() && it.fate != fateDropped }
	for _, l := range p.items(p.still) {
		path, _, _ := strings.Cut(l.name, "#")
		if path = tilde(p.home, path); l.registers && places(l) && !slices.Contains(out, path) && slices.ContainsFunc(done, func(d item) bool {
			return d.kind == kindHook && d.where == l.where && places(d)
		}) {
			out = append(out, path)
		}
	}
	return out
}

// done is what was changed before the stop. A component of which a file is left
// counts for nothing: neither the old one nor the new one is there.
func (p stop) done() []item {
	left := p.items(p.still)
	items := p.items(p.before.without(p.still))
	for i := range items {
		it := &items[i]
		it.partly = slices.ContainsFunc(left, func(l item) bool { return l.writes && placeOf(l) == placeOf(*it) })
		if it.partly {
			it.odd = true
			it.why = yellow("only a part") + text(strings.Repeat(", ", min(len(it.why), 1))) + it.why
		}
	}
	return items
}

// fetchFirst brings upstream/ to the lock, and says so when that changed it.
func fetchFirst(cfg plan.Config, home string, verbose bool) (screen, error) {
	var s screen
	// Ctrl-C during the fetch returns, so what vendir left is cleaned up
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var rec *history.Recorder
	var sources []string
	report, _, err := fetch.ForInstall(ctx, cfg.RepoRoot, core.SnapshotDir(home, cfg.RepoRoot), func(stale []string) {
		sources = stale
		rec = history.Start(cfg.RepoRoot, core.HistoryPath(home, cfg.RepoRoot), history.Fetch, "", stale...)
	})
	if rec != nil {
		s.add(recorded(rec, err, "", nil)...)
	}
	if len(report) > 0 {
		lines := []text{dim("  Fetched " + list(sources) + " first, as " + manifest.LockName + " has it")}
		if verbose {
			for _, c := range report {
				if c.Kind != fetch.ChangeNoSnapshot { // that is about the next review
					lines = append(lines, "    "+changeMark(c.Kind)+" "+plain(c.Path))
				}
			}
		}
		s.add(lines...)
	}
	return s, downloadFailed(home, err, verbose)
}

// inPlace counts what the plan installs, and is empty when that is nothing.
func inPlace(home string, records []plan.Record) string {
	var items []item
	for _, r := range records {
		if r.Owner != "shared" { // DotCrate's own list of the skills
			items = append(items, placedAt(home, r.Destination, r.From.Type, r.From.Installed))
		}
	}
	what, _ := tally(componentsFirst(items))
	return what
}

// nothingYet answers for a config that installs nothing but DotCrate's own
// list of the skills. stale is what install fetches first, which can bring more.
func (f finder) nothingYet(stale []string) screen {
	if r := (refusal{}); len(stale) > 0 && errors.As(refuseUnpinned(f.cfg.RepoRoot, f.home), &r) {
		return r.screen("Install would stop, ", false)
	}
	if len(stale) > 0 {
		return screen{head: answer("", "Install would fetch "+list(stale)+" first, only then it is clear what changes"), next: []hint{{"dotcrate install", ""}}}
	}
	if len(f.comps) == 0 {
		return screen{head: answer("", "Nothing to install yet, your config has no components"), next: []hint{
			{"dotcrate import", "copy in what your runtimes already have"},
			borrowHint,
		}}
	}
	var names []string
	for _, c := range f.comps {
		names = append(names, c.Type.Dir()+"/"+installedName(c))
	}
	s := screen{head: answer("", "Nothing to install yet"), next: []hint{}}
	s.add(unselected(some(names, "component"), len(names)))
	return s
}

// borrowHint is the next step of who has nothing to install or to update.
var borrowHint = hint{"dotcrate add <git-url>", "borrow from a repository"}

// dryRunCommand is dotcrate install --dry-run: it shows what install would
// change, and fetches and writes nothing (ADR 0024). verbose prints the
// whole plan before that, for scripts. It fails when install would refuse, or
// when only a fetch can tell.
func dryRunCommand(verbose bool) command {
	return withRepoReadLock(func(cfg plan.Config, home string) (screen, error) {
		return dryRun(cfg, home, verbose)
	})
}

func dryRun(cfg plan.Config, home string, verbose bool) (screen, error) {
	if _, err := cfg.LoadInstall(); err != nil {
		return screen{}, err // install stops for it before it fetches
	}
	stale, refused, err := unfetched(cfg, home)
	if err != nil {
		return screen{}, err
	}
	var s screen
	var untold error
	if len(stale) > 0 {
		s.plan, untold = asItIs(cfg, home, verbose)
	}
	if cfg, err = cfg.Before(stale); err != nil {
		return screen{}, err
	}
	if refused != nil { // for want of a pin, so it fetches nothing
		stale = nil
	}
	records, err := validPlan(cfg, home)
	if err != nil {
		return s.wouldStop(cmp.Or(refused, refuseErrors(cfg, home), err), nil, stale, verbose)
	}
	if verbose && s.plan == nil {
		if s.plan, err = recordLines(cfg, records); err != nil {
			return s, err
		}
	}
	f, err := foresee(cfg, home, records)
	if err != nil {
		return s, err
	}
	w := changes{home: home, coming: stillToCome(cfg)}
	items := w.items(f)
	if refused = cmp.Or(refused, firstRefusal(cfg, home, items)); refused != nil {
		return s.wouldStop(refused, items, stale, verbose)
	}
	switch sum, own := w.sum(items), onlyOwn(items); {
	case own && len(records) <= 1, len(stale) > 0 && (own || sum == ""):
		who, err := finderFor(cfg, home)
		if err != nil {
			return s, err
		}
		none := who.nothingYet(stale)
		none.plan = s.plan
		if !own {
			none.list(items, verbose, "-v")
		}
		return none, untold
	case sum != "":
		s.head = answer("", sum)
	default:
		s.head = answer(fine, "Nothing to change, "+inPlace(home, records)+" in place")
	}
	if len(items) > 0 {
		s.next = []hint{{"dotcrate install", ""}}
	}
	s.list(items, verbose, "-v")
	s.noteTakenOver(items, verbose)
	s.add(fetchNote(stale)...)
	return s, untold
}

// asItIs is the plan of cfg with the sources on the disk as they are now,
// although install fetches some of them first. The error is errReported when
// install would refuse that, since a script then cannot go by it.
func asItIs(cfg plan.Config, home string, verbose bool) (lines []text, err error) {
	records, err := validPlan(cfg, home)
	if err != nil {
		return nil, errReported
	}
	if verbose {
		if lines, err = recordLines(cfg, records); err != nil {
			return nil, err
		}
	}
	f, err := foresee(cfg, home, records)
	if err != nil {
		return lines, err
	}
	if firstRefusal(cfg, home, changes{home: home}.items(f)) != nil {
		err = errReported
	}
	return lines, err
}

func fetchNote(stale []string) []text {
	if len(stale) == 0 {
		return nil
	}
	return []text{"  " + mark(attention) + " " + plain("Install fetches "+list(stale)+" first, which can change more than this shows")}
}

// firstRefusal runs the gates of install in its order.
func firstRefusal(cfg plan.Config, home string, items []item) error {
	if err := refuseErrors(cfg, home); err != nil {
		return err
	}
	if err := refuseUnapproved(cfg); err != nil {
		return err
	}
	return refuseBlocked(items)
}

// wouldStop adds to s why install would refuse, and what it would change
// without that.
func (s screen) wouldStop(refused error, items []item, stale []string, verbose bool) (screen, error) {
	r := refusal{}
	if !errors.As(refused, &r) {
		return s, refused
	}
	rest := slices.DeleteFunc(slices.Clone(items), func(it item) bool { return it.mark == stopped })
	if errors.Is(refused, vet.ErrUnapproved) {
		r.items = note(rest, r.items)
	}
	said := func(it item) bool { // an error in a component also keeps it from being written
		return slices.ContainsFunc(r.items, func(e item) bool { return e.mark == stopped && e.what == it.what })
	}
	if more := (refusal{}); errors.As(refuseBlocked(slices.DeleteFunc(items, said)), &more) {
		r.why += ", and " + more.why
		r.items = append(r.items, more.items...)
	}
	why := r.screen("Install would stop, ", verbose)
	s.head, s.blocks, s.next = why.head, why.blocks, why.next
	reasons := len(s.blocks)
	if !onlyOwn(rest) {
		s.list(rest, verbose, "-v")
	}
	if len(s.blocks) > reasons {
		s.blocks[reasons] = append([]text{dim("  Otherwise it would change")}, s.blocks[reasons]...)
	}
	s.add(fetchNote(stale)...)
	return s, errReported
}

// note adds the reason of each stop to the line that items has for the same
// thing, and returns the stops without one. A reason that every line has tells
// nothing apart, and the answer says it.
func note(items, stops []item) []item {
	same := func(a, b item) bool { return a.kind == b.kind && a.name == b.name }
	stop := func(it item) int { return slices.IndexFunc(stops, func(s item) bool { return same(s, it) }) }
	if slices.ContainsFunc(items, func(it item) bool { return !it.follows && stop(it) < 0 }) {
		for i := range items {
			it, at := &items[i], stop(items[i])
			if at < 0 {
				continue
			}
			if it.why != "" {
				it.why += ", "
			}
			it.why += stops[at].why
		}
	}
	return slices.DeleteFunc(slices.Clone(stops), func(s item) bool {
		return slices.ContainsFunc(items, func(it item) bool { return same(s, it) })
	})
}

// unfetched names the sources that are not here as sources.yml has them, and
// says why install would refuse to fetch them.
func unfetched(cfg plan.Config, home string) (stale []string, refused, err error) {
	refused = refuseUnpinned(cfg.RepoRoot, home)
	if refused != nil && !errors.As(refused, new(refusal)) {
		return nil, nil, refused
	}
	stale, err = fetch.Stale(cfg.RepoRoot, core.SnapshotDir(home, cfg.RepoRoot))
	return stale, refused, err
}

// validPlan composes the plan and validates it, as install would.
func validPlan(cfg plan.Config, home string) ([]plan.Record, error) {
	records, err := plan.Compose(cfg, home)
	if err != nil {
		return nil, err
	}
	return records, core.ValidateInstall(cfg, home, records)
}

// recordLines is the plan as --verbose prints it: the canonical line of
// each record and, for a component's, a tab and "#" with where it comes from
// and why install.yml selects it: by all, by a list that names it, or by a
// preset. That reason stays out of the record, so a preset and the same
// list written out have one plan (ADR 0022). The lines are escaped, but for
// that tab: a component chooses the names in them.
func recordLines(cfg plan.Config, records []plan.Record) ([]text, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	lines := make([]text, len(records))
	for i, r := range records {
		lines[i] = plain(r.Line())
		if a := r.From; a != (plan.Attribution{}) {
			why := a.Origin + "/" + a.Component
			if a.Installed != a.Component {
				why += ", override renames to " + a.Installed
			}
			l, _ := inst.Runtimes[r.Owner].List(a.Type)
			lines[i] += "\t# " + plain(why+", selected by "+l.Why())
		}
	}
	return lines, nil
}

func parseUninstall(args []string, _ bool) (invocation, error) {
	f := newFlags("uninstall")
	_, err := f.parse(args, "")
	return invocation{run: uninstallCommand(f.verbose)}, err
}

// refusePlan words why there is no plan for a command to go by. head says what
// that did not do.
func refusePlan(cfg plan.Config, home, head string, err error, verbose bool) error {
	stale, unpinned, _ := unfetched(cfg, home)
	cfg, berr := cfg.Before(stale)
	found, ferr := check.Config(cfg, home)
	f, cerr := finderFor(cfg, home)
	if berr != nil || ferr != nil || cerr != nil {
		return err
	}
	var views, later []app.FindingView
	for _, v := range found {
		switch v.Gate {
		case check.GatePlan, check.GateCollision:
			views = append(views, findingView(v))
		case check.GateOverride:
			later = append(later, findingView(v))
		}
	}
	if len(views) == 0 && len(stale) > 0 { // install fetches, and then stops for these
		views = later
	}
	if r := (*core.RecordError)(nil); len(views) == 0 && errors.As(err, &r) { // a file that no plan can write
		if c, ok := f.component(app.FindingView{Path: r.Record.Source}); ok {
			content, _ := check.Component(cfg, c)
			for _, v := range content {
				views = append(views, findingView(v))
			}
		}
	}
	if errs := f.errors(views); len(errs) > 0 {
		return failure{refusal{why: plural(len(errs), "error") + " to fix first", items: errs}.screen(head, verbose), err}
	}
	if len(stale) == 0 {
		return err
	}
	r := refusal{}
	if !errors.As(unpinned, &r) {
		r.next = []hint{installFetches(stale)}
	}
	r.why = some(stale, "source") + " must be fetched first"
	return failure{r.screen(head, verbose), err}
}

// inTheWay words an error about a link or a settings file, which core checks
// before it removes anything. What else stops an install stops no uninstall.
func inTheWay(cfg plan.Config, home string, records []plan.Record, err error) error {
	f, ferr := foresee(cfg, home, records)
	if ferr != nil {
		return ferr
	}
	f.files = slices.DeleteFunc(f.files, func(c core.Change) bool {
		early := c.Action == core.ActionRefuse && (c.Link != "" || c.Merge)
		return !early || !strings.Contains(err.Error(), c.Destination)
	})
	return refuseBlocked(changes{home: home}.items(f))
}

// uninstallCommand removes what DotCrate placed, planned or not.
func uninstallCommand(verbose bool) command {
	return withRepoReadLock(func(cfg plan.Config, home string) (screen, error) {
		if _, err := cfg.LoadInstall(); err != nil {
			return screen{}, err
		}
		records, err := plan.Compose(cfg, home)
		if err == nil {
			err = core.Validate(cfg, home, records)
		}
		if err != nil {
			return screen{}, refusePlan(cfg, home, "Nothing removed, ", err, verbose)
		}
		f, err := foresee(cfg, home, nil) // nothing planned: everything goes
		if err != nil {
			return screen{}, err
		}
		if now, err := core.Status(cfg, home, records); err == nil {
			f.own = ownKeys(now)
		}
		w := changes{home: home, ran: true}
		if _, err := core.ApplyUninstall(cfg, home, records); err != nil {
			if r := (refusal{}); errors.As(inTheWay(cfg, home, records, err), &r) {
				return screen{}, failure{r.screen("Nothing removed, ", verbose), err}
			}
			still, serr := foresee(cfg, home, nil)
			return screen{}, stop{w, "uninstall", f, still, serr, nil}.words(err, verbose)
		}
		var removed, odd, usual []item
		var runtimes []string
		for _, it := range w.items(f) {
			switch {
			case it.odd:
				odd = append(odd, it)
			case it.own:
				continue
			default:
				usual = append(usual, it)
			}
			if !it.writes { // it stays, or somebody removed it before
				continue
			}
			removed = append(removed, it)
			if it.where != "" && !slices.Contains(runtimes, it.where) {
				runtimes = append(runtimes, it.where)
			}
		}
		slices.Sort(runtimes)
		var s screen
		switch what, n := tally(removed); {
		case n == 0 && len(odd)+len(usual) == 0:
			return screen{head: answer(fine, "Nothing to remove, DotCrate has nothing installed")}, nil
		case n == 0:
			s.head = answer(fine, "Nothing left to remove")
		case len(runtimes) == 0:
			s.head = answer(fine, "Removed "+what)
		default:
			s.head = answer(fine, "Removed "+what+" from "+list(runtimes))
		}
		s.add(table(merged(odd), verbose)...)
		if verbose {
			s.add(table(merged(usual), true)...)
		}
		s.next = []hint{{"dotcrate install", "puts everything back"}}
		return s, nil
	})
}
