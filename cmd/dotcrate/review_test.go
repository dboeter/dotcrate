package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// vendoredRepo is a config with one own skill and one vendored skill,
// both selected for claude, with coherent manifests and no approvals.
func vendoredRepo(t *testing.T) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# Alpha\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md"), "---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# Gamma\n")
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n"+
		"  - path: upstream\n    contents:\n      - path: src-a\n        git:\n          url: https://example.com/a\n          ref: v1\n")
	write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n"+
		"  - path: upstream\n    contents:\n      - path: src-a\n        git:\n          sha: aaaa\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	return plan.Config{RepoRoot: repo}, home
}

func assertRefused(t *testing.T, err error, home string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "src-a/gamma") || strings.Contains(err.Error(), "own/alpha") {
		t.Fatalf("err = %v; want a refusal naming src-a/gamma only", err)
	}
	if exists(filepath.Join(home, ".claude", "skills")) {
		t.Fatal("a refused install placed files")
	}
}

// Every install path refuses a selected vendored component the ledger
// does not approve, before any runtime mutation: the CLI's install (and
// its dry run says so), and the facade's run (the TUI). Check only warns.
// matrix: block
func TestInstallRefusesUnapprovedVendoredComponent(t *testing.T) {
	t.Run("install", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		assertRefused(t, commands["install"](cfg, home), home)
	})
	t.Run("dry run", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		captureStdout(t, func() { assertRefused(t, dryRun(t)(cfg, home), home) })
	})
	t.Run("facade run", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := s.Run("install")
		assertRefused(t, err, home)
		if !rep.Failed {
			t.Fatal("refused run not marked failed")
		}
	})
	t.Run("check warns, approval lets install through", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		if err := commands["check"](cfg, home); err != nil {
			t.Fatalf("check blocked on an unapproved component: %v", err)
		}
		vettest.Approve(cfg.RepoRoot)
		if err := commands["install"](cfg, home); err != nil {
			t.Fatal(err)
		}
		if !exists(filepath.Join(home, ".claude", "skills", "gamma", "SKILL.md")) {
			t.Fatal("approved gamma not installed")
		}
	})
}

func TestVetCommandApprovesOnlyWhatTheOperatorAccepts(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "delta", "SKILL.md"), "---\nname: delta\ndescription: delta skill for tests\n---\n")
	load := func() *app.Session {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	// off a terminal: shows every pending component, approves nothing
	var out bytes.Buffer
	err := reviewRun(load(), "", strings.NewReader("y\ny\n"), &out, false)
	if err == nil || !strings.Contains(err.Error(), "only on a terminal") {
		t.Fatalf("non-interactive vet = %v", err)
	}
	for _, want := range []string{"== src-a/delta (skills) from upstream/src-a", "== src-a/gamma (skills)", "+# Gamma", "showing every file", "digest sha256-v1:"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
	if exists(filepath.Join(cfg.RepoRoot, "dotcrate.vetted")) {
		t.Fatal("non-interactive vet wrote the ledger")
	}

	// on a terminal: approve delta, decline gamma
	out.Reset()
	err = reviewRun(load(), "", strings.NewReader("y\nn\n"), &out, true)
	if err == nil || !strings.Contains(err.Error(), "1 component(s) not approved") {
		t.Fatalf("interactive vet = %v\n%s", err, out.String())
	}
	ledger := read(t, filepath.Join(cfg.RepoRoot, "dotcrate.vetted"))
	if !strings.Contains(ledger, " src-a/delta aaaa ") || strings.Contains(ledger, "gamma") {
		t.Fatalf("ledger %q; want delta only", ledger)
	}
	if err := commands["install"](cfg, home); err == nil || !strings.Contains(err.Error(), "src-a/gamma") {
		t.Fatalf("install = %v; want gamma still refused", err)
	}

	// named, then nothing left
	out.Reset()
	if err := reviewRun(load(), "src-a/gamma", strings.NewReader("yes\n"), &out, true); err != nil {
		t.Fatalf("vet src-a/gamma = %v\n%s", err, out.String())
	}
	out.Reset()
	if err := reviewRun(load(), "", strings.NewReader(""), &out, true); err != nil || !strings.Contains(out.String(), "nothing to review") {
		t.Fatalf("vet with nothing pending = %v, %q", err, out.String())
	}
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
}

func TestReviewRoutes(t *testing.T) {
	for _, args := range [][]string{{"dotcrate", "review"}, {"dotcrate", "review", "src-a/gamma"}} {
		if run, verb, _, err := route(args, false); run == nil || verb != "review" || err != nil {
			t.Errorf("route(%v) = %v, %q, %v", args, run != nil, verb, err)
		}
	}
	if run, _, _, _ := route([]string{"dotcrate", "review", "a", "b"}, false); run != nil {
		t.Error("route accepted two review arguments")
	}
	// the old name says what replaced it
	if run, _, _, err := route([]string{"dotcrate", "vet"}, false); run != nil || err == nil || err.Error() != "dotcrate vet is gone: use dotcrate review" {
		t.Errorf("dotcrate vet: run %v, err %v", run != nil, err)
	}
}

// What dotcrate review prints is what the operator approves: control and
// invisible characters in component content are escaped, so a carriage
// return or an erase sequence cannot hide a line.
func TestVetEscapesControlCharacters(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "gamma", "notes.md"), "do-bad-thing\x1b[2K\rharmless\u202enote\r\nnext\n")
	s, err := app.Load(cfg.RepoRoot, home)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_ = reviewRun(s, "", strings.NewReader(""), &out, false)
	got := out.String()
	if strings.ContainsAny(got, "\x1b\u202e") || strings.Contains(got, "\rharmless") {
		t.Fatalf("raw control characters reached the output:\n%q", got)
	}
	if !strings.Contains(got, `+do-bad-thing\x1b[2K\rharmless\u202enote`) || !strings.Contains(got, "+next\n") {
		t.Fatalf("escaped line missing:\n%s", got)
	}
}

// A CRLF line is marked with ␍ so a change of line ending alone is
// visible, and no raw carriage return reaches the terminal.
func TestVetMarksCRLF(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "gamma", "notes.md"), "one\r\ntwo\n")
	s, err := app.Load(cfg.RepoRoot, home)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_ = reviewRun(s, "", strings.NewReader(""), &out, false)
	got := out.String()
	if strings.Contains(got, "\r") {
		t.Fatalf("raw CR reached the output:\n%q", got)
	}
	if !strings.Contains(got, "+one␍\n+two\n") {
		t.Fatalf("CRLF line not marked:\n%s", got)
	}
}

// A component name can hold an escape sequence; every line dotcrate review or a
// refusal prints names it escaped, so it cannot conceal what follows.
func TestVetEscapesComponentNamesInEveryMessage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names cannot hold control characters")
	}
	cfg, home := vendoredRepo(t)
	name := "ev\x1b[8mil"
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", name, "SKILL.md"), "---\nname: evil\ndescription: d\n---\n")
	for _, answers := range []string{"n\nn\n", "y\ny\n"} {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err = reviewRun(s, "", strings.NewReader(answers), &out, true)
		msg := out.String()
		if err != nil {
			msg += errorLine(err)
		}
		if strings.Contains(msg, "\x1b") {
			t.Fatalf("raw escape in vet output for answers %q:\n%q", answers, msg)
		}
	}
	if err := os.Remove(filepath.Join(cfg.RepoRoot, "dotcrate.vetted")); err != nil {
		t.Fatal(err)
	}
	err := commands["install"](cfg, home)
	if err == nil || strings.Contains(errorLine(err), "\x1b") || !strings.Contains(errorLine(err), `ev\x1b[8mil`) {
		t.Fatalf("install refusal = %q; want the name escaped", errorLine(err))
	}
}

// The source directory and the base snapshot name come from the config
// and the snapshot store, so a newline in either cannot fake a line of
// the review either.
func TestVetKeepsSourceAndBaseOnOneLine(t *testing.T) {
	var out bytes.Buffer
	w := &errWriter{w: &out}
	printVet(w, app.VetView{Key: "o/n", Type: "skill", Source: "src\nfake", Base: "snap\nfake", Digest: "d"})
	if w.err != nil {
		t.Fatal(w.err)
	}
	got := out.String()
	if !strings.Contains(got, `from upstream/src\nfake`+"\n") || !strings.Contains(got, `snapshot snap\nfake,`) {
		t.Fatalf("source or base not escaped onto one line:\n%s", got)
	}
}

// A newline in a component name cannot fake a line of the refusal.
func TestInstallRefusalKeepsANameOnOneLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names cannot hold a newline")
	}
	cfg, home := vendoredRepo(t)
	if err := os.Rename(filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "gamma"), filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "x\n  forged line")); err != nil {
		t.Fatal(err)
	}
	err := commands["install"](cfg, home)
	if err == nil || strings.Contains(errorLine(err), "\n  forged line") {
		t.Fatalf("install refusal = %q; want the name on one line", errorLine(err))
	}
}

// The reason for a refusal names a file of the component. A line break in that
// name does not end the line, so it cannot pass for the next component.
func TestReviewKeepsARefusalOnOneLine(t *testing.T) {
	var out strings.Builder
	printVet(&errWriter{w: &out}, app.VetView{Key: "a/x", Type: app.Skills, Refused: "x/l\napproved a/x is not a regular file"})
	if want := "== a/x (skills)\ncannot be approved: x/l\\napproved a/x is not a regular file\n\n"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}
