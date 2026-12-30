package main

import (
	"os"
	"testing"

	"github.com/dboeter/dotcrate/internal/fetch"
)

// TestMain drops a repository inherited from the caller (a commit hook
// exports GIT_DIR), so the fixture repositories these tests build with
// plain git land in their temp dirs and not in the caller's repository.
func TestMain(m *testing.M) {
	for _, k := range fetch.RepoEnv {
		_ = os.Unsetenv(k)
	}
	_ = os.Unsetenv("XDG_STATE_HOME") // npx skills keeps its list there
	os.Exit(m.Run())
}
