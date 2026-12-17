package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// installGenerations installs rec n times with sources v1..vn, so the
// destination holds vn and its backups hold v1..v(n-1), newest five.
func installGenerations(t *testing.T, cfg plan.Config, home string, rec plan.Record, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		write(t, rec.Source, fmt.Sprintf("v%d", i))
		if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestoreWritesGenerationBacksUpCurrentAndLeavesDrift(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "r.md")
	installGenerations(t, cfg, home, rec, 3) // dest v3, backups v1 v2
	gens := backupsFor(t, home, rec.Destination)
	changed, err := Restore(cfg.RepoRoot, home, rec.Destination, filepath.Base(gens[0]))
	if err != nil || !changed {
		t.Fatalf("Restore = %v, %v", changed, err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("destination = %q, want v1", got)
	}
	after := backupsFor(t, home, rec.Destination)
	if len(after) != 3 || read(t, after[2]) != "v3" {
		t.Fatalf("the replaced v3 was not backed up: %v", after)
	}
	vs, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].Code != StatusDrifted {
		t.Fatalf("status after restore = %v, want DRIFTED", vs)
	}
	// the install state still names what install wrote, so uninstall
	// treats the restored file as drift: backed up, left in place
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("uninstall removed the restored file: %q", got)
	}
}

func TestRestoreOfTheOldestOfFiveSurvivesTheBackupPrune(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "r.md")
	installGenerations(t, cfg, home, rec, 6) // dest v6, backups v1..v5
	gens := backupsFor(t, home, rec.Destination)
	if len(gens) != 5 || read(t, gens[0]) != "v1" {
		t.Fatalf("setup: %v", gens)
	}
	if _, err := Restore(cfg.RepoRoot, home, rec.Destination, filepath.Base(gens[0])); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("destination = %q, want v1", got)
	}
}

func TestRestoreOfIdenticalBytesIsANoOp(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "r.md")
	installGenerations(t, cfg, home, rec, 2)
	write(t, rec.Destination, "v1") // the runtime already holds v1
	gens := backupsFor(t, home, rec.Destination)
	changed, err := Restore(cfg.RepoRoot, home, rec.Destination, filepath.Base(gens[0]))
	if err != nil || changed {
		t.Fatalf("Restore = %v, %v; want no change", changed, err)
	}
	if n := len(backupsFor(t, home, rec.Destination)); n != 1 {
		t.Fatalf("a no-op restore took a backup: %d generations", n)
	}
}

func TestRestoreOfAMissingDestinationWritesIt(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "r.md")
	installGenerations(t, cfg, home, rec, 2)
	gens := backupsFor(t, home, rec.Destination)
	assertRemove(t, rec.Destination)
	if _, err := Restore(cfg.RepoRoot, home, rec.Destination, filepath.Base(gens[0])); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("destination = %q, want v1", got)
	}
}

func restoreEnv(t *testing.T) (plan.Config, string, plan.Record, string) {
	t.Helper()
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "r.md")
	installGenerations(t, cfg, home, rec, 2)
	return cfg, home, rec, filepath.Base(backupsFor(t, home, rec.Destination)[0])
}

// matrix: block
func TestRestoreRefusesAGenerationNotAmongTheBackups(t *testing.T) {
	cfg, home, rec, _ := restoreEnv(t)
	for _, gen := range []string{"../../state.json", "20990101T000000.000000000", ""} {
		if _, err := Restore(cfg.RepoRoot, home, rec.Destination, gen); !errors.Is(err, ErrNoGeneration) {
			t.Errorf("generation %q: %v, want ErrNoGeneration", gen, err)
		}
	}
	if got := read(t, rec.Destination); got != "v2" {
		t.Fatalf("a refusal wrote the destination: %q", got)
	}
}

// matrix: block
func TestRestoreRefusesADestinationInstallDidNotPlace(t *testing.T) {
	cfg, home, rec, gen := restoreEnv(t)
	// backups exist, but install never placed this path
	other := filepath.Join(home, ".rt", "skills", "other.md")
	write(t, other, "x")
	if err := backup(home, other, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(cfg.RepoRoot, home, other, filepath.Base(backupsFor(t, home, other)[0])); !errors.Is(err, ErrNotPlaced) {
		t.Errorf("unstated destination: %v, want ErrNotPlaced", err)
	}
	if got := read(t, other); got != "x" {
		t.Errorf("a refusal wrote %s: %q", other, got)
	}
	inRepo := filepath.Join(cfg.RepoRoot, "x.md")
	if _, err := Restore(cfg.RepoRoot, home, inRepo, gen); err == nil {
		t.Error("a destination inside the repo was accepted")
	}
	if _, err := Restore(cfg.RepoRoot, home, filepath.Join(filepath.Dir(home), "elsewhere"), gen); err == nil {
		t.Error("a destination outside home was accepted")
	}
	if got := read(t, rec.Destination); got != "v2" {
		t.Fatalf("a refusal wrote the destination: %q", got)
	}
}

// matrix: block
func TestRestoreRefusesASeededDestination(t *testing.T) {
	cfg, home := testEnv(t)
	seed := plan.Record{Kind: "seed", Owner: "shared", Source: filepath.Join(cfg.RepoRoot, "seed.md"), Destination: filepath.Join(home, ".rt", "seed.md")}
	write(t, seed.Source, "s")
	if _, err := ApplyInstall(cfg, home, []plan.Record{seed}); err != nil {
		t.Fatal(err)
	}
	if err := backup(home, seed.Destination, []byte("old")); err != nil {
		t.Fatal(err)
	}
	gen := filepath.Base(backupsFor(t, home, seed.Destination)[0])
	if _, err := Restore(cfg.RepoRoot, home, seed.Destination, gen); !errors.Is(err, ErrNotPlaced) {
		t.Fatalf("seeded destination: %v, want ErrNotPlaced", err)
	}
}

func assertRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
