package history

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/dboeter/dotcrate/internal/fetch"
)

// What a record says about a failure: the step, the exit status of the
// tool, and one cause. All of it is written here. Nothing vendir, git or
// the system printed is stored, and no error text either, because a
// filter cannot know every form a credential takes (ADR 0020). The person
// who ran it saw the whole output.

// Step is the part of a run that failed.
type Step string

const (
	StepFetch   Step = "the fetch failed"
	StepVerify  Step = "the content check failed"
	StepApprove Step = "writing an approval failed"
)

const (
	causeCancelled = "cancelled"
	causeTimeout   = "it took too long"
	causeNoVendir  = "vendir could not be found"
	causeNoGit     = "git could not be found"
	causeNoLock    = "the config has no lock file"
	causeDisk      = "out of disk space"
	causeAccess    = "a file could not be opened: permission denied"
	causeCert      = "certificate problem"
	causeHostKey   = "the host key is not known"
	causeLogin     = "login failed"
	causeRefused   = "the server refused access"
	causeServer    = "the server answered with an error"
	causeUnreached = "the server could not be reached"
	causeURL       = "the URL is not valid"
	causeNoRepo    = "repository not found"
	causeNoRef     = "ref or commit not found"
	causeLacks     = "the repository lacks what sources.yml asks for"
	causeUnknown   = "see the output of the run"
)

// known recognises a cause in a tool's output; the first match wins.
var known = []struct {
	re    *regexp.Regexp
	cause string
}{
	{regexp.MustCompile(`exec: "git": executable file not found`), causeNoGit},
	{regexp.MustCompile(`(?i)no space left on device|not enough space on the disk`), causeDisk},
	{regexp.MustCompile(`(?i)host key verification failed`), causeHostKey},
	{regexp.MustCompile(`(?i)ssl certificate problem|certificate verif|x509: `), causeCert},
	{regexp.MustCompile(`(?i)authentication failed|could not read (username|password)|terminal prompts disabled|permission denied \(`), causeLogin},
	{regexp.MustCompile(`(?i)url rejected|malformed input to a url|bad/illegal format|illegal port number|port number was not`), causeURL},
	{regexp.MustCompile(`(?i)could not resolve|failed to connect|could not connect|connection (refused|reset|timed out)|network is unreachable|no route to host`), causeUnreached},
	{regexp.MustCompile(`(?i)couldn't find remote ref|unknown revision|not a tree|pathspec '|not our ref|bad object|needed a single revision`), causeNoRef},
	{regexp.MustCompile(`(?i)repository not found|repository '.*' (not found|does not exist)|does not appear to be a git repository`), causeNoRepo},
	{regexp.MustCompile(`Expected (to find at least one file within directory|directory '.*' \(subpath\) to exist)`), causeLacks},
}

// status is how git reports an HTTP error.
var status = regexp.MustCompile(`returned error: ([0-9]{3})\b`)

// cause is what a record keeps of err. It never fails: an error that
// cannot be read is an unknown cause, and the run it ended matters more.
func cause(step Step, err error) (text string) {
	if step == "" {
		step = StepFetch
	}
	defer func() {
		if recover() != nil {
			text = string(step) + ": " + causeUnknown
		}
	}()
	parts := []string{string(step)}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		parts = append(parts, "exit status "+strconv.Itoa(exit.ExitCode()))
	}
	return strings.Join(append(parts, why(err)), ": ")
}

// Why is the cause of err in words, as a record has it. It is empty when it is
// not known.
func Why(err error) string {
	if w := why(err); w != causeUnknown {
		return w
	}
	return ""
}

func why(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return causeCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return causeTimeout
	case errors.Is(err, exec.ErrNotFound):
		return causeNoVendir
	case errors.Is(err, fetch.ErrNoLock):
		return causeNoLock
	case errors.Is(err, syscall.ENOSPC):
		return causeDisk
	case errors.Is(err, fs.ErrPermission):
		return causeAccess
	}
	var se *fetch.SyncError
	if errors.As(err, &se) {
		return recognise(se.Output)
	}
	return causeUnknown
}

func recognise(out []byte) string {
	// vendir prints the configuration first; the error follows
	if i := bytes.LastIndex(out, []byte("vendir: Error:")); i >= 0 {
		out = out[i:]
	}
	if m := status.FindSubmatch(out); m != nil {
		code, _ := strconv.Atoi(string(m[1]))
		http := " (HTTP " + strconv.Itoa(code) + ")"
		switch {
		case code == 401 || code == 407:
			return causeLogin + http
		case code == 403:
			return causeRefused + http
		case code == 404:
			return causeNoRepo + http
		case code >= 400 && code <= 599:
			return causeServer + http
		}
	}
	for _, k := range known {
		if k.re.Match(out) {
			return k.cause
		}
	}
	return causeUnknown
}
