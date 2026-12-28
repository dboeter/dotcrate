package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// hookPair returns a render record whose destination sorts before the
// merge record's settings file, as ~/.claude/hooks/… sorts before
// ~/.claude/settings.json, and that merge record.
func hookPair(t *testing.T, cfg plan.Config, home string) (file, reg plan.Record) {
	t.Helper()
	file = renderRec(cfg, home, "guard.sh")
	file.Destination = filepath.Join(home, ".rt", "hooks", "guard", "guard.sh")
	write(t, file.Source, "exit 0\n")
	reg = mergeRec(cfg, home, "hooks.json")
	write(t, reg.Source, `{"hooks": {"PreToolUse": ["guard"]}}`)
	return file, reg
}

// fileAtRename asserts, each time a settings file is about to be renamed
// into place, that dest still exists.
func fileAtRename(t *testing.T, dest string) *int {
	t.Helper()
	calls := 0
	beforeMergeRename = func(string) {
		calls++
		if _, err := os.Stat(dest); err != nil {
			t.Errorf("%s was removed before the registration: %v", dest, err)
		}
	}
	t.Cleanup(func() { beforeMergeRename = nil })
	return &calls
}

func TestUninstallRemovesWhatThePlanNoLongerNames(t *testing.T) {
	cfg, home := testEnv(t)
	skill := renderRec(cfg, home, "a.md")
	write(t, skill.Source, "a")
	reg := mergeRec(cfg, home, "a.json")
	write(t, reg.Source, `{"a": 1}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{skill, reg}); err != nil {
		t.Fatal(err)
	}
	// both dropped from install.yml, then uninstall without an install between
	if _, err := ApplyUninstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	assertGone(t, skill.Destination)
	if got := read(t, reg.Destination); got != "{}\n" {
		t.Fatalf("settings after uninstall %q", got)
	}
	if inState(t, home, skill.Destination) || inState(t, home, reg.Destination) {
		t.Fatal("uninstall left a state entry")
	}
}

func TestUninstallKeepsADroppedSeedAndDropsItsEntry(t *testing.T) {
	cfg, home := testEnv(t)
	seed := renderRec(cfg, home, "s.md")
	seed.Kind, seed.Argument, seed.Renderer = plan.KindSeed, "", ""
	write(t, seed.Source, "s")
	if _, err := ApplyInstall(cfg, home, []plan.Record{seed}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyUninstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, seed.Destination) != "s" || inState(t, home, seed.Destination) {
		t.Fatal("uninstall removed a seeded file or kept its entry")
	}
}

func TestUninstallRemovesEveryOwnerOfAPlannedSettingsFile(t *testing.T) {
	cfg, home := testEnv(t)
	a := mergeRec(cfg, home, "a.json")
	b := mergeRec(cfg, home, "b.json")
	b.Owner = "test-other"
	write(t, a.Source, `{"a": 1}`)
	write(t, b.Source, `{"b": 2}`)
	write(t, a.Destination, `{"user": true}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{a, b}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyUninstall(cfg, home, []plan.Record{b}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a.Destination); got != "{\n  \"user\": true\n}\n" {
		t.Fatalf("after uninstall %q", got)
	}
}

func TestPruneRemovesARegistrationBeforeItsFile(t *testing.T) {
	for name, apply := range map[string]func(plan.Config, string, []plan.Record) ([]string, error){
		"install":   ApplyInstall,
		"uninstall": ApplyUninstall,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			file, reg := hookPair(t, cfg, home)
			if _, err := ApplyInstall(cfg, home, []plan.Record{file, reg}); err != nil {
				t.Fatal(err)
			}
			calls := fileAtRename(t, file.Destination)
			if _, err := apply(cfg, home, nil); err != nil {
				t.Fatal(err)
			}
			if *calls != 1 {
				t.Fatalf("%d settings writes, want 1", *calls)
			}
			assertGone(t, file.Destination)
		})
	}
}

func TestUninstallRemovesADroppedRegistrationBeforeAPlannedFile(t *testing.T) {
	cfg, home := testEnv(t)
	file, reg := hookPair(t, cfg, home)
	if _, err := ApplyInstall(cfg, home, []plan.Record{file, reg}); err != nil {
		t.Fatal(err)
	}
	calls := fileAtRename(t, file.Destination)
	// the guard's registration is dropped, its library stays selected
	if _, err := ApplyUninstall(cfg, home, []plan.Record{file}); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Fatalf("%d settings writes, want 1", *calls)
	}
	assertGone(t, file.Destination)
}

// A planned file that supersedes its directory: a file an earlier install
// placed there goes even when it was edited or replaced by a link, after a
// backup. What a link leads to stays, and so does an edited file elsewhere.
// matrix: proceed
func TestInstallRetiresAnEditedFileThatAPlannedOneSupersedes(t *testing.T) {
	for name, edit := range map[string]func(t *testing.T, dest, target string){
		"edited": func(t *testing.T, dest, _ string) { write(t, dest, "edited") },
		"a link": func(t *testing.T, dest, target string) {
			if err := os.Remove(dest); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, dest); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			old, next, other := renderRec(cfg, home, "old.md"), renderRec(cfg, home, "next.md"), renderRec(cfg, home, "other.md")
			other.Destination = filepath.Join(home, ".rt", "elsewhere", "other.md")
			for _, r := range []plan.Record{old, next, other} {
				write(t, r.Source, "placed")
			}
			if _, err := ApplyInstall(cfg, home, []plan.Record{old, other}); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(home, "target.md")
			write(t, target, "edited")
			edit(t, old.Destination, target)
			write(t, other.Destination, "edited")

			next.Supersedes = true
			records := []plan.Record{next}
			changes, err := Forecast(cfg, home, records)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]Change{}
			for _, c := range changes {
				got[c.Destination] = c
			}
			why := map[string]string{"edited": "it was edited since", "a link": "it is a link that dotcrate did not place"}[name]
			if retired := got[old.Destination]; retired.Action != ActionRetire || !strings.HasPrefix(retired.Reason, why) || got[other.Destination].Action != ActionRelease {
				t.Errorf("forecast = %+v, want the reason to start with %q", got, why)
			}
			reports, err := ApplyInstall(cfg, home, records)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(reports, "\n"), "DRIFTED "+old.Destination+" removed (backed up)") {
				t.Errorf("reports = %v", reports)
			}
			assertGone(t, old.Destination)
			if b := backupsFor(t, home, old.Destination); len(b) != 1 || read(t, b[0]) != "edited" {
				t.Errorf("backups = %v", b)
			}
			if read(t, target) != "edited" || read(t, other.Destination) != "edited" || read(t, next.Destination) != "placed" {
				t.Error("install changed a file it must keep")
			}
			if inState(t, home, old.Destination) {
				t.Error("the retired file is still in the state")
			}
		})
	}
}
