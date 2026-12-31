// Command dotcrate-ui is dotcrate's graphical interface: it opens one config in
// one facade session and serves a JSON API for it on 127.0.0.1
// (docs/architecture/gui.md). dotcrate does not link it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/ui"
	"github.com/dboeter/dotcrate/internal/version"
)

func main() {
	noOpen := false
	if code, done := parse(os.Args[1:], os.Stdout, os.Stderr, &noOpen); done {
		os.Exit(code)
	}
	userConfig := ""
	home, err := os.UserHomeDir()
	if err == nil {
		userConfig, err = configdir.UserDir(home)
	}
	if err == nil {
		err = run(noOpen, home, userConfig)
	}
	if err != nil {
		fmt.Fprint(os.Stderr, failed(err, home, userConfig))
		os.Exit(1)
	}
}

// help and the errors read as those of dotcrate do.
const help = `dotcrate-ui, all that dotcrate does in your browser

  dotcrate-ui   opens it
  --no-open     only print its address
  --version

→ dotcrate --help   the same in your terminal
`

// parse reads the command line. done says that this is all, with the exit code.
func parse(args []string, out, errs io.Writer, noOpen *bool) (code int, done bool) {
	f := flag.NewFlagSet("dotcrate-ui", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.BoolVar(noOpen, "no-open", false, "")
	showVersion := f.Bool("version", false, "")
	err := f.Parse(args)
	words := ""
	switch {
	case errors.Is(err, flag.ErrHelp):
		_, _ = fmt.Fprint(out, help)
		return 0, true
	case err != nil:
		words = err.Error()
		if name, ok := strings.CutPrefix(words, "flag provided but not defined: -"); ok {
			words = "--" + name + " is not a flag of dotcrate-ui"
		}
	case f.NArg() > 0:
		words = fmt.Sprintf("dotcrate-ui takes no %q", f.Arg(0))
	case *showVersion:
		_, _ = fmt.Fprintln(out, "dotcrate-ui "+version.String())
		return 0, true
	default:
		return 0, false
	}
	_, _ = fmt.Fprint(errs, "✗ "+textfmt.EscapeLine(words)+"\n→ dotcrate-ui --help\n")
	return 2, true
}

// failed words why it does not start. An error can name a component, and a name
// can hold control characters.
func failed(err error, home, userConfig string) string {
	short := func(s string) string {
		if home == "" {
			return s
		}
		return strings.ReplaceAll(s, home+string(filepath.Separator), "~"+string(filepath.Separator))
	}
	if errors.Is(err, configdir.ErrNone) {
		return "✗ No config in this folder or in " + short(filepath.Join(userConfig, configdir.Name)) + "\n→ dotcrate init\n"
	}
	return "✗ " + strings.ReplaceAll(short(textfmt.EscapeError(err)), "\n", "\n  ") + "\n"
}

func run(noOpen bool, home, userConfig string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// The channel is buffered so a Ctrl-C during a slow step is kept.
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)

	fetch.NoPrompts()
	opts := ui.Options{
		// As dotcrate decides interactivity (cmd/dotcrate/main.go): approval comes
		// only from a session a person started at a terminal.
		Approval: isTerminal(os.Stdin) && isTerminal(os.Stdout),
		Signals:  signals,
		Out:      os.Stdout,
		Input:    os.Stdin,
	}
	if !noOpen {
		opts.Open = openBrowser
	}
	server, err := open(os.Getenv, cwd, home, userConfig, listenLoopback, opts)
	if err != nil {
		return err
	}
	return server.Serve()
}

// listenLoopback takes a random port on 127.0.0.1. Never 0.0.0.0: the
// API can write under the home directory.
func listenLoopback() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }

// open finds the config as dotcrate does, loads it into one session, and
// binds the port. When any of the three fails, nothing is served.
func open(getenv func(string) string, cwd, home, userConfig string, listen func() (net.Listener, error), opts ui.Options) (*ui.Server, error) {
	repo, err := configdir.Resolve(getenv, cwd, userConfig)
	if err != nil {
		return nil, err
	}
	session, err := app.Load(repo, home)
	if err != nil {
		return nil, err
	}
	ln, err := listen()
	if err != nil {
		return nil, err
	}
	server, err := ui.New(session, ln, opts)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	return server, nil
}

// isTerminal asks the terminal driver: /dev/null is a character device
// too, so the file mode cannot tell.
func isTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// openBrowser hands url to the desktop's opener and does not wait for
// it. The URL is then on that process's command line, which other
// accounts on the machine may read; --no-open avoids that.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
