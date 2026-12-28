// Command dotcrate-ui is dotcrate's graphical interface: it opens one config in
// one facade session and serves a JSON API for it on 127.0.0.1
// (docs/architecture/gui.md). dotcrate does not link it.
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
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
	noOpen := flag.Bool("no-open", false, "print the launch URL and do not open a browser")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: dotcrate-ui [--no-open|--version]")
	}
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("dotcrate-ui " + version.String())
		return
	}
	if err := run(*noOpen); err != nil {
		// An error can name a component, and a name can hold control
		// characters.
		fmt.Fprintln(os.Stderr, "dotcrate-ui: "+textfmt.Escape(err.Error()))
		os.Exit(1)
	}
}

func run(noOpen bool) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	userConfig, err := configdir.UserDir(home)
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
