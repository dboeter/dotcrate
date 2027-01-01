package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// forecast is what an install of one config would do. It holds no rule
// of its own: the planners, the gates and core answer.
type forecast struct {
	refused []stop
	failed  map[string]string // runtimes whose plan does not compose, and why
	changes []core.Change
	fetches []string
}

// stop is why an install would refuse to run. path and message say the same
// apart, when it is about one path.
type stop struct{ reason, path, message string }

// forecastInstall runs the steps of Session.install on cfg without its
// writes: the fetch is only named, and core forecasts instead of applying.
func (s *Session) forecastInstall(cfg plan.Config) (forecast, error) {
	out := forecast{failed: map[string]string{}}
	names, err := manifest.LoadSourceNames(s.repo)
	if err != nil {
		return out, err
	}
	if _, err := os.Stat(manifest.LockPath(s.repo)); len(names) > 0 && errors.Is(err, fs.ErrNotExist) {
		out.refused = append(out.refused, stop{reason: fetch.ErrNoLock.Error()})
	} else if out.fetches, err = fetch.Stale(s.repo, core.SnapshotDir(s.home, s.repo)); err != nil {
		return out, err
	}
	if cfg, err = cfg.Before(out.fetches); err != nil {
		return out, err
	}
	findings, err := check.ForInstall(cfg, s.home)
	if err != nil {
		return out, err
	}
	for _, f := range findings {
		if f.Level == check.LevelError {
			out.refused = append(out.refused, stop{refusalOf(f), f.Path, f.Message})
		}
	}
	// a config that fails its checks may not even list what to approve
	if err := vet.Gate(cfg); err != nil && (len(out.refused) == 0 || errors.Is(err, vet.ErrUnapproved)) {
		out.refused = append(out.refused, stop{reason: err.Error()})
	}
	records, err := plan.Compose(cfg, s.home)
	if err != nil {
		// Each runtime on its own still shows what it would get once the
		// others are repaired.
		if records, err = s.composeEach(cfg, out.failed); err != nil {
			return out, err
		}
	}
	if out.changes, err = s.changesOf(cfg, records); err != nil {
		return out, err
	}
	for _, c := range out.changes {
		if c.Action == core.ActionRefuse {
			at := cmp.Or(c.Link, c.Destination)
			message := strings.TrimLeft(strings.TrimPrefix(reasonOf(c), at), ": ")
			if c.Link != "" && !c.Merge {
				message = "a link to " + c.Target + ", DotCrate needs a real directory"
			}
			out.refused = append(out.refused, stop{reasonOf(c), at, message})
		}
	}
	return out, nil
}

// changesOf is core's forecast without DotCrate's own files. A settings file that
// nobody can read is refused while a hook that is to come can have a key for it.
func (s *Session) changesOf(cfg plan.Config, records []plan.Record) ([]core.Change, error) {
	changes, err := core.Forecast(cfg, s.home, records)
	own := core.StateDir(s.home) + string(filepath.Separator)
	changes = slices.DeleteFunc(changes, func(c core.Change) bool { return strings.HasPrefix(c.Destination, own) })
	for i, c := range changes {
		if c.Merge && c.Action == core.ActionRelease && adapters.AwaitsKeys(cfg.Install.Runtimes, s.home, c.Destination) {
			changes[i].Action = core.ActionRefuse
		}
	}
	return changes, err
}

func refusalOf(f check.Finding) string { return "check " + f.Gate + ": " + f.Path + ": " + f.Message }

// composeEach composes one runtime at a time and notes in failed the ones
// that do not compose.
func (s *Session) composeEach(cfg plan.Config, failed map[string]string) ([]plan.Record, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	var out []plan.Record
	for _, rt := range adapters.Runtimes() {
		mine, ok := inst.Runtimes[rt.Name]
		if !ok {
			continue
		}
		one := cfg
		one.Install = &manifest.Install{Overrides: inst.Overrides, Runtimes: map[string]manifest.Runtime{rt.Name: mine}}
		records, err := plan.Compose(one, s.home)
		if err != nil {
			failed[rt.Name] = strings.TrimPrefix(err.Error(), "planner "+rt.Name+": ")
			continue
		}
		for _, r := range records {
			if r.Owner == rt.Name {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// reasonOf words a refused change. A link reads the same wherever it is.
func reasonOf(c core.Change) string {
	if c.Link != "" && !c.Merge {
		return fmt.Sprintf("%s is a link to %s; replace it with a real directory first", c.Link, c.Target)
	}
	return c.Reason
}

// forecastInto fills in what follows the copy: it stages the component
// outside the config, plans and checks the config as if it held it, and
// sorts the forecast by what it means for the component. An error says
// why the component cannot be staged, so cannot be imported either.
func (s *Session) forecastInto(ctx context.Context, p *ImportPreview, t components.Type, view InventoryView, src ImportCopy) error {
	cfg := s.cfg()
	show := func(text string) string { return text }
	comp := components.Component{Type: t, Name: p.Name, Origin: components.OriginOwn, Path: filepath.Join(s.repo, filepath.FromSlash(p.Dest)), Installed: p.Name}
	baseline := forecast{}
	if !p.InConfig {
		tmp, err := os.MkdirTemp("", "dotcrate-import-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		if comp.Path, err = core.StageImport(ctx, tmp, s.importOf(ctx, *p)); err != nil {
			return err
		}
		// a message names the file where the import puts it; %q doubles the
		// backslashes of a Windows path
		quoted := func(p string) string { return strings.Trim(strconv.Quote(p), `"`) }
		show = strings.NewReplacer(tmp, s.repo, quoted(tmp), quoted(s.repo)).Replace
		if baseline, err = s.forecastInstall(cfg); err != nil {
			return err
		}
		cfg.Added = []components.Component{comp}
	}
	now, err := s.forecastInstall(cfg)
	if err != nil {
		return errors.New(show(err.Error()))
	}
	p.Fetches = now.fetches
	refused := map[string]bool{}
	for _, r := range now.refused {
		if text := oneLine(show(r.reason)); !refused[text] {
			refused[text] = true
			p.Refused = append(p.Refused, ImportRefusal{Reason: text, Path: show(r.path), Message: oneLine(show(r.message)), Already: p.InConfig || slices.Contains(baseline.refused, r)})
		}
	}
	found, err := check.Component(cfg, comp)
	if err != nil {
		return errors.New(show(err.Error()))
	}
	for _, f := range found {
		if !refused[oneLine(show(refusalOf(f)))] {
			p.Findings = append(p.Findings, FindingView{Gate: f.Gate, Level: f.Level, Path: show(f.Path), Message: show(f.Message)})
		}
	}

	before := map[string]bool{} // a config can plan tens of thousands of changes
	for _, b := range baseline.changes {
		before[fmt.Sprint(b)] = true
	}
	already := func(c core.Change) bool { return p.InConfig || before[fmt.Sprint(c)] }
	rest := now.changes
	for _, rt := range view.Runtimes {
		for _, l := range rt.Locations {
			loc, _ := locationOf(rt.Name, adapters.LocationKind(l.Kind), s.home)
			x := ImportTarget{Runtime: rt.Name, Path: filepath.Join(l.Path, loc.EntryBase(p.Name))}
			var here, others []core.Change
			for _, c := range rest {
				if !c.Merge && (c.Destination == x.Path || strings.HasPrefix(c.Destination, x.Path+string(filepath.Separator))) {
					here = append(here, c)
				} else {
					others = append(others, c)
				}
			}
			rest = others
			why, failed := now.failed[rt.Name]
			s.fillTarget(ctx, &x, l, loc, src, here, s.selects(rt.Name, t, p.Name), failed, show(why))
			p.Targets = append(p.Targets, x)
		}
	}
	for _, c := range rest {
		switch {
		case c.Merge && (!already(c) || p.InConfig && t == components.Hook):
			if x := settingsOf(c, view); x.Effect != EffectNone {
				p.Settings = append(p.Settings, x)
			}
		case (c.Action != core.ActionNone || c.Adopts) && c.Action != core.ActionRefuse:
			// without its runtime's plan, an unplanned path there proves nothing
			if rt := runtimeAt(c.Destination, s.home); c.Owner != "" || now.failed[rt] == "" {
				p.Others = append(p.Others, ImportOther{Path: c.Destination, What: whatOf(c), Effect: effectOf[c.Action], Adopted: adopted(c), Already: already(c)})
			}
		}
	}
	return nil
}

// oneLine joins the lines of a gate's message, which a preview lists as
// one item.
func oneLine(text string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		out = append(out, strings.TrimSpace(l))
	}
	return strings.Join(out, " ")
}

// runtimeAt names the runtime that has a location at or above path.
func runtimeAt(path, home string) string {
	for _, rt := range adapters.Runtimes() {
		for _, l := range rt.Locations(home) {
			if path == l.Path || strings.HasPrefix(path, l.Path+string(filepath.Separator)) {
				return rt.Name
			}
		}
	}
	return ""
}

// fillTarget sums up the changes at one runtime's path, and compares them
// with what stands there for the files that install never looks at.
func (s *Session) fillTarget(ctx context.Context, x *ImportTarget, l InventoryLocation, loc adapters.Location, src ImportCopy, here []core.Change, selected, failed bool, why string) {
	var it InventoryItem
	for _, found := range l.Items {
		if found.Path == x.Path {
			it, x.Present = found, true
			x.Owner, x.Digest = owner(found), found.Digest
		}
	}
	single := it.Path != "" && len(it.Files) == 1 && it.Files[0].Path == filepath.Base(x.Path) && !strings.Contains(loc.Entry, "/")
	touched := map[string]bool{}
	var reasons []string
	link, unchanged := false, 0
	for _, c := range here {
		rel, err := filepath.Rel(x.Path, c.Destination)
		if err != nil || rel == "." {
			rel = filepath.Base(x.Path)
		}
		rel = filepath.ToSlash(rel)
		touched[rel] = true
		switch c.Action {
		case core.ActionRefuse:
			link = link || c.Link != ""
			if r := reasonOf(c); !slices.Contains(reasons, r) {
				reasons = append(reasons, r)
			}
		case core.ActionCreate:
			x.Created = append(x.Created, rel)
		case core.ActionReplace:
			x.Replaced = append(x.Replaced, rel)
			if c.Link != "" {
				x.Reason = "a link to " + c.Target + ", which stays as it is"
			}
		case core.ActionReplaceLink:
			x.DeadLinks = append(x.DeadLinks, ImportLink{Path: c.Destination, Target: c.Target})
		case core.ActionDelete, core.ActionRetire:
			x.Deleted = append(x.Deleted, rel)
		case core.ActionRelease, core.ActionReleaseOther:
			x.Released = append(x.Released, rel)
		case core.ActionNone:
			if c.Adopts {
				x.Taken = append(x.Taken, rel)
			} else {
				unchanged++
			}
		}
	}
	if single {
		if !touched[it.Files[0].Path] {
			x.Kept = []string{it.Files[0].Path}
		}
	} else {
		for _, f := range it.Files {
			if !touched[f.Path] {
				x.Kept = append(x.Kept, f.Path)
			}
		}
	}
	unread := ""
	if x.Present && len(it.Files) == 0 && it.State != FoundLinked {
		unread = "; its other files were not read (" + it.Reason + ") and stay"
	}
	set := func(e ImportEffect, reason string) {
		x.Effect = e
		if x.Reason == "" {
			x.Reason = reason
		}
		x.Reason += unread
	}
	switch {
	case len(reasons) > 0 && link:
		set(EffectHandover, strings.Join(reasons, "; "))
	case len(reasons) > 0:
		set(EffectFails, strings.Join(reasons, "; "))
	case selected && failed:
		set(EffectFails, why)
	case len(x.Replaced) > 0:
		set(EffectReplace, s.contentChange(ctx, loc, src, it))
	case len(x.DeadLinks) > 0:
		set(EffectReplace, "a link that leads to nothing is there; a file replaces it, without a backup")
	case len(x.Created) > 0 && x.Present:
		set(EffectReplace, "files are added to it")
	case len(x.Created) > 0:
		set(EffectCreate, "nothing is there yet")
	case len(x.Deleted) > 0 && !selected:
		set(EffectDelete, "an earlier install placed it, and install.yml does not select it for "+x.Runtime)
	case len(x.Deleted) > 0:
		set(EffectReplace, "files of an earlier install go")
	case len(x.Taken) > 0:
		set(EffectTakeOver, "equal files are there")
	case unchanged > 0:
		set(EffectUnchanged, "an earlier install placed equal files")
	default:
		set(EffectNone, "install.yml does not select it for "+x.Runtime)
	}
}

// ContentDiffers is the Reason of a replaced copy when there is no more to
// say about it.
const ContentDiffers = "its content differs"

// contentChange says what a replaced copy loses. For a runtime's own form
// of an agent definition that is a list of keys.
func (s *Session) contentChange(ctx context.Context, loc adapters.Location, src ImportCopy, it InventoryItem) string {
	if loc.Translate != nil && !src.Translated && it.State == FoundOK {
		if lost, changed, why := s.reader(ctx).translated(loc, src.InventoryItem, &it); why != "" {
			return why
		} else if lost != nil || changed != nil {
			return keyChanges(lost, changed)
		}
	}
	return ContentDiffers
}

// settingsOf words the forecast of a settings file by key, without a
// value: settings and hook commands can hold secrets.
func settingsOf(c core.Change, view InventoryView) ImportSettings {
	x := ImportSettings{Runtime: c.Owner, Path: c.Destination, Effect: EffectNone}
	if x.Runtime == "" {
		x.Runtime = runtimeAt(c.Destination, view.Home)
	}
	switch c.Action {
	case core.ActionRefuse:
		x.Effect, x.Reason = EffectFails, c.Reason
		if c.Link != "" {
			x.Effect = EffectHandover
		}
	case core.ActionCreate:
		x.Effect, x.Reason = EffectCreate, "the file is created"
	case core.ActionReplace:
		x.Effect, x.Reason = EffectReplace, "only these keys are concerned, and the rest of the file stays"
	case core.ActionNone:
		if c.Adopts {
			x.Effect, x.Reason = EffectTakeOver, "nothing is written, but DotCrate starts to manage these keys"
		}
	case core.ActionRelease:
		x.Effect, x.Reason = EffectNone, "it stays as it is: "+c.Reason
	}
	for _, k := range c.Keys {
		what := map[string]string{
			core.ChangeAdd: "is added", core.ChangeSet: "is updated", core.ChangeRemove: "is removed",
			core.ChangeAdopt: adoptedKey,
			core.ChangeLeave: "stays, since it was edited", core.ChangeParent: "is removed, since it is left empty",
		}[k.Op]
		switch {
		case k.Foreign:
			what = "REPLACES what the user or another tool registered there, after a backup of the file"
		case k.LocalEdit:
			what = "replaces a local edit of what DotCrate wrote, after a backup of the file"
		}
		x.Keys = append(x.Keys, k.Key+" "+what)
	}
	x.Adopted = adopted(c)
	return x
}

const adoptedKey = "keeps its value, which equals the planned one, and becomes DotCrate's: a later dotcrate uninstall removes it"

// adopted lists the keys that install starts to manage as they are.
func adopted(c core.Change) []string {
	var out []string
	for _, k := range c.Keys {
		if k.Op == core.ChangeAdopt {
			out = append(out, k.Key)
		}
	}
	return out
}

var effectOf = map[core.Action]ImportEffect{
	core.ActionNone:   EffectTakeOver, // listed only when it adopts
	core.ActionCreate: EffectCreate, core.ActionReplace: EffectReplace, core.ActionReplaceLink: EffectReplace, core.ActionDelete: EffectDelete, core.ActionRetire: EffectDelete,
	core.ActionRelease: EffectNone, core.ActionReleaseOther: EffectNone,
}

func whatOf(c core.Change) string {
	if c.Merge {
		var out []string
		if c.Action != core.ActionNone {
			out = append(out, "settings keys change")
		}
		for _, k := range adopted(c) {
			out = append(out, k+" "+adoptedKey)
		}
		return strings.Join(out, "; ")
	}
	switch c.Action {
	case core.ActionNone:
		return "equal already, so not written, but it becomes DotCrate's: a later dotcrate uninstall removes it"
	case core.ActionCreate:
		return "created"
	case core.ActionReplace:
		return "replaced after a backup"
	case core.ActionReplaceLink:
		return "a link to " + c.Target + ", which does not exist now, is replaced WITHOUT A BACKUP"
	case core.ActionDelete:
		return "deleted; an earlier install placed it"
	case core.ActionRetire:
		return "deleted after a backup: " + c.Reason
	}
	return "stays, and is no longer managed: " + c.Reason
}

// keyChanges says which keys of a runtime's own agent definition an
// install drops or overwrites, by name.
func keyChanges(lost, changed []string) string {
	var out []string
	if len(lost) > 0 {
		out = append(out, "loses "+strings.Join(lost, ", "))
	}
	if len(changed) > 0 {
		out = append(out, "changes "+strings.Join(changed, ", "))
	}
	return "its own form " + strings.Join(out, " and ")
}
