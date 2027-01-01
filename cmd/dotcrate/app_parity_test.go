package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// parityRepo is the hermetic round-trip fixture, plus an own agent
// definition and an override, so both component types and a rename are
// on the path.
func parityRepo(t *testing.T) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha component for tests\n---\n\n# Alpha\n\nSee [notes](notes.md).\n")
	write(t, filepath.Join(repo, "skills", "alpha", "notes.md"), "Plain notes.\n")
	write(t, filepath.Join(repo, "agents", "helper.md"), "---\nname: helper\ndescription: helper for tests\n---\n\n# Helper\n")
	write(t, filepath.Join(repo, "seeds", "cfg.toml"), "seeded = true\n")
	write(t, filepath.Join(repo, "install.yml"),
		"overrides:\n  own/helper: aide\nruntimes:\n  claude:\n    skills: all\n    agents: all\n  codex:\n    skills: all\n")
	return plan.Config{RepoRoot: repo}, home
}

// homeTree maps every file under home, outside the config and dotcrate's
// lock files, to its content; paths are home-relative with the config
// path normalized away.
func homeTree(t *testing.T, home, repo string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == repo {
			return fs.SkipDir
		}
		if d.IsDir() || d.Name() == "lock" || strings.HasSuffix(d.Name(), ".lock") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(home, path)
		content := strings.ReplaceAll(string(data), home, "HOME")
		if d.Name() == "state.json" {
			content = "state" // hashes match iff the trees match; paths carry home
		}
		out[filepath.ToSlash(rel)] = content
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The facade's plan, check, install, status, and uninstall agree with
// the CLI's on the same fixture: cmd/dotcrate is not routed through
// internal/app yet, so this test keeps the two in step.
func TestFacadeAgreesWithCLI(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cliCfg, cliHome := parityRepo(t)
	appCfg, appHome := parityRepo(t)
	s, err := app.Load(appCfg.RepoRoot, appHome)
	if err != nil {
		t.Fatal(err)
	}

	lines, err := planLines(cliCfg, cliHome, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range s.Records() {
		got = append(got, strings.ReplaceAll(r.Line, appHome, cliHome))
	}
	if !slices.Equal(got, lines) {
		t.Fatalf("plan differs:\nfacade:\n%s\ncli:\n%s", strings.Join(got, "\n"), strings.Join(lines, "\n"))
	}

	for _, verb := range []string{"check", "install"} {
		if _, err := do(cliCfg, cliHome, verb); err != nil {
			t.Fatalf("cli %s: %v", verb, err)
		}
		if _, err := s.Run(verb); err != nil {
			t.Fatalf("facade %s: %v", verb, err)
		}
	}
	cli, fac := homeTree(t, cliHome, cliCfg.RepoRoot), homeTree(t, appHome, appCfg.RepoRoot)
	if len(cli) < 5 || !maps.Equal(cli, fac) {
		t.Fatalf("installed trees differ:\ncli %v\nfacade %v", cli, fac)
	}

	// drift one file in both: status must agree
	for _, home := range []string{cliHome, appHome} {
		write(t, filepath.Join(home, ".claude", "agents", "aide.md"), "edited\n")
	}
	mustSay(t, "status", mustDo(t, cliCfg, cliHome, "status", "-v"), `! 1 component needs attention

  ~ agents/aide   claude   edited there, install replaces your edit
      ~ ~/.claude/agents/aide.md

→ dotcrate install
`)
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	var facStatus []string
	for _, v := range s.Status() {
		if v.Code != "OK" {
			facStatus = append(facStatus, strings.ReplaceAll(v.String(), appHome, cliHome))
		}
	}
	// dotcrate status reads the facade too: hold its verdicts against core's
	records, err := plan.Compose(cliCfg, cliHome)
	if err != nil {
		t.Fatal(err)
	}
	verdicts, err := core.Status(cliCfg, cliHome, records)
	if err != nil {
		t.Fatal(err)
	}
	var coreStatus []string
	for _, v := range core.Discrepancies(verdicts) {
		coreStatus = append(coreStatus, v.String())
	}
	if len(coreStatus) != 1 || !slices.Equal(facStatus, coreStatus) {
		t.Fatalf("status differs from core: facade %v, core %v", facStatus, coreStatus)
	}

	if _, err := do(cliCfg, cliHome, "uninstall"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run("uninstall"); err != nil {
		t.Fatal(err)
	}
	cli, fac = homeTree(t, cliHome, cliCfg.RepoRoot), homeTree(t, appHome, appCfg.RepoRoot)
	for k := range cli {
		if strings.HasPrefix(k, ".dotcrate/backups/") {
			delete(cli, k) // backup names are timestamps
		}
	}
	for k := range fac {
		if strings.HasPrefix(k, ".dotcrate/backups/") {
			delete(fac, k)
		}
	}
	if !maps.Equal(cli, fac) {
		t.Fatalf("trees after uninstall differ:\ncli %v\nfacade %v", cli, fac)
	}
}

// dotcrate review and the facade's Vet and Approve agree: install refuses the
// same component with the same message, an approval writes the same
// ledger line, and the install after it writes the same tree.
func TestFacadeAgreesWithCLIOnVet(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cliCfg, cliHome := vendoredRepo(t)
	appCfg, appHome := vendoredRepo(t)
	s, err := app.Load(appCfg.RepoRoot, appHome)
	if err != nil {
		t.Fatal(err)
	}

	_, cliErr := do(cliCfg, cliHome, "install")
	_, appErr := s.Run("install")
	if cliErr == nil || appErr == nil || !app.IsUnapproved(cliErr) || !app.IsUnapproved(appErr) ||
		cliErr.Error() != strings.ReplaceAll(appErr.Error(), appHome, cliHome) {
		t.Fatalf("refusals differ:\ncli    %v\nfacade %v", cliErr, appErr)
	}

	cli, err := app.Load(cliCfg.RepoRoot, cliHome)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := reviewWith(cli, "", "y\n", true); err != nil {
		t.Fatalf("dotcrate review: %v\n%s", err, out)
	}
	views, err := s.Vet("")
	if err != nil || len(views) != 1 {
		t.Fatalf("facade Vet = %+v, %v", views, err)
	}
	if err := s.Approve(views[0].ID); err != nil {
		t.Fatal(err)
	}
	cliLedger, appLedger := read(t, vet.LedgerPath(cliCfg.RepoRoot)), read(t, vet.LedgerPath(appCfg.RepoRoot))
	if cliLedger != appLedger || !strings.Contains(cliLedger, " src-a/gamma aaaa ") {
		t.Fatalf("ledgers differ:\ncli    %q\nfacade %q", cliLedger, appLedger)
	}

	if _, err := do(cliCfg, cliHome, "install"); err != nil {
		t.Fatalf("cli install after vet: %v", err)
	}
	if _, err := s.Run("install"); err != nil {
		t.Fatalf("facade install after approve: %v", err)
	}
	if c, f := homeTree(t, cliHome, cliCfg.RepoRoot), homeTree(t, appHome, appCfg.RepoRoot); len(c) == 0 || !maps.Equal(c, f) {
		t.Fatalf("installed trees differ:\ncli %v\nfacade %v", c, f)
	}
}
