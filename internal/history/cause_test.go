package history

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/manifest"
)

func TestCauseNamesTheStepAndAKnownCause(t *testing.T) {
	sync := func(out string) error { return &fetch.SyncError{Err: errors.New("exit status 1"), Output: []byte(out)} }
	for _, tc := range []struct {
		step Step
		err  error
		want string
	}{
		{"", sync("url: x\nvendir: Error: fatal: unable to access 'x': The requested URL returned error: 403"), "the fetch failed: the server refused access (HTTP 403)"},
		{"", sync("The requested URL returned error: 401"), "the fetch failed: login failed (HTTP 401)"},
		{"", sync("The requested URL returned error: 503"), "the fetch failed: the server answered with an error (HTTP 503)"},
		{"", sync("The requested URL returned error: 999"), "the fetch failed: see the output of the run"},
		{"", sync("The requested URL returned error: 40312345"), "the fetch failed: see the output of the run"},
		{"", sync("fatal: repository 'https://x/y/' not found"), "the fetch failed: repository not found"},
		{"", sync("fatal: reference is not a tree: dddd"), "the fetch failed: ref or commit not found"},
		{"", sync("Could not resolve host: x"), "the fetch failed: the server could not be reached"},
		{"", sync("SSL certificate problem: self-signed"), "the fetch failed: certificate problem"},
		{"", sync("vendir: Error: Syncing directory 'upstream':\n  Filtering paths in directory 'a':\n    Expected to find at least one file within directory"), "the fetch failed: the repository lacks what sources.yml asks for"},
		{"", sync("  Changing to new root path 'a':\n    Expected directory 'x' (subpath) to exist (found other directories: y)"), "the fetch failed: the repository lacks what sources.yml asks for"},
		{"", sync("vendir: Error: Syncing directory 'upstream':\n      Git [init]: exec: \"git\": executable file not found in $PATH (stderr: )"), "the fetch failed: git could not be found"},
		{"", sync("fatal: write error: No space left on device"), "the fetch failed: out of disk space"},
		{"", sync("git@x: Permission denied (publickey)."), "the fetch failed: login failed"},
		// the configuration vendir prints first is not searched
		{"", sync("ref: repository not found\nvendir: Error: odd"), "the fetch failed: see the output of the run"},
		{"", fmt.Errorf("vendir sync: %w", context.Canceled), "the fetch failed: cancelled"},
		{StepApprove, fmt.Errorf("record the approval of http://bob:S3CRET@x: %w", os.ErrPermission), "writing an approval failed: a file could not be opened: permission denied"},
		{StepVerify, errors.New("S3CRET"), "the content check failed: see the output of the run"},
	} {
		if got := cause(tc.step, tc.err); got != tc.want {
			t.Errorf("cause(%q, %v) = %q, want %q", tc.step, tc.err, got, tc.want)
		}
	}
}

// Whatever a tool prints, and whatever it writes into the lock file, a
// record holds only DotCrate's phrases, numbers, and the names, refs and
// commits of the config.
func TestRecordHoldsNothingAToolPrinted(t *testing.T) {
	phrases := []string{string(StepFetch), string(StepVerify), string(StepApprove)}
	causes := []string{causeCancelled, causeTimeout, causeNoVendir, causeNoGit, causeNoLock, causeDisk, causeAccess, causeCert, causeHostKey,
		causeLogin, causeRefused, causeServer, causeUnreached, causeURL, causeNoRepo, causeNoRef, causeLacks, causeUnknown}
	allowed := regexp.MustCompile(`^(` + strings.Join(phrases, "|") + `)(: exit status [0-9]+)?: (` + strings.Join(causes, "|") + `)( \(HTTP [45][0-9]{2}\))?$`)
	pieces := []string{"vendir: Error:", "returned error: ", "403", "http://bob:S3CRET@h/x?t=S3CRET", "\n", "\xff\x00", "repository 'S3CRET' not found",
		"Authentication failed for 'S3CRET'", "S3CRET", "(", `\`, "fatal: ", "reference is not a tree: S3CRET", "\u202e"}
	rnd := rand.New(rand.NewPCG(1, 2))
	dir := t.TempDir()
	for i := range 400 {
		var out []byte
		for range rnd.IntN(12) {
			if rnd.IntN(3) == 0 {
				for range rnd.IntN(40) {
					out = append(out, byte(rnd.IntN(256)))
				}
			}
			out = append(out, pieces[rnd.IntN(len(pieces))]...)
		}
		err := error(&fetch.SyncError{Err: errors.New("exit status S3CRET"), Output: out})
		if i%3 == 0 {
			err = fmt.Errorf("S3CRET: %w; %w", err, errors.New(string(out)))
		}
		if got := cause(Step(phrases[i%3]), err); !allowed.MatchString(got) {
			t.Fatalf("output %q gives %q", out, got)
		}
		if i%40 != 0 {
			continue
		}
		// and the same through the recorder, into the file
		repo, _ := config(t)
		path := filepath.Join(dir, fmt.Sprint(i))
		r := Start(repo, path, Update, "", "acme")
		put(t, manifest.LockPath(repo), strings.ReplaceAll(readAll(t, manifest.LockPath(repo)), "{sha: "+shaA+"}", "{sha: S3CRET}"))
		finish(t, r, err, 1)
		if data := readAll(t, path); strings.Contains(data, "S3CRET") {
			t.Fatalf("the history holds tool text:\n%s", data)
		}
	}
}

func readAll(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
