package main

import (
	"errors"
	"fmt"
	"path/filepath"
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
		"    Git [init]: exec: \"git\": executable file not found in $PATH (stderr: )\n": "✗ The download failed, git could not be found\n\n  acme   Git [init]: exec: \"git\": executable file not found in $PATH\n\n  -v shows all that vendir printed\n",
		"    Expected to find at least one file within directory\n":                      "✗ The download failed, the repository lacks what sources.yml asks for\n\n  acme   Expected to find at least one file within directory\n\n  -v shows all that vendir printed\n",
		"    Git [x]: exit status 128 (stderr: fatal: one\nfatal: two\n)\n":              "✗ The download failed\n\n  acme   fatal: one\n         fatal: two\n\n  -v shows all that vendir printed\n",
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
	// what is joined to it needs somebody too, and the output of a second run does not
	home := filepath.FromSlash("/home/x")
	left := errors.New("vendir's temporary clone could not be removed and can hold the source's password: delete " + filepath.Join(home, "cfg", ".vendir-tmp-1") + " (permission denied)")
	const lost = "✗ The download failed\n\n  acme   fatal: one\n\n"
	const one = "    Git [x]: exit status 128 (stderr: fatal: one\n)\n"
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"a clone that stays": {errors.Join(failed(one), left), lost + "  ! Vendir's temporary clone could not be removed and can hold the source's password: delete ~/cfg/.vendir-tmp-1 (permission denied)\n"},
		"a lock that is not put back": {fmt.Errorf("%w; putting back the old dotcrate.lock also failed: %w", failed(one), errors.New("disk full")),
			lost + "  ! Putting back the old dotcrate.lock also failed: disk full\n"},
		"an add that is undone": {fmt.Errorf("%w; nothing was added", errors.Join(failed(one), left)),
			strings.Replace(lost, "The", "Nothing added, the", 1) + "  ! Vendir's temporary clone could not be removed and can hold the source's password: delete ~/cfg/.vendir-tmp-1 (permission denied)\n"},
		"an add that is not":                     {fmt.Errorf("%w; sources.yml is as it was, but fetching upstream/ back failed: %w", failed(one), failed(one)), lost + "  ! sources.yml is as it was, but fetching upstream/ back failed\n"},
		"an add that is not, for another reason": {fmt.Errorf("%w; fetching upstream/ back failed: %w", failed(one), &fetch.SyncError{Err: errors.New("signal: killed")}), lost + "  ! Fetching upstream/ back failed: vendir sync: signal: killed\n"},
	} {
		mustSay(t, name, seen(explain("", downloadFailed(home, c.err, false))), c.want+"\n  -v shows all that vendir printed\n")
		if all := filepath.ToSlash(seen(explain("", downloadFailed(home, c.err, true)))); strings.Contains(all, "S3CRET") || strings.Count(all, "vendir: Error:") != strings.Count(c.err.Error(), "vendir: Error:") ||
			!strings.Contains(all, strings.TrimSpace(strings.Split(c.want, "\n\n")[2])) {
			t.Errorf("%s -v says\n%s", name, all)
		}
	}
	mustSay(t, "nothing said", seen(explain("", downloadFailed("", &fetch.SyncError{Err: errors.New("signal: killed"), Output: []byte("apiVersion: vendir.k14s.io/v1alpha1\n" + config)}, false))),
		"✗ The download failed\n\n  vendir sync: signal: killed\n\n  -v shows all that vendir printed\n")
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

// The address that somebody typed can hold a password, and it comes back in what
// went wrong. No command repeats that.
func TestNoErrorRepeatsAPassword(t *testing.T) {
	const url = "https://S3CRET@example.com/acme/empty"
	for _, err := range []error{
		unreadable(url, "", errors.New(url+" names no default branch; pass a ref"), false),
		fmt.Errorf("refusing a URL or ref that starts with '-': %q %q", url, "-x"),
	} {
		err = fmt.Errorf("%w: fatal: repository '%s?token=S3CRET/' not found", err, url)
		if says := seen(explain("", err)); strings.Contains(says, "S3CRET") || !strings.Contains(says, "https://example.com/acme/empty") {
			t.Errorf("the error says\n%s", says)
		}
	}
}
