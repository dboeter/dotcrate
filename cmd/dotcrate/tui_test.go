package main

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/tui"
)

func TestRouteOpensTUIOnlyOnATerminal(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		interactive bool
		verb        string
	}{
		{[]string{"dotcrate"}, true, "tui"},
		{[]string{"dotcrate"}, false, ""},
		{[]string{"dotcrate", "tui"}, false, "tui"},
		{[]string{"dotcrate", "status"}, true, "status"},
		{[]string{"dotcrate", "install", "--dry-run", "--verbose"}, false, "install"},
		{[]string{"dotcrate", "install", "--verbose", "--dry-run"}, false, "install"},
		{[]string{"dotcrate", "install", "--verbose"}, false, ""},              // only a dry run lists
		{[]string{"dotcrate", "install", "--dry-run", "--explain"}, false, ""}, // removed: names its replacement
		{[]string{"dotcrate", "plan"}, false, ""},                              // removed: names its replacement
		{[]string{"dotcrate", "up"}, false, ""},
		{[]string{"dotcrate", "lock"}, false, ""},
		{[]string{"dotcrate", "update"}, false, "update"},
		{[]string{"dotcrate", "update", "src-a", "--ref", "v2"}, false, "update"},
		{[]string{"dotcrate", "update", "--ref", "v2", "src-a"}, false, "update"},
		{[]string{"dotcrate", "update", "--ref", "v2"}, false, ""}, // --ref needs a source
		{[]string{"dotcrate", "update", "a", "b"}, false, ""},
		{[]string{"dotcrate", "init", "dir"}, false, "init"},
		{[]string{"dotcrate", "bogus"}, true, ""},
	} {
		run, verb, _, _ := route(tc.args, tc.interactive)
		if verb != tc.verb || (run == nil) != (tc.verb == "") {
			t.Errorf("route(%v, %v) = verb %q, command %v; want verb %q", tc.args, tc.interactive, verb, run != nil, tc.verb)
		}
	}
}

// Story 3: bare dotcrate without a terminal prints usage and exits 2 rather
// than waiting for input. The test binary re-runs itself as dotcrate.
func TestBareDotcrateWithoutTerminalExits2(t *testing.T) {
	if os.Getenv("DOTCRATE_TEST_MAIN") == "1" {
		os.Args = []string{"dotcrate"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestBareDotcrateWithoutTerminalExits2$")
	cmd.Env = append(os.Environ(), "DOTCRATE_TEST_MAIN=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("bare dotcrate without a terminal: err %v, output %s", err, out)
	}
	if !strings.Contains(string(out), "usage: dotcrate [tui|init") {
		t.Fatalf("usage not printed: %s", out)
	}
}

// /dev/null is a character device too; cron and systemd hand it over
// as stdin and stdout.
func TestBareDotcrateOnDevNullExits2(t *testing.T) {
	if os.Getenv("DOTCRATE_TEST_MAIN") == "1" {
		os.Args = []string{"dotcrate"}
		main()
		return
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBareDotcrateOnDevNullExits2$")
	cmd.Env = append(os.Environ(), "DOTCRATE_TEST_MAIN=1")
	cmd.Stdin, cmd.Stdout = null, null
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("bare dotcrate on /dev/null did not exit")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("bare dotcrate on /dev/null: err %v", err)
	}
}

// dotcrate tui can approve vendored components only when dotcrate was started on a
// terminal, as dotcrate review approves (ADR 0012; docs/architecture/gui.md, Local security).
func TestTUIPassesApprovalOnlyOnATerminal(t *testing.T) {
	cfg, home := minimalRepo(t)
	var got []bool
	runTUI = func(_ tui.Facade, o tui.Options) error { got = append(got, o.Approval); return nil }
	t.Cleanup(func() { runTUI = tui.Run })
	for _, args := range [][]string{{"dotcrate", "tui"}, {"dotcrate"}} {
		for _, interactive := range []bool{true, false} {
			run, verb, _, _ := route(args, interactive)
			if run == nil {
				continue // bare dotcrate off a terminal is usage
			}
			if verb != "tui" {
				t.Fatalf("route(%v) = %q", args, verb)
			}
			if err := run(cfg, home); err != nil {
				t.Fatal(err)
			}
		}
	}
	if want := []bool{true, false, true}; !slices.Equal(got, want) {
		t.Fatalf("approval passed %v; want %v", got, want)
	}
}
