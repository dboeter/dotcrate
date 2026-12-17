//go:build unix

package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A FIFO without a writer blocks a plain open, and a device never ends.
// Neither holds up a session; both are reported as the tags' problem.
func TestTagsNeverWaitOnAFIFOOrADevice(t *testing.T) {
	for name, put := range map[string]func(path string) error{
		"fifo":              func(p string) error { return syscall.Mkfifo(p, 0o600) },
		"link to /dev/zero": func(p string) error { return os.Symlink("/dev/zero", p) },
		"directory":         func(p string) error { return os.Mkdir(p, 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			repo, home := tagRepo(t)
			if err := put(filepath.Join(repo, tagsFile)); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				s, err := Load(repo, home)
				if err == nil {
					if got := s.Tags().Problem; !strings.Contains(got, "not a regular file") {
						t.Errorf("problem = %q", got)
					}
					if err := s.SetTags(tagAlpha, []string{"x"}); err == nil {
						t.Error("SetTags replaced it")
					}
					if s.PlanDigest() == "" {
						t.Error("the config has no plan")
					}
				}
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the session hangs")
			}
		})
	}
}
