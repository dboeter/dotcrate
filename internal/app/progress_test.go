package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
)

// noopVendir puts a vendir first on PATH that changes nothing in
// upstream/ and writes back the lock the fixture holds.
func noopVendir(t *testing.T, repo string) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("the fake vendir is a shell script")
	}
	lock, err := os.ReadFile(filepath.Join(repo, "dotcrate.lock"))
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	saved := filepath.Join(bin, "lock.yml")
	write(t, saved, string(lock))
	// read and printf are shell builtins: the fixture's PATH holds no
	// tools. The lock's bytes never pass through shell quoting.
	write(t, filepath.Join(bin, "vendir"), "#!/bin/sh\n{ while IFS= read -r l || [ -n \"$l\" ]; do printf '%s\\n' \"$l\"; done; } <'"+saved+"' >dotcrate.lock\n")
	if err := os.Chmod(filepath.Join(bin, "vendir"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// RunProgress reports each phase as it starts: install runs fetch (only
// when upstream/ is out of sync), check and install in that order, and
// any other verb reports its one phase.
func TestRunProgressReportsEachPhase(t *testing.T) {
	for _, tc := range []struct {
		name  string
		verb  string
		stale bool // the entry changed since this machine's last sync, so install fetches
		want  []string
	}{
		{"install", "install", false, []string{"check", "install"}},
		{"install that fetches", "install", true, []string{"fetch", "check", "install"}},
		{"update", "update", false, []string{"update"}},
		{"check", "check", false, []string{"check"}},
		{"uninstall", "uninstall", false, []string{"uninstall"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, home := fixture(t)
			noopVendir(t, repo)
			s := load(t, repo, home)
			if tc.stale {
				// a sync here records the source; an edited entry at the
				// same pin then needs the sync that applies it
				if _, err := s.Run("update"); err != nil {
					t.Fatal(err)
				}
				src := filepath.Join(repo, "sources.yml")
				write(t, src, strings.Replace(read(t, src), "ref: v1", "ref: v1.0", 1))
				if err := s.Refresh(); err != nil {
					t.Fatal(err)
				}
			}
			var got []string
			if rep, err := s.RunProgress(context.Background(), tc.verb, func(line string) { got = append(got, line) }); err != nil {
				t.Fatalf("%s: %v\n%+v", tc.name, err, rep)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("%s reported %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

// A phase that fails ends the run: install reports no phase after it.
func TestRunProgressStopsAtTheFailedPhase(t *testing.T) {
	repo, home := fixture(t) // PATH holds no vendir: the fetch fails
	if err := os.RemoveAll(filepath.Join(repo, "upstream", "src-a")); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	var got []string
	if _, err := s.RunProgress(context.Background(), "install", func(line string) { got = append(got, line) }); err == nil {
		t.Fatal("install without vendir succeeded")
	}
	if !slices.Equal(got, []string{"fetch"}) {
		t.Errorf("install reported %q, want only fetch", got)
	}
}

// RunContext is RunProgress without a progress function.
func TestRunContextNeedsNoProgressFunction(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.RunContext(context.Background(), "check"); err != nil {
		t.Fatal(err)
	}
}

// UpdateSource runs like RunProgress("update") on one source: on the
// saved config only, with one phase, and a report whose verb is update.
func TestUpdateSourceRunsOnTheSavedConfig(t *testing.T) {
	repo, home := fixture(t)
	noopVendir(t, repo)
	s := load(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "alpha", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSource(context.Background(), "src-a", nil); !errors.Is(err, ErrUnsaved) {
		t.Fatalf("with staged edits: err = %v, want ErrUnsaved", err)
	}
	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	if rep, err := s.UpdateSource(context.Background(), "nope", nil); err == nil || !rep.Failed || rep.Verb != "update" {
		t.Fatalf("unknown source: rep %+v, err %v", rep, err)
	}
	var got []string
	rep, err := s.UpdateSource(context.Background(), "src-a", func(line string) { got = append(got, line) })
	if err != nil || rep.Verb != "update" || !slices.Equal(got, []string{"update"}) {
		t.Fatalf("rep %+v, phases %q, err %v", rep, got, err)
	}
}
