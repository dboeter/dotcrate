// Package vettest approves a test fixture's vendored components, so
// tests that are not about the approval gate can install. Only tests
// import it: dotcrate itself never approves without showing (ADR 0012).
package vettest

import (
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// Approve appends a ledger entry for every selected vendored component
// of the config at repo that has none, computed from the files as they
// are now. Components that cannot be approved are skipped; a config
// whose selection does not resolve is left alone.
func Approve(repo string) {
	pending, err := vet.Pending(plan.Config{RepoRoot: repo})
	if err != nil {
		return
	}
	for _, it := range pending {
		if it.Err == nil {
			if err := vet.Append(repo, it.Entry("2026-11-15")); err != nil {
				panic(err)
			}
		}
	}
}
