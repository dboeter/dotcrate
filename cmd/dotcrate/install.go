package main

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/dboeter/dotcrate/internal/textfmt"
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
	s.list(r.items, verbose, "-v")
	return s
}

// refuseUnpinned refuses a source without a pin. Install does not pin it,
// since nobody has read what that would bring.
func refuseUnpinned(repoRoot string) error {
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
	missing := slices.DeleteFunc(slices.Compact(declared), func(name string) bool { return slices.Contains(pinned, name) })
	if len(missing) == 0 {
		return nil
	}
	return refusal{why: some(missing, "source") + " " + agree(len(missing), "has", "have") + " no pin yet", next: next, err: errors.New("no pin for " + list(missing))}
}

// refuseErrors refuses a config with an error in what install.yml selects.
// fetches holds the sources that install fetches before it checks.
func refuseErrors(cfg plan.Config, home string, fetches []string) error {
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
	errs := f.errors(slices.DeleteFunc(f.once(views), f.solvedBy(fetches)))
	if len(errs) == 0 {
		return nil
	}
	return refusal{why: plural(len(errs), "error") + " to fix first", items: errs, err: errors.New("check failed")}
}

// refuseUnapproved refuses a borrowed component that nobody approved (ADR
// 0012). One that can never be approved is an error, so refuseErrors has it.
// fetches holds the sources that install fetches before it checks.
func refuseUnapproved(cfg plan.Config, fetches []string) error {
	err := vet.Gate(cfg)
	if !errors.Is(err, vet.ErrUnapproved) {
		return err
	}
	pending, perr := vet.Pending(cfg)
	if perr != nil || len(pending) == 0 {
		return err
	}
	pending = slices.DeleteFunc(pending, func(p vet.Item) bool { return slices.Contains(fetches, p.Source) })
	if len(pending) == 0 {
		return nil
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
	if err := refuseUnpinned(cfg.RepoRoot); err != nil {
		return screen{}, err
	}
	fetched, err := fetchFirst(cfg, home, verbose)
	if err != nil {
		return fetched, err
	}
	if err := refuseErrors(cfg, home, nil); err != nil {
		return fetched, err
	}
	records, err := plan.Compose(cfg, home)
	if err != nil {
		return fetched, err
	}
	if err := refuseUnapproved(cfg, nil); err != nil {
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
	more := "dotcrate status -v"
	if slices.ContainsFunc(items, func(it item) bool { return it.mark == gone }) { // status has no line for it
		more = ""
	}
	s.list(items, verbose, more)
	s.noteTakenOver(items, verbose)
	s.addNotes(home, notes())
	return s, nil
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
	first, rest := cause(p.home, err)
	past := map[string]string{"install": "installed", "uninstall": "removed"}[p.verb]
	name := strings.ToUpper(p.verb[:1]) + p.verb[1:]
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
		return failure{s, err}
	}
	s := screen{head: answer(stopped, name+" stopped halfway"), next: []hint{{"dotcrate " + p.verb, "does the rest, once that is solved"}}}
	if what, n := tally(slices.DeleteFunc(slices.Clone(items), func(it item) bool { return !it.writes || it.partly })); n > 0 {
		s.head = answer(stopped, name+" stopped halfway, "+what+" "+strings.Replace(past, "installed", "changed", 1))
	}
	s.add(why...)
	s.list(items, verbose, "")
	s.noteTakenOver(items, verbose)
	if files := p.lackHooks(items); len(files) > 0 {
		s.add("  " + mark(attention) + " " + plain("A hook does nothing until it is in "+list(files)))
	}
	s.addNotes(p.home, p.notes)
	return failure{s, err}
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
		s.add(recorded(rec, err, "")...)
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
	return s, err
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
	if len(stale) > 0 {
		return screen{head: answer("", "Install would fetch "+list(stale)+onlyThen), next: []hint{{"dotcrate install", ""}}}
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
// whole plan before that, for scripts. It fails when install would refuse,
// or when the plan cannot be read until install has fetched.
func dryRunCommand(verbose bool) command {
	return withRepoReadLock(func(cfg plan.Config, home string) (screen, error) {
		return dryRun(cfg, home, verbose)
	})
}

func dryRun(cfg plan.Config, home string, verbose bool) (screen, error) {
	if _, err := cfg.LoadInstall(); err != nil {
		return screen{}, err // install stops for it before it fetches
	}
	// what install would fetch comes first: the plan may read a component
	// only that fetch brings
	stale, refused, err := unfetched(cfg, home)
	if err != nil {
		return screen{}, err
	}
	records, err := validPlan(cfg, home)
	if err != nil {
		switch why := refuseErrors(cfg, home, stale); {
		case refused != nil: // for want of a pin, so it fetches nothing
			return screen{}.wouldStop(refused, nil, nil, verbose)
		case why != nil:
			return screen{}.wouldStop(why, nil, stale, verbose)
		case len(stale) > 0:
			return screen{}, waitsForFetch(stale, waiting{stale, true}.edits(cfg, home), err, verbose)
		}
		return screen{}, err
	}
	var s screen
	if verbose {
		if s.plan, err = recordLines(cfg, records); err != nil {
			return s, err
		}
	}
	f, err := foresee(cfg, home, records)
	if err != nil {
		return s, err
	}
	w := changes{home: home, waits: waiting{sources: stale}}
	items := w.items(f)
	if refused != nil {
		return s.wouldStop(refused, items, nil, verbose)
	}
	if refused := firstRefusal(cfg, home, stale, items); refused != nil {
		return s.wouldStop(refused, items, stale, verbose)
	}
	switch sum, own := w.sum(items), onlyOwn(items); {
	case own && len(records) <= 1, len(stale) > 0 && (own || sum == ""):
		who, err := finderFor(cfg, home)
		none := who.nothingYet(stale)
		none.plan = s.plan
		if !own {
			none.list(items, verbose, "-v")
		}
		return none, err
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
	return s, nil
}

const onlyThen = " first, only then it is clear what changes"

// waitsForFetch refuses a dry run whose plan names what is not there yet.
// edits is what somebody changed at the runtimes.
func waitsForFetch(stale []string, edits []item, err error, verbose bool) error {
	s := screen{head: answer(stopped, "Install fetches "+list(stale)+onlyThen), next: []hint{{"dotcrate install", ""}}}
	s.list(edits, verbose, "-v")
	if verbose {
		s.add(errorLines(textfmt.EscapeError(err))...)
	}
	return failure{s, fmt.Errorf("cannot show the plan before install fetches %s: %w", list(stale), err)}
}

func fetchNote(stale []string) []text {
	if len(stale) == 0 {
		return nil
	}
	return []text{"  " + mark(attention) + " " + plain("Install fetches "+list(stale)+" first, which can change more than this shows")}
}

// firstRefusal runs the gates of install in its order.
func firstRefusal(cfg plan.Config, home string, stale []string, items []item) error {
	if err := refuseErrors(cfg, home, stale); err != nil {
		return err
	}
	if err := refuseUnapproved(cfg, stale); err != nil {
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
	if errors.Is(refused, vet.ErrUnapproved) {
		r.items = note(items, r.items)
	}
	why := r.screen("Install would stop, ", verbose)
	s.head, s.blocks, s.next = why.head, why.blocks, why.next
	reasons := len(s.blocks)
	if rest := slices.DeleteFunc(items, func(it item) bool { return it.mark == stopped }); !onlyOwn(rest) {
		s.list(rest, verbose, "-v")
	}
	if len(s.blocks) > reasons {
		s.blocks[reasons] = append([]text{dim("  Otherwise it would change")}, s.blocks[reasons]...)
	}
	s.add(fetchNote(stale)...)
	return s, errReported
}

// note adds the reason of each stop to the line that items has for the same
// thing, and returns the stops without one.
func note(items, stops []item) []item {
	return slices.DeleteFunc(slices.Clone(stops), func(s item) bool {
		found := false
		for i := range items {
			if it := &items[i]; it.kind == s.kind && it.name == s.name {
				found = true
				if it.why != "" {
					it.why += ", "
				}
				it.why += s.why
			}
		}
		return found
	})
}

// unfetched names the sources that are not here as sources.yml has them, and
// says why install would refuse to fetch them.
func unfetched(cfg plan.Config, home string) (stale []string, refused, err error) {
	refused = refuseUnpinned(cfg.RepoRoot)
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
	found, ferr := check.Config(cfg, home)
	f, cerr := finderFor(cfg, home)
	if ferr != nil || cerr != nil {
		return err
	}
	var views []app.FindingView
	for _, v := range found {
		if v.Gate == check.GatePlan || v.Gate == check.GateCollision {
			views = append(views, findingView(v))
		}
	}
	views = f.once(views)
	if len(f.errors(views)) == 0 {
		return err
	}
	stale, unpinned, _ := unfetched(cfg, home)
	if errs := f.errors(slices.DeleteFunc(views, f.solvedBy(stale))); len(errs) > 0 {
		return failure{refusal{why: plural(len(errs), "error") + " to fix first", items: errs}.screen(head, verbose), err}
	}
	r := refusal{}
	if !errors.As(unpinned, &r) {
		r.next = []hint{fetchHint(stale)}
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
