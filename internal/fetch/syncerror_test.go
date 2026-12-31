package fetch

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// vendir prints the config first, and the reason last. Most often that is what
// git said.
func TestSyncErrorSaysWhatWentWrong(t *testing.T) {
	const config = "apiVersion: vendir.k14s.io/v1alpha1\ndirectories:\n- contents:\n  - git:\n      url: https://bob:S3CRET@example.com/a\n    path: acme\n\n"
	const general = "fatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n"
	git := func(verb, stderr string) string {
		return config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Fetching git repository:\n" +
			"      Git [" + verb + "]: exit status 128 (stderr: " + stderr + ")\n"
	}
	for name, c := range map[string]struct {
		output, source string
		lines          []string
	}{
		"git": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Fetching git repository:\n" +
			"      Git [checkout nope]: exit status 1 (stderr: error: pathspec 'nope' did not match any file(s) known to git\n)\n",
			"acme", []string{"error: pathspec 'nope' did not match any file(s) known to git"}},
		"git, with advice and what it did": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Fetching git repository:\n" +
			"      Git [fetch origin]: exit status 128 (stderr: Cloning into '/x'...\nfatal: '/x' does not appear to be a git repository\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n)\n",
			"acme", []string{"fatal: '/x' does not appear to be a git repository"}},
		"ssh, with the reason of the server": {git("fetch origin", "Warning: Permanently added 'example.com' (ED25519) to the list of known hosts.\nERROR: The 'acme' organization has enabled or enforced SAML SSO.\nTo access this repository, you must use the HTTPS remote:\n"+general),
			"acme", []string{"ERROR: The 'acme' organization has enabled or enforced SAML SSO.", "To access this repository, you must use the HTTPS remote:"}},
		"ssh itself": {git("fetch origin", "kex_exchange_identification: Connection closed by remote host\nConnection closed by 203.0.113.7 port 22\n"+general),
			"acme", []string{"kex_exchange_identification: Connection closed by remote host", "Connection closed by 203.0.113.7 port 22"}},
		"ssh, without a reason": {git("fetch origin", general),
			"acme", []string{"fatal: Could not read from remote repository.", "Please make sure you have the correct access rights", "and the repository exists."}},
		"git, that tries it again": {git("checkout aaaa", strings.Repeat("fatal: remote error: upload-pack: not our ref aaaa\nfatal: could not fetch aaaa from promisor remote\n", 4)),
			"acme", []string{"fatal: remote error: upload-pack: not our ref aaaa", "fatal: could not fetch aaaa from promisor remote"}},
		"git, after a part of the work": {git("fetch origin", "remote: Enumerating objects: 5, done.\nremote: Total 5 (delta 0), reused 0 (delta 0)\nFrom https://example.com/a\n * [new branch]      main       -> origin/main\n   aaaa..bbbb  next       -> origin/next\nhint: try again\nremote: The disk is full.\nfatal: early EOF\n"),
			"acme", []string{"remote: The disk is full.", "fatal: early EOF"}},
		"vendir itself":                  {config + "vendir: Error: Invalid symlink found to outside parent directory: \"/etc/hostname\"\n", "", []string{`Invalid symlink found to outside parent directory: "/etc/hostname"`}},
		"vendir itself, inside a source": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Moving files: no space left\n", "acme", []string{"Moving files: no space left"}},
		"vendir itself, about what a source lacks": {config + "vendir: Error: Syncing directory 'upstream':\n  Filtering paths in directory 'acme':\n    Expected to find at least one file within directory\n",
			"acme", []string{"Expected to find at least one file within directory"}},
		"vendir itself, about a directory that it lacks": {config + "vendir: Error: Syncing directory 'upstream':\n  Changing to new root path 'acme/skills':\n    Expected directory 'x' (subpath) to exist (found other directories: y)\n",
			"acme/skills", []string{"Expected directory 'x' (subpath) to exist (found other directories: y)"}},
		"no git": {config + "vendir: Error: Syncing directory 'upstream':\n  Syncing directory 'acme' with git contents:\n    Fetching git repository:\n      Git [init]: exec: \"git\": executable file not found in $PATH (stderr: )\n",
			"acme", []string{`Git [init]: exec: "git": executable file not found in $PATH`}},
		"git, stopped": {git("fetch origin", ""), "acme", []string{"Git [fetch origin]: exit status 128"}},
		"ssh, with the reason of GitLab": {git("fetch origin", "remote: \nremote: ========\nremote: \nremote: ERROR: The project you were looking for could not be found.\nremote: \nremote: ========\nremote: \n"+general),
			"acme", []string{"remote: ERROR: The project you were looking for could not be found."}},
		"nothing that it has a form for": {"killed\n", "", []string{"killed"}},
		"nothing after the config":       {config, "", nil},
		"nothing at all":                 {"", "", nil},
	} {
		source, lines := (&SyncError{Err: errors.New("exit status 1"), Output: []byte(c.output)}).Said()
		if source != c.source || !slices.Equal(lines, c.lines) {
			t.Errorf("%s: %q, %q", name, source, lines)
		}
	}
}
