package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// importArgs is dotcrate import's command line: import [<type>/<name>]
// [--from <runtime>] [--apply <preview>]. An empty name lists what there
// is.
type importArgs struct {
	typ, name, from, apply string
}

// parseImport reads the arguments after "import"; flags may come before
// or after the component.
func parseImport(args []string) (importArgs, error) {
	var a importArgs
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&a.from, "from", "", "")
	fs.StringVar(&a.apply, "apply", "", "")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return a, err
		}
		if fs.NArg() == 0 {
			break
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
	var empty error
	fs.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = fmt.Errorf("--%s needs a value", f.Name)
		}
	})
	switch {
	case empty != nil:
		return a, empty
	case len(rest) > 1:
		return a, errors.New("takes one component; import them one at a time")
	case len(rest) == 0 && (a.from != "" || a.apply != ""):
		return a, errors.New("--from and --apply need a component")
	case len(rest) == 0:
		return a, nil
	}
	var ok bool
	a.typ, a.name, ok = strings.Cut(rest[0], "/")
	if !ok || a.name == "" || !slices.Contains([]string{"skills", "agents", "hooks"}, a.typ) {
		return a, fmt.Errorf("%q is not skills/<name>, agents/<name> or hooks/<name>", rest[0])
	}
	return a, nil
}

// importCommand lists what the runtimes' directories hold, previews the
// import of one component, or, with the ID a preview printed, copies that
// component into the config. It goes through the facade, which takes the
// locks itself. It never installs.
func importCommand(a importArgs) command {
	run := runImport(a)
	return func(cfg plan.Config, home string) error {
		if err := run(cfg, home); err != nil {
			return oneLineError{err}
		}
		return nil
	}
}

// oneLineError prints on one line: a file name that an import met can
// hold a line break, and its second half would read as output of its own.
type oneLineError struct{ error }

func (e oneLineError) Error() string { return textfmt.EscapeLine(e.error.Error()) }
func (e oneLineError) Unwrap() error { return e.error }

func runImport(a importArgs) command {
	return func(cfg plan.Config, home string) error {
		// each of them ends the run in order, which removes the staged copy
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return err
		}
		if a.name == "" {
			l, err := s.Imports(ctx)
			if err != nil {
				return err
			}
			printLines(listingLines(l))
			return nil
		}
		if a.apply != "" {
			rep, err := s.Import(ctx, app.ComponentType(a.typ), a.name, a.from, a.apply)
			return reportImport(a, rep, err)
		}
		p, err := s.PreviewImport(ctx, app.ComponentType(a.typ), a.name, a.from)
		if err != nil {
			return err
		}
		printLines(previewLines(p))
		return nil
	}
}

// reportImport prints what an import did and what can follow it.
func reportImport(a importArgs, rep app.ImportReport, err error) error {
	id, from := a.typ+"/"+a.name, ""
	if a.from != "" {
		from = " --from " + a.from
	}
	if errors.Is(err, app.ErrStaleImport) {
		return fmt.Errorf("%w; nothing was imported. Run dotcrate import %s%s again and read the new preview", err, id, from)
	}
	if err != nil {
		return err
	}
	dest := filepath.Join(rep.Preview.ConfigDir, filepath.FromSlash(rep.Preview.Dest))
	if rep.Already {
		printLines([]string{"the config already has " + id + " with equal files: " + dest + "; nothing was copied"})
		return nil
	}
	lines := []string{fmt.Sprintf("imported %s: copied %s to %s", id, textfmt.Plural(len(rep.Preview.Files), "file"), dest)}
	bad := 0
	for _, f := range rep.Findings {
		if f.Level == "error" {
			bad++
		}
		lines = append(lines, strings.Join([]string{f.Level, f.Gate, f.Path, f.Message}, "|"))
	}
	lines = append(lines, "nothing was installed, and install.yml is unchanged", "to undo: delete "+dest)
	if bad > 0 {
		printLines(lines)
		return fmt.Errorf("check reports %d new error(s) above; fix them or undo the import before dotcrate install", bad)
	}
	printLines(append(lines, "see what an install would do: dotcrate install --dry-run"))
	return nil
}

// printLines prints one escaped line each: a file name can hold control
// characters.
func printLines(lines []string) {
	for _, l := range lines {
		fmt.Println(textfmt.EscapeLine(l))
	}
}

// listingLines is what bare dotcrate import prints.
func listingLines(l app.ImportListing) []string {
	var out []string
	if l.RecordsError != "" {
		out = append(out, "nothing can be imported: DotCrate's install records cannot be read, so no ownership is known: "+l.RecordsError)
	}
	for _, c := range l.Components {
		out = append(out, fmt.Sprintf("%s/%s", c.Type, c.Name))
		for _, p := range c.Copies {
			content := "content unknown"
			if p.Variant > 0 {
				content = fmt.Sprintf("content %d", p.Variant)
			} else if p.Translated && p.State == app.FoundOK {
				content = "own form"
			}
			out = append(out, fmt.Sprintf("  %-11s %-15s %s", p.Runtime, content, p.Path))
			out = append(out, "    owner: "+p.Owner)
			if p.Variant == 1 && len(p.Differs) > 0 {
				out = append(out, "    equal text, but compared with the first copy: "+strings.Join(p.Differs, ", "))
			}
			if p.Variant > 1 {
				out = append(out, "    compared with content 1: "+strings.Join(p.Differs, ", "))
			}
			if len(p.Lost)+len(p.Changed) > 0 {
				out = append(out, "    written from content 1, it would"+keysLine(p.Lost, p.Changed))
			}
			if p.TranslateError != "" {
				out = append(out, "    written from content 1: "+p.TranslateError)
			}
			if p.Blocked != "" {
				out = append(out, "    cannot be imported: "+p.Blocked)
			}
		}
		if c.Config != nil {
			out = append(out, "  "+configLine(*c.Config))
		}
	}
	if l.Managed > 0 {
		out = append(out, textfmt.Plural(l.Managed, "more component")+" here that DotCrate already manages")
	}
	if len(l.Notes) > 0 {
		out = append(out, "Not components, so not imported:")
		for _, n := range l.Notes {
			out = append(out, fmt.Sprintf("  %-11s %s: %s", n.Runtime, n.Path, n.Text))
		}
	}
	if len(l.Components) == 0 {
		return append(out, "no component to import")
	}
	return append(out, "preview one with: dotcrate import <type>/<name> [--from <runtime>]; nothing is written")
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

func configLine(c app.ImportConfig) string {
	from := "its own"
	if c.Origin != "own" {
		from = "one vendored from " + c.Origin
	}
	switch {
	case c.Variant > 0 && len(c.Differs) > 0:
		return fmt.Sprintf("the config has %s, equal to content %d, but %s", from, c.Variant, strings.Join(c.Differs, ", "))
	case c.Variant > 0:
		return fmt.Sprintf("the config has %s, equal to content %d", from, c.Variant)
	case len(c.Differs) > 0:
		return fmt.Sprintf("the config has %s, compared with content 1: %s", from, strings.Join(c.Differs, ", "))
	}
	return fmt.Sprintf("the config has %s, not compared", from)
}

// previewLines says what the import copies, what the next install would
// do, what stays as it is, and how to undo each step.
func previewLines(p app.ImportPreview) []string {
	id := fmt.Sprintf("%s/%s", p.Type, p.Name)
	dest := filepath.Join(p.ConfigDir, filepath.FromSlash(p.Dest))
	out := []string{
		fmt.Sprintf("PREVIEW: import %s from %s. Nothing has been written.", id, p.Runtime),
		"  read from: " + p.Path,
		"  owner now: " + p.Owner,
		"",
	}
	if p.InConfig {
		out = append(out, "The config already has it with equal files: "+dest, "There is nothing to copy.")
	} else {
		out = append(out, fmt.Sprintf("1. The import copies %s into the config, and writes nothing else:", textfmt.Plural(len(p.Files), "file")))
		for _, f := range p.Files {
			mode := ""
			if f.Executable {
				mode = ", executable"
			}
			out = append(out, fmt.Sprintf("  copy %s -> %s (%d bytes%s)", f.From, filepath.Join(p.ConfigDir, filepath.FromSlash(f.To)), f.Size, mode))
		}
	}

	for _, f := range p.Findings {
		out = append(out, "  check says: "+strings.Join([]string{f.Level, f.Gate, f.Path, f.Message}, "|"))
	}
	out = append(out, "  DotCrate refuses a component that holds a file named like a credential, but does not look for secrets inside a file. Read the files before you share the config.")

	out = append(out, "", "2. The next dotcrate install is a separate step.")
	for _, f := range p.Fetches {
		out = append(out, "  It first fetches upstream/"+f+", which this preview reads as it is now.")
	}
	if len(p.Refused) > 0 {
		out = append(out, "  INSTALL REFUSES TO RUN, for every component, until this is solved:")
		for _, r := range p.Refused {
			line := "  - " + r.Reason
			if r.Already {
				line += " (also without this import)"
			}
			out = append(out, line)
		}
		out = append(out, "  You can also leave this component out for a runtime in install.yml. Once nothing is in the way, install does this:")
	} else {
		out = append(out, "  It does this:")
	}
	var stays, absent []string
	owned, keys := false, false
	for _, t := range p.Targets {
		if t.Effect == app.EffectNone {
			if t.Present {
				stays = append(stays, fmt.Sprintf("  %s (%s)", t.Path, t.Reason))
			} else {
				absent = append(absent, t.Runtime)
			}
			if len(t.Released) == 0 {
				continue
			}
		}
		owned = owned || t.Effect != app.EffectDelete && t.Effect != app.EffectNone
		out = append(out, "  "+effectLine(t))
		for _, l := range []struct {
			what  string
			files []string
		}{
			{"equal, taken over", t.Taken}, {"added", t.Created}, {"replaced after a backup", t.Replaced},
			{"DELETED, an earlier install placed it", t.Deleted},
			{"stays, edited since an earlier install, no longer DotCrate's", t.Released},
			{"stays, not DotCrate's", t.Kept},
		} {
			for _, f := range l.files {
				out = append(out, "    "+l.what+": "+f)
			}
		}
	}
	for _, t := range p.Targets {
		for _, l := range t.DeadLinks {
			out = append(out, fmt.Sprintf("  NO BACKUP   %s is a link to %s, which does not exist now; install replaces the link, so note where it leads", l.Path, l.Target))
		}
	}
	for _, x := range p.Settings {
		out = append(out, fmt.Sprintf("  %-11s %s: %s (%s)", x.Runtime, x.Path, effectWords[x.Effect], x.Reason))
		keys = keys || x.Effect == app.EffectCreate || x.Effect == app.EffectReplace || x.Effect == app.EffectTakeOver
		for _, k := range x.Keys {
			out = append(out, "    "+k)
		}
	}
	for _, o := range p.Others {
		line := "  also        " + o.Path + ": " + o.What
		if o.Already {
			line += " (also without this import)"
		}
		out = append(out, line)
	}
	switch {
	case owned:
		out = append(out, "  The component's files there are then DotCrate's, so a later dotcrate uninstall removes them.")
	default:
		out = append(out, fmt.Sprintf("  It installs %s nowhere: install.yml selects it for no runtime. To install it there, add %q to the runtime's %s list or to the preset it uses, or take it out of exclude.", id, p.Name, p.Type))
	}

	if keys {
		out = append(out, "  The settings keys above that install adds, replaces, updates or takes over are then DotCrate's too, so a later dotcrate uninstall removes them, and not the rest of the file.")
	}

	out = append(out, "", "What stays as it is:")
	out = append(out, stays...)
	if len(absent) > 0 {
		out = append(out, "  "+strings.Join(absent, ", ")+": install.yml does not select it there")
	}
	out = append(out,
		"  install.yml, sources.yml, upstream/ and every other file in the config",
		"  every file in the runtimes' directories, until you run dotcrate install",
		"",
		"To undo:")
	if !p.InConfig {
		out = append(out, "  before an install: delete "+dest+"; no runtime has changed")
	}
	out = append(out,
		"  after an install: keep a copy of "+dest+", delete it there, take its name out of install.yml if a list names it, and run dotcrate install; that removes the files it manages from the runtimes, so then put your copy back where you want it",
		"  files that install replaced are in DotCrate's backups")
	if p.InConfig {
		return out
	}
	return append(out, "", fmt.Sprintf("Import exactly this with: dotcrate import %s --from %s --apply %s", id, p.Runtime, p.ID))
}

var effectWords = map[app.ImportEffect]string{
	app.EffectNone:      "stays",
	app.EffectCreate:    "created",
	app.EffectTakeOver:  "taken over",
	app.EffectUnchanged: "unchanged",
	app.EffectReplace:   "changed",
	app.EffectDelete:    "DELETED",
	app.EffectHandover:  "HANDOVER NEEDED",
	app.EffectFails:     "REFUSED",
}

func effectLine(t app.ImportTarget) string {
	return fmt.Sprintf("%-11s %s: %s (%s)", t.Runtime, t.Path, effectWords[t.Effect], t.Reason)
}
