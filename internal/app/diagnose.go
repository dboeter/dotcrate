package app

import (
	"os/exec"

	"github.com/dboeter/dotcrate/internal/adapters"
)

// DiagnosticView is one answer about whether a runtime reads what
// dotcrate installs for it. State is "ignored", "read", "failed",
// "unavailable" or "untested". Path is the installed file, empty when
// the answer is about the runtime as a whole; Contents then names what is
// left without an answer. Next is empty when there is nothing to do.
type DiagnosticView struct {
	Runtime, State, Path, Contents, Evidence, Next string
}

// Diagnose reports, per runtime the staged plan installs into, whether
// the runtime reads what is installed. It reads the files as they are
// now, writes nothing and starts no runtime. It is separate from Status
// and Needs: an ignored file is not drift, and blocks nothing.
func (s *Session) Diagnose() ([]DiagnosticView, error) {
	if s.planErr != nil {
		return nil, s.planErr
	}
	var out []DiagnosticView
	for _, d := range adapters.Diagnose(s.home, s.records, func(program string) bool {
		_, err := exec.LookPath(program)
		return err == nil
	}) {
		out = append(out, DiagnosticView(d))
	}
	return out, nil
}
