// dotcrate is DotCrate's CLI: plain verbs on one composed, validated plan.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/version"
	"github.com/dboeter/dotcrate/internal/vet"
)

// command is one dotcrate verb: it runs against a repo root and a home dir.
type command func(cfg plan.Config, home string) error

var commands = map[string]command{
	"init":   withRepoLock(initCommand),
	"check":  withRepoReadLock(runCheck),
	"update": withRepoLock(updateCommand("", "", "")), // with a source or a flag: route
	// install may fetch, which rewrites upstream/: exclusive
	"install":   withRepoLock(runInstall),
	"uninstall": withRepoReadLock(runUninstall),
	"status":    runStatus, // the facade takes the lock
	"history":   historyCommand(""),
}

// removed maps a verb dotcrate no longer has to the one that replaced it.
var removed = map[string]string{
	"up":    "dotcrate install",
	"fetch": "dotcrate install, which fetches when upstream/ is out of sync",
	"plan":  "dotcrate install --dry-run",
	"lock":  "dotcrate update",
	"vet":   "dotcrate review",
}

const usage = "usage: dotcrate [tui|init [dir]|add [<git-url>|<source>] [--ref R] [--name N] [--pick P,...]|import [<type>/<name>] [--from <runtime>] [--apply <preview>]|update [<source>] [--ref R] [--note <reason>]|history [<source>]|review [<origin>/<name>]|check|install [--dry-run [--verbose]]|uninstall|status [--strict|--runtimes]|--version]"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" { // needs no config
		fmt.Println("dotcrate " + version.String())
		return
	}
	run, verb, arg, err := route(os.Args, isTerminal(os.Stdin) && isTerminal(os.Stdout))
	if run == nil {
		if err != nil {
			fmt.Fprintln(os.Stderr, errorLine(err))
		}
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	next, err := runResolved(run, verb, arg)
	if err != nil {
		fmt.Fprintln(os.Stderr, errorLine(err))
	}
	if next != "" {
		fmt.Fprintln(os.Stderr, next)
	}
	if err != nil {
		os.Exit(1)
	}
}

// errorLine is how dotcrate prints a failure, escaped: an error can name a
// component, and a name can hold control characters.
func errorLine(err error) string { return "dotcrate: " + textfmt.Escape(err.Error()) }

// route picks the command for args. Bare dotcrate opens the TUI only when
// stdin and stdout are terminals, so a pipeline gets usage and exit 2
// instead of hanging. A nil command means usage; err, when set, says
// what was wrong with the arguments.
func route(args []string, interactive bool) (command, string, string, error) {
	switch {
	case len(args) == 1 && interactive, len(args) == 2 && args[1] == "tui":
		return tuiCommand(interactive), "tui", "", nil
	case len(args) >= 2 && removed[args[1]] != "":
		return nil, "", "", fmt.Errorf("dotcrate %s is gone: use %s", args[1], removed[args[1]])
	case len(args) == 2 && commands[args[1]] != nil:
		return commands[args[1]], args[1], "", nil
	case len(args) >= 2 && args[1] == "update":
		source, ref, note, err := parseUpdate(args[2:])
		if err != nil {
			return nil, "", "", fmt.Errorf("update: %w", err)
		}
		return withRepoLock(updateCommand(source, ref, note)), "update", source, nil
	case len(args) == 3 && args[1] == "history":
		return historyCommand(args[2]), "history", args[2], nil
	case len(args) == 3 && args[1] == "init":
		return commands["init"], "init", args[2], nil
	case len(args) >= 2 && args[1] == "add":
		a, err := parseAdd(args[2:])
		if err != nil {
			return nil, "", "", fmt.Errorf("add: %w", err)
		}
		return addCommand(a, interactive), "add", "", nil
	case len(args) >= 2 && args[1] == "import":
		a, err := parseImport(args[2:])
		if err != nil {
			return nil, "", "", fmt.Errorf("import: %w", err)
		}
		return importCommand(a), "import", "", nil
	case (len(args) == 2 || len(args) == 3) && args[1] == "review":
		key := ""
		if len(args) == 3 {
			key = args[2]
		}
		return reviewCommand(key, interactive), "review", "", nil
	case len(args) == 3 && args[1] == "status" && args[2] == "--strict":
		return strictStatus, "status", "", nil
	case len(args) == 3 && args[1] == "status" && args[2] == "--runtimes":
		return runtimeStatus, "status", "--runtimes", nil
	case len(args) == 3 && args[1] == "install" && args[2] == "--dry-run":
		return withRepoReadLock(dryRunCommand(false)), "install", "--dry-run", nil // applied nothing: next may be install
	case len(args) == 4 && args[1] == "install" && slices.Contains(args, "--dry-run") && slices.Contains(args, "--verbose"):
		return withRepoReadLock(dryRunCommand(true)), "install", "--dry-run", nil
	case len(args) > 2 && args[1] == "install" && slices.Contains(args, "--explain"):
		return nil, "", "", errors.New("install --explain is gone: use dotcrate install --dry-run --verbose")
	}
	return nil, "", "", nil
}

// isTerminal asks the terminal driver: /dev/null is a character device
// too, so the file mode cannot tell.
func isTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// runResolved runs verb against the config it resolves and returns the
// next-step line to print after the verb's own output, success or not.
func runResolved(run command, verb, arg string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	userConfig, err := configdir.UserDir(home)
	if err != nil {
		return "", err
	}
	repo, err := configFor(verb, arg, os.Getenv, cwd, userConfig)
	if err != nil {
		return "", err
	}
	if err := run(plan.Config{RepoRoot: repo}, home); err != nil {
		if verb == "init" {
			return "", err // init refused: the config it would name is not new
		}
		return nextLine(verb, arg, repo, home), err
	}
	return nextLine(verb, arg, repo, home), nil
}

// configFor picks the config directory verb runs against. init writes a
// new config, so it takes the directory configdir.ForInit names, which
// need not exist; every other verb needs a config that is there.
func configFor(verb, arg string, getenv func(string) string, cwd, userConfig string) (string, error) {
	if verb == "init" {
		return configdir.ForInit(arg, getenv, cwd, userConfig), nil
	}
	return configdir.Resolve(getenv, cwd, userConfig)
}

func initCommand(cfg plan.Config, home string) error {
	if err := initRepo(cfg.RepoRoot, home); err != nil {
		return err
	}
	fmt.Println("initialized empty config in", cfg.RepoRoot)
	return nil
}

// dryRunCommand is dotcrate install --dry-run: it lists what install would
// change on stdout, and fetches and writes nothing (ADR 0024). verbose
// prints the whole plan before that. On stderr it says what install would
// do first (fetch) or why it would refuse, and it fails when install would
// refuse, or when the plan cannot be read until that fetch has run.
func dryRunCommand(verbose bool) command {
	return func(cfg plan.Config, home string) error {
		// what install would fetch comes first: the plan may read a
		// component only that fetch brings
		var noLock error
		if _, err := os.Stat(manifest.LockPath(cfg.RepoRoot)); errors.Is(err, fs.ErrNotExist) {
			names, err := manifest.LoadSourceNames(cfg.RepoRoot)
			if err != nil {
				return err
			}
			if len(names) > 0 {
				noLock = fmt.Errorf("install would refuse: %w", fetch.ErrNoLock)
			}
		}
		var stale []string
		if noLock == nil {
			var err error
			if stale, err = fetch.Stale(cfg.RepoRoot, core.SnapshotDir(home, cfg.RepoRoot)); err != nil {
				return err
			}
		}
		for _, name := range stale {
			fmt.Fprintf(os.Stderr, "note: upstream/%s is out of sync with %s; install fetches it first, and this dry run reads it as it is now\n", textfmt.EscapeLine(name), manifest.LockName)
		}
		records, err := validPlan(cfg, home)
		if err != nil && len(stale) > 0 {
			return fmt.Errorf("cannot show the plan before install fetches upstream/%s: %w", textfmt.EscapeLine(strings.Join(stale, ", upstream/")), err)
		}
		if err != nil {
			return err
		}
		if verbose {
			lines, err := recordLines(cfg, records)
			if err != nil {
				return err
			}
			for _, l := range lines {
				fmt.Println(l)
			}
		}
		keys, unmergeable, err := keyLines(cfg, home, records)
		if err != nil {
			return err
		}
		changes, err := core.Forecast(cfg, home, records)
		if err != nil {
			return err
		}
		verdicts, _ := core.Status(cfg, home, records) // changes has a refusal for what this cannot read
		lines := slices.Concat(fileLines(changes), keys, takenOverLines(changes, home), goneLines(verdicts))
		if len(lines) == 0 && len(stale) == 0 && noLock == nil { // else more can change than this shows
			lines = []string{"no changes"}
		}
		if verbose && len(records) > 0 && len(lines) > 0 {
			fmt.Println()
		}
		printLines(lines)
		if noLock != nil {
			return noLock
		}
		findings, err := check.ForInstall(cfg, home)
		if err != nil {
			return err
		}
		failed := false
		for _, f := range findings {
			fmt.Fprintln(os.Stderr, textfmt.EscapeLine(f.String()))
			failed = failed || f.Level == check.LevelError
		}
		if failed {
			return errors.New("install would refuse: check failed")
		}
		if err := vet.Gate(cfg); err != nil {
			return fmt.Errorf("install would refuse: %w", err)
		}
		if unmergeable != nil {
			return fmt.Errorf("install would refuse: %w", unmergeable)
		}
		for _, c := range changes {
			if c.Action == core.ActionRefuse {
				return fmt.Errorf("install would refuse: %s", c.Reason)
			}
		}
		return nil
	}
}

// fileLines lists each file that install creates ("+"), replaces ("~"),
// removes ("-") or leaves behind ("!"), and each thing in the way that
// stops it ("!").
func fileLines(changes []core.Change) []string {
	lines := []string{"files"}
	for _, c := range changes {
		// one linked directory stops every file below it: name it once
		if l := fileLine(c); l != "" && !slices.Contains(lines, "  "+l) {
			lines = append(lines, "  "+l)
		}
	}
	if len(lines) == 1 {
		return nil
	}
	return lines
}

// fileLine is empty for a file that stays as it is, and for a change that
// keyLines or takenOverLines shows.
func fileLine(c core.Change) string {
	if c.Merge {
		return ""
	}
	note := ""
	if c.Owner == "shared" { // the plan has one record that serves no runtime
		note = " (dotcrate's own list of your skills)"
	}
	switch c.Action {
	case core.ActionCreate:
		return "+ " + c.Destination + note
	case core.ActionReplaceLink:
		return "~ " + c.Destination + " (replaces a link to " + c.Target + ", which does not exist)"
	case core.ActionReplace:
		switch {
		case c.Link != "":
			note = " (replaces a link to " + c.Target + ", which stays unchanged)"
		case c.LocalEdit && c.Managed:
			note = " (overwrites a local edit, after a backup)"
		case c.LocalEdit:
			note = " (overwrites a file dotcrate has no record of placing, after a backup)"
		}
		return "~ " + c.Destination + note
	case core.ActionDelete:
		return "- " + c.Destination
	case core.ActionRetire:
		return "- " + c.Destination + " (after a backup: " + c.Reason + ")"
	case core.ActionRelease, core.ActionReleaseOther:
		return "! " + c.Destination + " left in place (" + c.Reason + ")"
	case core.ActionRefuse:
		if c.Link != "" {
			return "! " + c.Link + " stops the install: it is a link to " + c.Target + "; replace it with a real directory first"
		}
		return "! " + c.Destination + " stops the install: " + c.Reason
	}
	return ""
}

// keyLines lists, per settings file, each owned path install would change,
// one line each, indented under the file:
// "+ path = new", "~ path = old -> new", "- path (was old)", "- path
// (a parent dotcrate created, left empty)", or "! path left in place
// (edited)", or "= path taken over as it is". A destination install cannot merge
// gets "! cannot merge: reason"; for a planned one the first such reason
// comes back, since install refuses it.
func keyLines(cfg plan.Config, home string, records []plan.Record) (lines []string, refused, err error) {
	dests, err := core.MergeChanges(cfg, home, records)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range dests {
		head := "settings " + d.Destination
		if !d.Planned {
			head += " (no longer planned: install removes its owned keys)"
		}
		lines = append(lines, head)
		if d.Err != nil {
			lines = append(lines, "  ! cannot merge: "+d.Err.Error())
			if d.Planned && refused == nil {
				refused = d.Err
			}
			continue
		}
		for _, c := range d.Changes {
			lines = append(lines, "  "+keyChangeLine(c))
		}
	}
	return lines, refused, nil
}

// takenOverLines lists the files that hold the planned content already and
// that install starts to manage: an uninstall then removes them. It leaves
// out dotcrate's own.
func takenOverLines(changes []core.Change, home string) []string {
	lines := []string{"files taken over as they are (install writes nothing; uninstall then removes them)"}
	for _, c := range changes {
		if c.Adopts && !c.Merge && !strings.HasPrefix(c.Destination, core.StateDir(home)+string(filepath.Separator)) {
			lines = append(lines, "  = "+c.Destination)
		}
	}
	if len(lines) == 1 {
		return nil
	}
	return lines
}

// goneLines lists each file and settings key that the plan dropped and that
// is already gone. Status reports it as STALE until install drops the record.
func goneLines(verdicts []core.Verdict) []string {
	lines := []string{"already gone (install only drops dotcrate's record of it)"}
	for _, v := range verdicts {
		if v.Code != core.StatusStale || v.Action != core.ActionNone {
			continue
		}
		line := "  - " + v.Destination
		if v.Key != "" {
			line += "#" + v.Key
		}
		lines = append(lines, line)
	}
	if len(lines) == 1 {
		return nil
	}
	return lines
}

func keyChangeLine(c core.KeyChange) string {
	switch c.Op {
	case core.ChangeAdd:
		return "+ " + c.Key + " = " + c.New
	case core.ChangeSet:
		line := "~ " + c.Key + " = " + c.Old + " -> " + c.New
		if c.LocalEdit {
			line += " (overwrites a local edit, after a backup)"
		}
		return line
	case core.ChangeRemove:
		return "- " + c.Key + " (was " + c.Old + ")"
	case core.ChangeAdopt:
		return "= " + c.Key + " taken over as it is (install writes nothing; uninstall then removes it)"
	case core.ChangeParent:
		return "- " + c.Key + " (a parent dotcrate created, left empty)"
	default:
		return "! " + c.Key + " left in place (edited since dotcrate wrote it): " + c.Old
	}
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
func recordLines(cfg plan.Config, records []plan.Record) ([]string, error) {
	inst, err := cfg.LoadInstall()
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(records))
	for i, r := range records {
		lines[i] = textfmt.EscapeLine(r.Line())
		if a := r.From; a != (plan.Attribution{}) {
			why := a.Origin + "/" + a.Component
			if a.Installed != a.Component {
				why += ", override renames to " + a.Installed
			}
			l, _ := inst.Runtimes[r.Owner].List(a.Type)
			lines[i] += "\t# " + textfmt.EscapeLine(why+", selected by "+l.Why())
		}
	}
	return lines, nil
}

func runCheck(cfg plan.Config, home string) error {
	return printFindings(check.Run(cfg, home))
}

// printFindings prints one finding per line and fails on an error.
func printFindings(findings []check.Finding, err error) error {
	if err != nil {
		return err
	}
	failed := false
	for _, f := range findings {
		fmt.Println(textfmt.EscapeLine(f.String())) // one finding, one line
		if f.Level == check.LevelError {
			failed = true
		}
	}
	if failed {
		return errors.New("check failed")
	}
	return nil
}

// runInstall is the one apply verb: fetch when upstream/ is out of sync
// with the lock (never moving a pin), the gates over the selected
// components, the approval gate, then compose, validate, apply and
// verify. The facade's Run("install") runs the same steps.
func runInstall(cfg plan.Config, home string) error {
	if _, err := cfg.LoadInstall(); err != nil {
		return err // before the fetch, which writes upstream/
	}
	// Ctrl-C during the fetch returns, so what vendir left is cleaned up
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	var rec *history.Recorder
	changes, _, err := fetch.ForInstall(ctx, cfg.RepoRoot, core.SnapshotDir(home, cfg.RepoRoot), func(stale []string) {
		rec = history.Start(cfg.RepoRoot, core.HistoryPath(home, cfg.RepoRoot), history.Fetch, "", stale...)
	})
	stop()
	if rec != nil {
		finishRecord(rec, err, "")
	}
	for _, c := range changes {
		fmt.Println(textfmt.EscapeLine(c.String()))
	}
	if err != nil {
		return err
	}
	if err := printFindings(check.ForInstall(cfg, home)); err != nil {
		return err
	}
	records, err := plan.Compose(cfg, home)
	if err != nil {
		return err
	}
	if err := vet.Gate(cfg); err != nil {
		return err
	}
	notes := adapters.InstallNotes(home)
	reports, err := core.ApplyInstall(cfg, home, records)
	printLines(append(reports, notes()...))
	return err
}

func runUninstall(cfg plan.Config, home string) error {
	records, err := plan.Compose(cfg, home)
	if err != nil {
		return err
	}
	reports, err := core.ApplyUninstall(cfg, home, records)
	printLines(reports)
	return err
}

// withRepoLock runs fn holding the repo lock exclusively: fn rewrites
// upstream/ or dotcrate.lock. Only top-level commands take the repo lock;
// a second acquire in the same process would conflict with the first, so
// a command never calls another wrapped one.
func withRepoLock(fn command) command { return withLock(flock.Acquire, fn) }

// withRepoReadLock runs fn holding the repo lock shared: fn reads
// upstream/ and must not see a fetch or lock half done.
func withRepoReadLock(fn command) command { return withLock(flock.AcquireShared, fn) }

// withLock wraps fn so it runs holding the lock acquire takes on the
// config's repo lock file.
func withLock(acquire func(path string) (func(), error), fn command) command {
	return func(cfg plan.Config, home string) error {
		release, err := acquire(core.RepoLockPath(home, cfg.RepoRoot))
		if err != nil {
			return err
		}
		defer release()
		return fn(cfg, home)
	}
}
