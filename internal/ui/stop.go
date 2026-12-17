package ui

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// warnWindow is how long a second Ctrl-C counts after the warning about
// staged edits.
const warnWindow = 5 * time.Second

// wait blocks until the server should stop, and returns nil then, or
// the error that ended the HTTP server. Closing the browser stops
// nothing; the terminal does (docs/architecture/gui.md, Stopping):
//
//   - Ctrl-C while a job runs cancels the job, as ctrl+c does in the
//     TUI, and dotcrate-ui keeps running. For a job that cannot stop early
//     it says that the job runs to its end, and for a job that was told
//     already, that it has not ended yet. A job that is still starting
//     counts as running: it is cancelled as it starts if it can stop
//     early, and otherwise says that it runs to its end. A second
//     Ctrl-C while it starts counts as one with no job.
//   - Ctrl-C with no job and staged edits warns first; a second Ctrl-C
//     within five seconds stops, and the staged edits are lost.
//   - Ctrl-C with no job and nothing staged stops. So does any other
//     signal (SIGTERM).
func (s *Server) wait(served <-chan error) error {
	var warned time.Time
	for {
		select {
		case err := <-served:
			return err
		case sig, ok := <-s.opts.Signals:
			if !ok || sig != os.Interrupt {
				return nil
			}
			now := s.now()
			switch state, what := s.jobs.interrupt(); {
			case state == jobCancelled:
				s.say("cancelling %s; dotcrate-ui keeps running", what)
			case state == jobStopping:
				s.say("%s was told to stop and has not ended yet; dotcrate-ui keeps running", what)
			case state == jobRunsOn:
				s.say("%s cannot stop early and runs to its end; dotcrate-ui keeps running", what)
			case state == jobStarting:
				// the next Ctrl-C counts as one with no job
				next := "Ctrl-C again stops dotcrate-ui"
				if s.dirty.Load() {
					next = "Ctrl-C again warns about staged edits"
				}
				s.say("a job is starting; it is cancelled as it starts if it can stop early; dotcrate-ui keeps running (%s)", next)
			case s.dirty.Load() && (warned.IsZero() || now.Sub(warned) > warnWindow):
				warned = now
				s.say("staged edits are not saved; press Ctrl-C again within 5 seconds to stop and lose them")
			default:
				return nil
			}
		}
	}
}

// interruptedChild reports an error from a child process that ended
// because of Ctrl-C: killed by SIGINT, or on Windows the exit status
// that a console's Ctrl-C gives. The terminal sends the signal to the
// whole foreground group, so it reaches git or vendir directly.
func interruptedChild(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGINT {
		return true
	}
	const statusControlCExit = 0xC000013A
	return uint32(exit.ExitCode()) == statusControlCExit
}
