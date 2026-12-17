package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// A browser apply, a return and install's fetch record a failure without
// the credentials that vendir prints. The secrets are made up.
func TestFailedRunsRecordNoCredential(t *testing.T) {
	for _, run := range []string{"apply", "return", "install"} {
		t.Run(run, func(t *testing.T) {
			repo, home, src := updEnv(t)
			old := readPins(t, repo)["upstream/acme"]
			bump(t, src, "v2")
			s := load(t, repo, home)
			var do func() error
			apply := func(id string) func() error {
				return func() error { _, err := s.ApplyUpdate(context.Background(), id, "", nil); return err }
			}
			switch run {
			case "apply":
				u := checkOne(t, s)
				markReviewed(t, s, u, "acme/go-profiling")
				markReviewed(t, s, u, "acme/format-on-write")
				do = apply(u.ID)
			case "return":
				if _, err := s.UpdateSource(context.Background(), "acme", nil); err != nil {
					t.Fatal(err)
				}
				vettest.Approve(repo)
				do = apply(stageRevision(t, s, revisionAt(t, s, old).ID).ID)
			case "install":
				file := filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md")
				write(t, file, read(t, file)+"edited\n")
				do = func() error { _, err := s.Run("install"); return err }
			}
			// another source of the config holds the credential; vendir prints it
			sources := filepath.Join(repo, "sources.yml")
			write(t, sources, read(t, sources)+"      - path: zoo\n        git: {url: \"http://bob:S3CRET@127.0.0.1:1/x.git?private_token=T0KENT0KEN\", ref: main}\n")
			if run == "install" { // a locked sync wants every source pinned
				lock := manifest.LockPath(repo)
				next, err := manifest.AddLockPins([]byte(read(t, lock)), map[string]string{"zoo": old})
				if err != nil {
					t.Fatal(err)
				}
				write(t, lock, string(next))
				write(t, filepath.Join(repo, "upstream/zoo/README.md"), "z\n") // there, so only acme is fetched
			}
			fetchtest.After(t, fetchtest.Leak, "sources.yml")
			if err := do(); err == nil {
				t.Fatal("the run succeeded")
			}
			e := historyOf(t, s, "acme").Entries[0]
			if e.Outcome == "applied" || e.Error != "the fetch failed: exit status 1: see the output of the run" {
				t.Errorf("entry %+v", e)
			}
			data := read(t, core.HistoryPath(home, repo))
			for _, secret := range []string{"S3CRET", "T0KENT0KEN"} {
				if strings.Contains(data, secret) {
					t.Errorf("the history holds %s:\n%s", secret, data)
				}
			}
		})
	}
}
