package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// Validation refuses every record kind that targets a credential, auth,
// cache, session or history path, before the first mutation, and the
// refusal says how to get out of it when a component's name caused it.
// matrix: block
func TestValidateRefusesSecretShapedDestinations(t *testing.T) {
	cfg, home := testEnv(t)
	good := renderRec(cfg, home, "ok.md")
	write(t, good.Source, "v1")
	frag := mergeRec(cfg, home, "a.json")
	write(t, frag.Source, `{"a": 1}`)
	for _, dest := range []string{
		filepath.Join(".ssh", "config"),
		filepath.Join(".cache", "rt", "x.md"),
		filepath.Join(".rt", ".credentials.json"),
		filepath.Join(".rt", "auth.json"),
		filepath.Join(".rt", "sessions", "s1.jsonl"),
		filepath.Join(".rt", "History.jsonl"),
		filepath.Join(".rt", "skills", "cache", "SKILL.md"),
		filepath.Join(".rt", "state.sqlite"),
		filepath.Join(".rt", ".bash_history"),
		filepath.Join(".rt", "secrets"),
		filepath.Join(".rt", "Auth"),
	} {
		for _, kind := range []string{"render", "seed", "merge"} {
			r := good
			switch kind {
			case "seed":
				r.Kind, r.Renderer, r.Argument = "seed", "", ""
			case "merge":
				r = frag
			}
			r.Destination = filepath.Join(home, dest)
			_, err := ApplyInstall(cfg, home, []plan.Record{good, r})
			if err == nil || !strings.Contains(err.Error(), "secret-shaped") || !strings.Contains(err.Error(), "override") {
				t.Fatalf("%s %s: err = %v, want a secret-shaped refusal", kind, dest, err)
			}
		}
	}
	if _, err := os.Stat(good.Destination); err == nil {
		t.Fatal("a refused plan wrote its valid record")
	}
	// names that only resemble the list pass
	for _, dest := range []string{
		filepath.Join(".rt", "skills", "session-notes", "SKILL.md"),
		filepath.Join(".rt", "skills", "cached-search", "history-notes.md"),
		filepath.Join(".rt", "agents", "monkey.md"),
	} {
		r := good
		r.Destination = filepath.Join(home, dest)
		if err := Validate(cfg, home, []plan.Record{r}); err != nil {
			t.Fatalf("%s: %v", dest, err)
		}
	}
}

// Restore writes, so it runs the secret check as ValidateInstall does
// and refuses a secret-shaped path too.
func TestRestoreRefusesASecretShapedDestination(t *testing.T) {
	cfg, home := testEnv(t)
	_, err := Restore(cfg.RepoRoot, home, filepath.Join(home, ".rt", "auth.json"), "x")
	if err == nil || !strings.Contains(err.Error(), "secret-shaped") {
		t.Fatalf("err = %v, want a secret-shaped refusal", err)
	}
}

// Uninstall and status take a plan with a secret-shaped destination, so
// a skill an older dotcrate installed with such a file can still be removed
// and inspected; only install refuses it.
func TestUninstallAndStatusTakeASecretShapedPlan(t *testing.T) {
	cfg, home := testEnv(t)
	good := renderRec(cfg, home, "ok.md")
	write(t, good.Source, "v1")
	if _, err := ApplyInstall(cfg, home, []plan.Record{good}); err != nil {
		t.Fatal(err)
	}
	secret := renderRec(cfg, home, "x.db")
	write(t, secret.Source, "data")
	secret.Destination = filepath.Join(home, ".rt", "skills", "s", "fixtures", "x.db")
	records := []plan.Record{good, secret}
	if _, err := ApplyInstall(cfg, home, records); err == nil {
		t.Fatal("install took a secret-shaped destination")
	}
	if _, err := Status(cfg, home, records); err != nil {
		t.Fatalf("status: %v", err)
	}
	if _, err := ApplyUninstall(cfg, home, records); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(good.Destination); err == nil {
		t.Fatal("uninstall left the installed file")
	}
}
