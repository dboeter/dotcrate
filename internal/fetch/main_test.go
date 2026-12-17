package fetch

import (
	"os"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
)

// TestMain drops a repository inherited from the caller (a commit hook
// exports GIT_DIR), so the fixture repositories these tests build with
// plain git land in their temp dirs and not in the caller's repository.
// It also lets this binary stand in for vendir (fetchtest.Script) and for an
// askpass program that nobody answers.
func TestMain(m *testing.M) {
	if p := os.Getenv("DOTCRATE_TEST_ASKPASS"); p != "" { // git started this binary to ask for a login
		_ = os.WriteFile(p, nil, 0o600)
		if os.Getenv("DOTCRATE_TEST_ASKPASS_WAITS") != "" {
			time.Sleep(time.Minute)
		}
		os.Exit(1)
	}
	fetchtest.Main()
	for _, k := range RepoEnv {
		_ = os.Unsetenv(k)
	}
	os.Exit(m.Run())
}
