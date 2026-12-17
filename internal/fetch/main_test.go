package fetch

import (
	"os"
	"testing"
)

// TestMain drops a repository inherited from the caller (a commit hook
// exports GIT_DIR), so the fixture repositories these tests build with
// plain git land in their temp dirs and not in the caller's repository.
func TestMain(m *testing.M) {
	for _, k := range RepoEnv {
		_ = os.Unsetenv(k)
	}
	os.Exit(m.Run())
}
