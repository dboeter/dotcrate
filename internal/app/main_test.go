package app

import (
	"os"
	"testing"

	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
)

// TestMain drops a repository inherited from the caller (a commit hook
// exports GIT_DIR), so the fixture repositories these tests build with
// plain git land in their temp dirs and not in the caller's repository.
// It also lets this binary stand in for vendir (fetchtest.After).
func TestMain(m *testing.M) {
	fetchtest.Main()
	for _, k := range fetch.RepoEnv {
		_ = os.Unsetenv(k)
	}
	_ = os.Unsetenv("XDG_STATE_HOME") // npx skills keeps its list there
	os.Exit(m.Run())
}
