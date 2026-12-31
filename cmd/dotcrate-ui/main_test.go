package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/ui"
)

func noEnv(string) string { return "" }

// config writes the smallest config and returns its directory.
func config(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "install.yml"), []byte("runtimes: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// matrix: block
func TestNoConfigFoundStopsWithDotcratesMessage(t *testing.T) {
	listened := false
	listen := func() (net.Listener, error) {
		listened = true
		return listenLoopback()
	}
	empty, userConfig := t.TempDir(), t.TempDir()
	_, err := open(noEnv, empty, t.TempDir(), userConfig, listen, ui.Options{})
	if err == nil || !strings.Contains(err.Error(), "run `dotcrate init`") || !strings.Contains(err.Error(), configdir.Env) {
		t.Errorf("err = %v, want dotcrate's message that points at dotcrate init and %s", err, configdir.Env)
	}
	if listened {
		t.Error("a port was bound though no config was found")
	}
}

// matrix: block
func TestPortThatCannotBeBoundStopsWithTheError(t *testing.T) {
	bind := errors.New("listen tcp 127.0.0.1:0: bind: address already in use")
	server, err := open(noEnv, config(t), t.TempDir(), t.TempDir(), func() (net.Listener, error) { return nil, bind }, ui.Options{})
	if !errors.Is(err, bind) || server != nil {
		t.Errorf("open = %v, %v; want the bind error and no server", server, err)
	}
}

// dotcrate-ui finds the config as dotcrate does: the current directory when it
// holds a manifest, or $DOTCRATE_CONFIG; and it binds a loopback port.
func TestOpenFindsTheConfigAndBindsLoopback(t *testing.T) {
	cfg := config(t)
	for name, tc := range map[string]struct {
		getenv func(string) string
		cwd    string
	}{
		"the current directory": {noEnv, cfg},
		"DOTCRATE_CONFIG": {func(k string) string {
			if k == configdir.Env {
				return cfg
			}
			return ""
		}, t.TempDir()},
	} {
		var ln net.Listener
		listen := func() (net.Listener, error) {
			var err error
			ln, err = listenLoopback()
			return ln, err
		}
		server, err := open(tc.getenv, tc.cwd, t.TempDir(), t.TempDir(), listen, ui.Options{})
		if err != nil || server == nil {
			t.Fatalf("%s: open = %v, %v", name, server, err)
		}
		if addr, ok := ln.Addr().(*net.TCPAddr); !ok || !addr.IP.IsLoopback() {
			t.Errorf("%s: listens on %s, want a loopback address", name, ln.Addr())
		}
		_ = ln.Close()
	}
}

// dotcrate-ui words its help and its errors as dotcrate does.
func TestHelpAndErrorsReadAsThoseOfDotcrate(t *testing.T) {
	for args, want := range map[string]struct {
		out, err string
		code     int
	}{
		"--help":      {out: help},
		"-h":          {out: help},
		"--nope":      {err: "✗ --nope is not a flag of dotcrate-ui\n→ dotcrate-ui --help\n", code: 2},
		"no\x1b[2Jpe": {err: "✗ dotcrate-ui takes no \"no\\x1b[2Jpe\"\n→ dotcrate-ui --help\n", code: 2},
	} {
		var out, err strings.Builder
		if code, done := parse(strings.Fields(args), &out, &err, new(bool)); !done || code != want.code || out.String() != want.out || err.String() != want.err {
			t.Errorf("%s: exit %d, %v\n%s%s", args, code, done, out.String(), err.String())
		}
	}
	noOpen := false
	if _, done := parse([]string{"--no-open"}, nil, nil, &noOpen); done || !noOpen {
		t.Error("--no-open does not start it without a browser")
	}
	empty, home := t.TempDir(), t.TempDir()
	_, err := open(noEnv, empty, home, filepath.Join(home, ".config"), listenLoopback, ui.Options{})
	if got := failed(err, home, filepath.Join(home, ".config")); got != "✗ No config in this folder or in "+filepath.FromSlash("~/.config/dotcrate")+"\n→ dotcrate init\n" {
		t.Errorf("no config:\n%s", got)
	}
	if got := failed(errors.New("sources.yml: bad\n  line 2\x1b[2J"), home, ""); got != "✗ sources.yml: bad\n    line 2\\x1b[2J\n" {
		t.Errorf("another error:\n%s", got)
	}
}
