// dotcrate is DotCrate's CLI: plain verbs on one composed, validated plan.
package main

import (
	"errors"
	"flag"
	"os"
	"slices"

	"github.com/charmbracelet/x/term"
	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/version"
)

// command is one dotcrate verb, ready to run against a config directory and
// a home directory. What it returns is printed once, by dotcrate: the
// screen on stdout, and an error on stderr (explain). With errReported the
// screen says already what is wrong.
type command func(cfg plan.Config, home string) (screen, error)

// invocation is a command line that dotcrate understands.
type invocation struct {
	verb string
	arg  string  // init's directory
	part bool    // the verb did not do all it can: next can name it again
	run  command // nil for what needs no config: then says is all
	says screen
}

// parsers read the arguments of each verb.
var parsers = map[string]func(args []string, interactive bool) (invocation, error){
	"add":       parseAdd,
	"check":     parseCheck,
	"history":   parseHistory,
	"import":    parseImport,
	"init":      parseInit,
	"install":   parseInstall,
	"review":    parseReview,
	"status":    parseStatus,
	"tui":       parseTUI,
	"uninstall": parseUninstall,
	"update":    parseUpdate,
}

// removed maps a verb dotcrate no longer has to the one that replaced it.
var removed = map[string]hint{
	"up":    {"dotcrate install", ""},
	"fetch": {"dotcrate install", "fetches when upstream/ is out of sync"},
	"plan":  {"dotcrate install --dry-run", ""},
	"lock":  {"dotcrate update", ""},
	"vet":   {"dotcrate review", ""},
}

func main() {
	os.Exit(dotcrate(os.Args[1:], isTerminal(os.Stdin) && isTerminal(os.Stdout)))
}

// dotcrate runs one command line and returns its exit code: 2 for one that
// it does not understand, 1 when it did not do what was asked or when the
// verb fails on what it found, else 0.
func dotcrate(args []string, interactive bool) int {
	inv, err := route(args, interactive)
	if err != nil {
		_ = show(os.Stderr, explain("", err))
		return 2
	}
	s, err := inv.start()
	if serr := show(os.Stdout, s); serr != nil && err == nil {
		err = serr
	}
	if err == nil {
		return 0
	}
	if !errors.Is(err, errReported) {
		_ = show(os.Stderr, explain("", err))
	}
	return 1
}

// route picks the command for args. Bare dotcrate opens the TUI only when
// stdin and stdout are terminals, so a pipeline gets the overview and exit
// 2 instead of hanging.
func route(args []string, interactive bool) (invocation, error) {
	if len(args) == 0 {
		if interactive {
			return invocation{verb: "tui", run: tuiCommand(true)}, nil
		}
		return invocation{}, failure{overview(), errors.New("no command")}
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "--version":
		return invocation{says: screen{head: plain("dotcrate " + version.String())}}, nil
	case "--help", "-h", "help":
		if len(rest) == 0 || slices.Contains([]string{"--help", "-h", "help"}, rest[0]) {
			return invocation{says: overview()}, nil
		}
		verb, rest = rest[0], []string{"--help"}
	}
	if to, was := removed[verb]; was {
		return invocation{}, misuse("dotcrate "+verb+" is gone", to)
	}
	parse, known := parsers[verb]
	if !known {
		return invocation{}, misuse(`"`+verb+`" is not a command`, hint{"dotcrate --help", ""})
	}
	inv, err := parse(rest, interactive)
	if errors.Is(err, flag.ErrHelp) {
		return invocation{says: helpFor(verb)}, nil
	}
	if err != nil {
		return invocation{}, err
	}
	inv.verb = verb
	return inv, nil
}

// isTerminal asks the terminal driver: /dev/null is a character device
// too, so the file mode cannot tell.
func isTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// start runs the verb against the config that it finds.
func (inv invocation) start() (screen, error) {
	if inv.run == nil {
		return inv.says, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return screen{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return screen{}, err
	}
	userConfig, err := configdir.UserDir(home)
	if err != nil {
		return screen{}, err
	}
	repo, err := configFor(inv.verb, inv.arg, os.Getenv, cwd, userConfig)
	if err != nil {
		return screen{}, noConfig(err, home, userConfig)
	}
	return inv.on(plan.Config{RepoRoot: repo}, home)
}

// on runs the verb against cfg. A verb that names no next step gets the one
// that the config needs now.
func (inv invocation) on(cfg plan.Config, home string) (screen, error) {
	s, err := inv.run(cfg, home)
	if err != nil && !errors.Is(err, errReported) {
		err = failure{explain(home, err), err}
	}
	if s.head != "" && s.next == nil && (err == nil || errors.Is(err, errReported)) {
		if s.next = nextAfter(inv, cfg.RepoRoot, home); len(s.next) == 0 {
			s.next = s.otherwise
		}
	}
	return s, err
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
	return func(cfg plan.Config, home string) (screen, error) {
		release, err := acquire(core.RepoLockPath(home, cfg.RepoRoot))
		if err != nil {
			return screen{}, err
		}
		defer release()
		return fn(cfg, home)
	}
}
