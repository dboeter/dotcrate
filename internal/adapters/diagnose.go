package adapters

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/plan"
)

// The states a Diagnostic can have. They describe what a runtime does
// with an installed file, never whether the file matches the plan: that
// is core's status.
const (
	DiagIgnored     = "ignored"     // the runtime does not read the installed file
	DiagRead        = "read"        // by its documented rules the runtime reads the installed file
	DiagFailed      = "failed"      // a check could not finish, or the file is no text the runtime can use
	DiagUnavailable = "unavailable" // the runtime's program is not on PATH
	DiagUntested    = "untested"    // no check covers this, or there is nothing installed to check
)

// Diagnostic is one answer about what a runtime does with what dotcrate
// installs for it. Path is the installed file it is about, empty when it
// is about the runtime as a whole; Contents then names what is left without
// an answer, as "hooks, skills". Next is empty when there is nothing to do.
type Diagnostic struct {
	Runtime  string
	State    string
	Path     string
	Contents string
	Evidence string
	Next     string
}

// A runtimeCheck answers, from files alone, whether the runtime reads
// the file installed at path. It must not write or start the runtime.
// covers is what it answers for, as contents names it.
type runtimeCheck struct {
	covers string
	run    func(path string) Diagnostic // Runtime and Path are filled in by Diagnose
}

// diagnosis is how a runtime is diagnosed: the program whose presence on
// PATH shows it is available, and its checks.
type diagnosis struct {
	program string
	checks  []runtimeCheck
}

var diagnoses = map[string]diagnosis{}

// registerDiagnosis registers a runtime's program and checks. A runtime
// without a registration is reported as untested.
func registerDiagnosis(runtime, program string, checks ...runtimeCheck) {
	diagnoses[runtime] = diagnosis{program, checks}
}

// What an installed file is, for a runtimeCheck's covers and the report.
// The component types use their install.yml keys.
const (
	contentInstructions = "instructions"
	contentSettings     = "settings"
	contentHooks        = "hooks"
)

func contentOf(r plan.Record, d destinations) string {
	switch {
	case r.From.Type != "":
		return r.From.Type
	case r.Destination == d.instructions:
		return contentInstructions
	case d.hooks != nil && r.Renderer == d.hooks.renderer:
		return contentHooks
	}
	return contentSettings
}

// Diagnose reports, for every runtime the plan has records for, whether
// it reads what dotcrate installs. It only reads files. onPath reports
// whether a program is on PATH. A finding from files (ignored, failed)
// is reported even when the program is not on PATH, since the runtime
// may be started another way; a prediction that it reads a file is not.
func Diagnose(home string, records []plan.Record, onPath func(program string) bool) []Diagnostic {
	var out []Diagnostic
	for _, rt := range Runtimes() {
		d := rt.destinations(home)
		paths := map[string]string{} // content → a destination of it
		for _, r := range records {
			if r.Owner == rt.Name {
				paths[contentOf(r, d)] = r.Destination
			}
		}
		if len(paths) == 0 {
			continue
		}
		dg := diagnoses[rt.Name]
		available := dg.program == "" || onPath(dg.program)
		for _, c := range dg.checks {
			path, ok := paths[c.covers]
			if !ok {
				continue
			}
			res := c.run(path)
			res.Runtime, res.Path = rt.Name, path
			if available || res.State == DiagIgnored || res.State == DiagFailed {
				out = append(out, res)
				delete(paths, c.covers)
			}
		}
		if len(paths) == 0 {
			continue
		}
		var left []string
		for c := range paths {
			left = append(left, c)
		}
		slices.Sort(left)
		list := strings.Join(left, ", ")
		if !available {
			out = append(out, Diagnostic{
				Runtime:  rt.Name,
				State:    DiagUnavailable,
				Contents: list,
				Evidence: dg.program + " is not on PATH, so dotcrate makes no claim about its " + list,
				Next:     "if you use " + rt.Name + " on this machine, put " + dg.program + " on PATH and run this again",
			})
			continue
		}
		out = append(out, Diagnostic{
			Runtime:  rt.Name,
			State:    DiagUntested,
			Contents: list,
			Evidence: "dotcrate has no check for whether " + rt.Name + " reads its " + list,
		})
	}
	return out
}

// sibling is the file called name in the directory of path.
func sibling(path, name string) string { return filepath.Join(filepath.Dir(path), name) }
