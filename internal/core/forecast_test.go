package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// A file where a directory must go, and a directory where a file must go,
// stop install before it changes anything. Status says so and goes on, so
// the config still loads, and the forecast names the same reason.
// matrix: block
func TestInstallRefusesADestinationThatCannotStandThere(t *testing.T) {
	for name, block := range map[string]func(t *testing.T, dest string) string{
		"a file above it": func(t *testing.T, dest string) string {
			write(t, filepath.Dir(dest), "mine")
			return filepath.Dir(dest) + " is a file"
		},
		"a directory in its place": func(t *testing.T, dest string) string {
			write(t, filepath.Join(dest, "mine.md"), "mine")
			return dest + " is a directory"
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			first, rec := renderRec(cfg, home, "a.md"), renderRec(cfg, home, "b.md")
			rec.Destination = filepath.Join(home, ".rt", "deep", "b.md")
			write(t, first.Source, "a")
			write(t, rec.Source, "b")
			want := block(t, rec.Destination)
			records := []plan.Record{first, rec}

			if _, err := ApplyInstall(cfg, home, records); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("install: %v, want %q", err, want)
			}
			if _, err := os.Stat(first.Destination); !os.IsNotExist(err) {
				t.Error("install wrote before it refused")
			}
			vs, err := Status(cfg, home, records)
			if err != nil || len(vs) != 2 || vs[0].Code != StatusMissing || vs[1].Code != StatusInvalid || !strings.Contains(vs[1].Reason, want) {
				t.Errorf("status = %v, %v", vs, err)
			}
			changes, err := Forecast(cfg, home, records)
			if err != nil || len(changes) != 2 || changes[0].Action != ActionCreate || changes[1].Action != ActionRefuse || !strings.Contains(changes[1].Reason, want) {
				t.Errorf("forecast = %+v, %v", changes, err)
			}
		})
	}
}

// Removing what an earlier install placed goes on when something else
// stands there now: that is not dotcrate's, so it stays.
// matrix: leave
func TestRemovalLeavesWhatReplacedAFile(t *testing.T) {
	cfg, home := testEnv(t)
	inDir, belowFile := renderRec(cfg, home, "a.md"), renderRec(cfg, home, "b.md")
	inDir.Destination = filepath.Join(home, ".rt", "one", "a.md")
	belowFile.Destination = filepath.Join(home, ".rt", "two", "b.md")
	write(t, inDir.Source, "a")
	write(t, belowFile.Source, "b")
	if _, err := ApplyInstall(cfg, home, []plan.Record{inDir, belowFile}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{inDir.Destination, filepath.Dir(belowFile.Destination)} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	mine := filepath.Join(inDir.Destination, "mine.md")
	write(t, mine, "mine")
	write(t, filepath.Dir(belowFile.Destination), "mine")

	changes, err := Forecast(cfg, home, nil)
	if err != nil || len(changes) != 2 || changes[0].Action != ActionReleaseOther || changes[1].Action != ActionNone {
		t.Errorf("forecast = %+v, %v", changes, err)
	}
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, mine) != "mine" || read(t, filepath.Dir(belowFile.Destination)) != "mine" {
		t.Error("the removal touched what is not dotcrate's")
	}
}

// A linked directory on the way stops install whatever kind of link it
// is: on Windows linkDir makes a junction, which Go reports as no symlink.
func TestInstallRefusesEveryKindOfLinkedDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	rec.Destination = filepath.Join(home, ".rt", "linked", "a.md")
	write(t, rec.Source, "a")
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".rt"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir(t, outside, filepath.Join(home, ".rt", "linked"))
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err == nil || !strings.Contains(err.Error(), "is a symlink to") {
		t.Errorf("install: %v", err)
	}
	if entries(t, outside) != "." {
		t.Error("install wrote through the link")
	}
	changes, err := Forecast(cfg, home, []plan.Record{rec})
	if err != nil || len(changes) != 1 || changes[0].Action != ActionRefuse || changes[0].Link != filepath.Join(home, ".rt", "linked") {
		t.Errorf("forecast = %+v, %v", changes, err)
	}
}

// What install cannot read, it can neither compare nor back up: it stops
// before it writes another file, status goes on, and the forecast agrees.
// The link to itself is unreadable for every user, root included.
// matrix: block
func TestInstallRefusesADestinationItCannotRead(t *testing.T) {
	cfg, home := testEnv(t)
	refusedUnread(t, cfg, home, func(dest string) {
		if err := os.Symlink(dest, dest); err != nil {
			t.Fatal(err)
		}
	})
}

// refusedUnread plans two files, lets block put something in the place of
// the second, and checks that install, status and the forecast refuse it.
func refusedUnread(t *testing.T, cfg plan.Config, home string, block func(dest string)) {
	t.Helper()
	first, rec := renderRec(cfg, home, "a.md"), renderRec(cfg, home, "b.md")
	write(t, first.Source, "a")
	write(t, rec.Source, "b")
	if err := os.MkdirAll(filepath.Dir(rec.Destination), 0o755); err != nil {
		t.Fatal(err)
	}
	block(rec.Destination)
	records := []plan.Record{first, rec}
	if _, err := ApplyInstall(cfg, home, records); err == nil || !strings.Contains(err.Error(), rec.Destination) {
		t.Errorf("install: %v", err)
	}
	if _, err := os.Lstat(first.Destination); !os.IsNotExist(err) {
		t.Error("install wrote before it refused")
	}
	vs, err := Status(cfg, home, records)
	if err != nil || len(vs) != 2 || vs[1].Code != StatusInvalid {
		t.Errorf("status = %v, %v", vs, err)
	}
	changes, err := Forecast(cfg, home, records)
	if err != nil || len(changes) != 2 || changes[1].Action != ActionRefuse {
		t.Errorf("forecast = %+v, %v", changes, err)
	}
}
