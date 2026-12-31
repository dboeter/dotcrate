package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/tui"
)

// A failed download says why in words, and what git said about which source.
// vendir's own output, with the whole config in it, comes with -v.
func TestAFailedDownloadSaysWhy(t *testing.T) {
	const config = "directories:\n- contents:\n  - git:\n      url: https://bob:S3CRET@example.com/a\n    path: acme\n\n"
	failed := func(reason string) error {
		return fmt.Errorf("fetch: %w", &fetch.SyncError{Err: errors.New("exit status 1"), Output: []byte(config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n" + reason)})
	}
	for reason, want := range map[string]string{
		"    Git [checkout nope]: exit status 1 (stderr: error: pathspec 'nope' did not match any file(s) known to git\n)\n": "✗ The download failed, ref or commit not found\n\n" +
			"  acme   error: pathspec 'nope' did not match any file(s) known to git\n\n  -v shows all that vendir printed\n",
		"    Git [fetch origin]: exit status 128 (stderr: fatal: unable to access 'https://bob:S3CRET@nowhere.invalid/a/': Could not resolve host: nowhere.invalid\n)\n": "✗ The download failed, the server could not be reached\n\n" +
			"  acme   fatal: unable to access 'https://nowhere.invalid/a/': Could not resolve host: nowhere.invalid\n\n  -v shows all that vendir printed\n",
		"    Git [fetch origin]: exit status 128 (stderr: fatal: could not read Username for 'https://github.com': terminal prompts disabled\n)\n": "✗ The download failed, login failed\n\n" +
			"  acme   fatal: could not read Username for 'https://github.com': terminal prompts disabled\n\n  It is not there, or it is private and git cannot sign in\n\n  -v shows all that vendir printed\n",
		"    Git [x]: exit status 128 (stderr: fatal: one\nfatal: two\n)\n": "✗ The download failed\n\n  acme   fatal: one\n         fatal: two\n\n  -v shows all that vendir printed\n",
	} {
		mustSay(t, "the failure", seen(explain("", downloadFailed("", failed(reason), false))), want)
		all := seen(explain("", downloadFailed("", failed(reason), true)))
		mustHave(t, "the failure -v", all, strings.SplitN(want, "\n", 2)[0]+"\n\n  vendir sync: exit status 1\n  | directories:\n", "\n  |       url: https://example.com/a\n")
		if strings.Contains(all, "S3CRET") {
			t.Errorf("-v shows a password:\n%s", all)
		}
	}
	own := &fetch.SyncError{Err: errors.New("exit status 1"), Output: []byte(config + "vendir: Error: Invalid symlink found to outside parent directory: \"/etc/hostname\"\n")}
	mustSay(t, "vendir's own error, which names no source", seen(explain("", downloadFailed("", own, false))),
		"✗ The download failed\n\n  | Invalid symlink found to outside parent directory: \"/etc/hostname\"\n\n  -v shows all that vendir printed\n")
	if err := errors.New("lock held"); downloadFailed("", err, false) != err {
		t.Error("another error lost its words")
	}
	mustSay(t, "no output", seen(explain("", downloadFailed("", &fetch.SyncError{Err: errors.New("signal: killed")}, false))), "✗ The download failed\n\n  vendir sync: signal: killed\n")
}

// The interface needs a terminal, and the error says no more than that.
func TestTheInterfaceSaysThatItNeedsATerminal(t *testing.T) {
	cfg, home := minimalRepo(t)
	t.Cleanup(func() { runTUI = tui.Run })
	for _, c := range []struct {
		interactive bool
		err, want   string
	}{
		{false, "bubbletea: error opening TTY: bubbletea: could not open TTY: open /dev/tty: no such device or address", "✗ The terminal interface needs a terminal\n→ dotcrate status   says what needs you\n"},
		{false, "a panic", "✗ a panic\n"},
	} {
		runTUI = func(tui.Facade, tui.Options) error { return errors.New(c.err) }
		_, err := tuiCommand(c.interactive)(cfg, home)
		mustSay(t, c.err, seen(explain("", err)), c.want)
	}
}
