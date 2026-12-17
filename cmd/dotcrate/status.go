package main

import (
	"errors"
	"fmt"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// runStatus is dotcrate status. It goes through the facade, which holds the
// repo lock shared while it reads, so it is not wrapped in a lock. It
// exits 0 whatever it reports; dotcrate status --strict (strictStatus) exits 1
// when it reports anything.
func runStatus(cfg plan.Config, home string) error {
	_, err := printStatus(cfg, home)
	return err
}

// errNotClean is dotcrate status --strict's failure: status printed something.
var errNotClean = errors.New("status --strict: the config is not installed clean and approved (see above)")

// strictStatus is dotcrate status --strict: the same report, and exit 1 when
// it holds anything, a check error that blocks install, a vendored
// component waiting for review, or a file that differs from the plan, so
// a script or CI job can gate on a clean, approved install.
func strictStatus(cfg plan.Config, home string) error {
	n, err := printStatus(cfg, home)
	if err != nil {
		return err
	}
	if n > 0 {
		return errNotClean
	}
	return nil
}

// printStatus prints the status report and returns its line count.
func printStatus(cfg plan.Config, home string) (int, error) {
	lines, err := statusLines(cfg, home)
	if err != nil {
		return 0, err
	}
	for _, l := range lines {
		fmt.Println(l)
	}
	return len(lines), nil
}

// runtimeStatus is dotcrate status --runtimes: whether each runtime reads
// what dotcrate installs for it. It is a report of its own, so nothing in
// it counts as drift or fails --strict, and it exits 0 whatever it finds.
func runtimeStatus(cfg plan.Config, home string) error {
	s, err := app.Load(cfg.RepoRoot, home)
	if err != nil {
		return err
	}
	diags, err := s.Diagnose()
	if err != nil {
		return err
	}
	for _, l := range diagnosticLines(diags) {
		fmt.Println(l)
	}
	return nil
}

// diagnosticLines lists each answer as "runtime: state", with the file it
// is about, then its evidence and the next step, indented.
func diagnosticLines(diags []app.DiagnosticView) []string {
	var out []string
	for _, d := range diags {
		head := d.Runtime + ": " + d.State
		if d.Path != "" {
			head += " " + d.Path
		}
		out = append(out, textfmt.EscapeLine(head), textfmt.EscapeLine("  evidence: "+d.Evidence))
		if d.Next != "" {
			out = append(out, textfmt.EscapeLine("  next: "+d.Next))
		}
	}
	return out
}

// statusLines is what dotcrate status prints. A config whose plan does not
// compose is reported, not refused: the plan gate's error is a check
// error, and the facade reads no verdicts without a plan.
func statusLines(cfg plan.Config, home string) ([]string, error) {
	s, err := app.Load(cfg.RepoRoot, home)
	if err != nil {
		return nil, err
	}
	return statusSections(s.Findings(), s.Status()), nil
}

// statusSections lists, most urgent first, the check errors that block
// install, the vendored components waiting for review, and the installed
// files that differ from the plan; each under a heading, and only when
// it has lines, so an installed, approved, clean config prints nothing.
// An error in a component no runtime selects blocks nothing, so it is
// left to dotcrate check, as install leaves it.
func statusSections(findings []app.FindingView, verdicts []app.VerdictView) []string {
	var errs, waiting, drift []string
	for _, f := range findings {
		line := textfmt.EscapeLine(f.Level + "|" + f.Gate + "|" + f.Path + "|" + f.Message)
		switch {
		case f.Level == check.LevelError && !f.Unselected:
			errs = append(errs, line)
		case f.Gate == check.GateVetted:
			waiting = append(waiting, line)
		}
	}
	for _, v := range verdicts {
		if v.Code != "OK" {
			drift = append(drift, textfmt.EscapeLine(v.String()))
		}
	}
	var out []string
	for _, sec := range []struct {
		heading string
		lines   []string
	}{
		{"Check errors that block install:", errs},
		{"Vendored components waiting for review:", waiting},
		{"Installed files that differ from the plan:", drift},
	} {
		if len(sec.lines) == 0 {
			continue
		}
		out = append(out, sec.heading)
		for _, l := range sec.lines {
			out = append(out, "  "+l)
		}
	}
	return out
}
