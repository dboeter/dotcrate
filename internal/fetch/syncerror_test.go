package fetch

import (
	"errors"
	"slices"
	"testing"
)

// vendir prints the config first, and the reason last. Most often that is what
// git said.
func TestSyncErrorSaysWhatWentWrong(t *testing.T) {
	const config = "apiVersion: vendir.k14s.io/v1alpha1\ndirectories:\n- contents:\n  - git:\n      url: https://bob:S3CRET@example.com/a\n    path: acme\n\n"
	for name, c := range map[string]struct {
		output, source string
		lines          []string
	}{
		"git": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Fetching git repository:\n" +
			"      Git [checkout nope]: exit status 1 (stderr: error: pathspec 'nope' did not match any file(s) known to git\n)\n",
			"acme", []string{"error: pathspec 'nope' did not match any file(s) known to git"}},
		"git, with advice and what it did": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Fetching git repository:\n" +
			"      Git [fetch origin]: exit status 128 (stderr: Cloning into '/x'...\nfatal: '/x' does not appear to be a git repository\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n)\n",
			"acme", []string{"fatal: '/x' does not appear to be a git repository", "fatal: Could not read from remote repository."}},
		"vendir itself":                  {config + "vendir: Error: Invalid symlink found to outside parent directory: \"/etc/hostname\"\n", "", []string{`Invalid symlink found to outside parent directory: "/etc/hostname"`}},
		"vendir itself, inside a source": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Moving files: no space left\n", "acme", []string{"Moving files: no space left"}},
		"nothing that it has a form for": {"killed\n", "", []string{"killed"}},
		"nothing at all":                 {"", "", nil},
	} {
		source, lines := (&SyncError{Err: errors.New("exit status 1"), Output: []byte(c.output)}).Said()
		if source != c.source || !slices.Equal(lines, c.lines) {
			t.Errorf("%s: %q, %q", name, source, lines)
		}
	}
}
