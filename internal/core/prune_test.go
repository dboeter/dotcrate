package core

import (
	"os"
	"path/filepath"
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
