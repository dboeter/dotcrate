package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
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

// reviewWith reviews with these answers and returns all that it prints.
func reviewWith(s *app.Session, key, answers string, interactive bool) (string, error) {
	var out bytes.Buffer
	end, err := reviewRun(s, key, strings.NewReader(answers), printer{w: &out}, interactive, false)
	out.WriteString(seen(end))
	if err != nil && !errors.Is(err, errReported) {
		out.WriteString(seen(explain("", err)))
	}
	return out.String(), err
}

func mustLoad(t *testing.T, cfg plan.Config, home string) *app.Session {
	t.Helper()
	s, err := app.Load(cfg.RepoRoot, home)
	if err != nil {
		t.Fatal(err)
	}
	return s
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
		out, err := do(cfg, home, "install")
		assertRefused(t, err, home)
		mustSay(t, "install", out, "✗ Nothing installed, skills/gamma is not approved\n→ dotcrate review\n")
	})
	t.Run("dry run", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		out, err := do(cfg, home, "install", "--dry-run")
		if !errors.Is(err, errReported) || exists(filepath.Join(home, ".claude", "skills")) {
			t.Fatalf("err = %v; want a failure that writes nothing", err)
		}
		mustSay(t, "the dry run", out, `✗ Install would stop, skills/gamma is not approved

  Otherwise it would change
  + skills/alpha   claude
  + skills/gamma   claude

→ dotcrate review
`)
	})
	t.Run("facade run", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		rep, err := mustLoad(t, cfg, home).Run("install")
		assertRefused(t, err, home)
		if !rep.Failed {
			t.Fatal("refused run not marked failed")
		}
	})
	t.Run("check warns, approval lets install through", func(t *testing.T) {
		cfg, home := vendoredRepo(t)
		if _, err := do(cfg, home, "check"); err != nil {
			t.Fatalf("check blocked on an unapproved component: %v", err)
		}
		vettest.Approve(cfg.RepoRoot)
		if _, err := do(cfg, home, "install"); err != nil {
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

	// off a terminal: shows every pending component, approves nothing
	out, err := reviewWith(mustLoad(t, cfg, home), "", "y\ny\n", false)
	if !errors.Is(err, errReported) {
		t.Fatalf("a review off a terminal = %v", err)
	}
	mustSay(t, "a review off a terminal", out, `skills/delta   src-a, shown in full

  + SKILL.md
    ---
    name: delta
    description: delta skill for tests
    ---

skills/gamma   src-a, shown in full

  + SKILL.md
    ---
    name: gamma
    description: gamma skill for tests
    ---

    # Gamma

! 2 components to approve, which takes a terminal and your yes
→ dotcrate review
`)
	if exists(filepath.Join(cfg.RepoRoot, "dotcrate.vetted")) {
		t.Fatal("a review off a terminal wrote the ledger")
	}

	// on a terminal: approve delta, decline gamma
	out, err = reviewWith(mustLoad(t, cfg, home), "", "y\nn\n", true)
	if !errors.Is(err, errReported) {
		t.Fatalf("a declined review = %v\n%s", err, out)
	}
	mustHave(t, "a declined review", out, "\nApprove skills/delta? [y/N] ", "\nApprove skills/gamma? [y/N] ", "\n! Approved 1 component, 1 is left and install refuses it\n→ dotcrate review\n")
	ledger := read(t, filepath.Join(cfg.RepoRoot, "dotcrate.vetted"))
	if !strings.Contains(ledger, " src-a/delta aaaa ") || strings.Contains(ledger, "gamma") {
		t.Fatalf("ledger %q; want delta only", ledger)
	}
	if _, err := do(cfg, home, "install"); err == nil || !strings.Contains(err.Error(), "src-a/gamma") {
		t.Fatalf("install = %v; want gamma still refused", err)
	}

	// the end of the input is a no
	if out, err := reviewWith(mustLoad(t, cfg, home), "", "", true); !errors.Is(err, errReported) || !strings.HasSuffix(out, "\n! 1 component not approved, install refuses it\n→ dotcrate review\n") {
		t.Fatalf("a review without an answer = %v\n%s", err, out)
	}

	// named, then nothing left
	if out, err := reviewWith(mustLoad(t, cfg, home), "skills/gamma", "yes\n", true); err != nil || !strings.HasSuffix(out, "\n✓ Approved, nothing left to review\n") {
		t.Fatalf("a review of skills/gamma = %v\n%s", err, out)
	}
	if out, err := reviewWith(mustLoad(t, cfg, home), "", "", true); err != nil || out != "✓ Nothing to review, all 2 borrowed components are approved\n" {
		t.Fatalf("a review with nothing pending = %v, %q", err, out)
	}
	// the name of the source works too, as in the ledger
	if out, err := reviewWith(mustLoad(t, cfg, home), "src-a/gamma", "", true); err != nil || !strings.HasPrefix(out, "skills/gamma   src-a, shown in full\n") || !strings.HasSuffix(out, "\n✓ Approved already\n") {
		t.Fatalf("a review of src-a/gamma = %v\n%s", err, out)
	}
	for key, want := range map[string]string{
		"skills/nope":  "✗ Your config has no component skills/nope\n→ dotcrate review   shows what waits for you\n",
		"skills/alpha": "✗ skills/alpha is your own, only what you borrowed is reviewed\n",
	} {
		if out, err := reviewWith(mustLoad(t, cfg, home), key, "", true); err == nil || out != want {
			t.Errorf("a review of %s = %v\n%s", key, err, out)
		}
	}
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
}

// Ctrl-D ends the review. What is approved stays approved, and the end says how
// much is left without showing it.
// matrix: block
func TestReviewThatEndsEarly(t *testing.T) {
	cfg, home := vendoredRepo(t)
	for _, name := range []string{"delta", "zeta"} {
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", name, "SKILL.md"), skillText(name))
	}
	out, err := reviewWith(mustLoad(t, cfg, home), "", "y\n", true)
	if !errors.Is(err, errReported) || !strings.HasSuffix(out, "\nApprove skills/gamma? [y/N] \n\n! Approved 1 component, 2 are left and install refuses them\n→ dotcrate review\n") || strings.Contains(out, "skills/zeta") {
		t.Errorf("a review that ends after one answer = %v\n%s", err, out)
	}
	if ledger := read(t, filepath.Join(cfg.RepoRoot, "dotcrate.vetted")); strings.Count(ledger, " src-a/") != 1 {
		t.Errorf("ledger\n%s", ledger)
	}
}

func TestReviewRoutes(t *testing.T) {
	for _, args := range [][]string{{"review"}, {"review", "skills/gamma"}} {
		if inv, err := route(args, false); inv.run == nil || inv.verb != "review" || err != nil {
			t.Errorf("route(%v) = %v, %q, %v", args, inv.run != nil, inv.verb, err)
		}
	}
	if inv, err := route([]string{"review", "a", "b"}, false); inv.run != nil || err == nil {
		t.Error("route accepted two review arguments")
	}
	// the old name says what replaced it
	if out, err := do(plan.Config{}, "", "vet"); err == nil || out != "✗ dotcrate vet is gone\n→ dotcrate review\n" {
		t.Errorf("dotcrate vet: %v\n%s", err, out)
	}
}

// What dotcrate review prints is what the operator approves: control and
// invisible characters in component content are escaped, so a carriage
// return or an erase sequence cannot hide a line.
func TestVetEscapesControlCharacters(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "gamma", "notes.md"), "do-bad-thing\x1b[2K\rharmless\u202enote\r\nnext\n")
	got, _ := reviewWith(mustLoad(t, cfg, home), "", "", false)
	if strings.ContainsAny(got, "\x1b\u202e") || strings.Contains(got, "\rharmless") {
		t.Fatalf("raw control characters reached the output:\n%q", got)
	}
	if !strings.Contains(got, `    do-bad-thing\x1b[2K\rharmless\u202enote`) || !strings.Contains(got, "\n    next\n") {
		t.Fatalf("escaped line missing:\n%s", got)
	}
}

// A CRLF line is marked with ␍ so a change of line ending alone is
// visible, and no raw carriage return reaches the terminal.
func TestVetMarksCRLF(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "gamma", "notes.md"), "one\r\ntwo\n")
	got, _ := reviewWith(mustLoad(t, cfg, home), "", "", false)
	if strings.Contains(got, "\r") {
		t.Fatalf("raw CR reached the output:\n%q", got)
	}
	if !strings.Contains(got, "\n    one␍\n    two\n") {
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
		msg, _ := reviewWith(mustLoad(t, cfg, home), "", answers, true)
		if strings.Contains(msg, "\x1b") || !strings.Contains(msg, `Approve skills/ev\x1b[8mil? `) {
			t.Fatalf("raw escape in the review for answers %q:\n%q", answers, msg)
		}
	}
	if err := os.Remove(filepath.Join(cfg.RepoRoot, "dotcrate.vetted")); err != nil {
		t.Fatal(err)
	}
	out, err := do(cfg, home, "install")
	if err == nil || strings.Contains(out, "\x1b") || !strings.Contains(out, `skills/ev\x1b[8mil`) {
		t.Fatalf("install refusal = %q; want the name escaped", out)
	}
}

// The source directory and the base snapshot name come from the config
// and the snapshot store, so a newline in either cannot fake a line of
// the review either.
func TestVetKeepsSourceAndBaseOnOneLine(t *testing.T) {
	got := seen(vetScreen("skills/n", app.VetView{Source: "src\nfake", Base: "b", BaseLabel: "snap\nfake", Digest: "d"}, true))
	want := `skills/n   src\nfake, changed since you approved it

  No file changed

  digest          d
  compared with   snap\nfake
`
	if got != want {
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
	out, err := do(cfg, home, "install")
	if err == nil || strings.Contains(out, "\n  forged line") || !strings.Contains(out, `x\n  forged line`) {
		t.Fatalf("install refusal = %q; want the name on one line", out)
	}
}

// The reason for a refusal names a file of the component. A line break in that
// name does not end the line, so it cannot pass for the next component.
func TestReviewKeepsARefusalOnOneLine(t *testing.T) {
	got := seen(vetScreen("skills/x", app.VetView{Source: "a", Refused: "x/l\napproved a/x is not a regular file"}, false))
	if want := "✗ skills/x   a, cannot be approved\n\n  x/l\\napproved a/x is not a regular file\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A component that can never be approved is not a reason to review again. The
// end says what helps, and what was approved in the same run.
func TestReviewEndsWithWhatIsLeft(t *testing.T) {
	list := func(names ...string) []toReview {
		var out []toReview
		for _, name := range names {
			out = append(out, toReview{name: name, selected: true})
		}
		return out
	}
	unselected := []toReview{{name: "skills/x"}}
	for _, c := range []struct {
		end  reviewEnd
		want string
	}{
		{reviewEnd{shown: 1, refused: list("skills/x")}, "✗ Install refuses it, leave it out in install.yml or fix it in its source\n"},
		{reviewEnd{shown: 2, refused: list("skills/x"), approved: 1, interactive: true}, "✗ Install refuses skills/x, leave it out in install.yml or fix it in its source\n\n  The other one is approved\n"},
		{reviewEnd{shown: 5, refused: list("skills/x", "skills/y"), approved: 3, interactive: true}, "✗ Install refuses skills/x and skills/y, leave them out in install.yml or fix them in their source\n\n  The other 3 are approved\n"},
		{reviewEnd{shown: 2, refused: list("skills/x"), left: list("skills/y"), interactive: true}, "! 1 component not approved, install refuses it\n\n  ✗ skills/x cannot be approved, leave it out in install.yml or fix it in its source\n\n→ dotcrate review\n"},
		{reviewEnd{shown: 4, approved: 2, left: list("skills/x", "skills/y"), interactive: true}, "! Approved 2 components, 2 are left and install refuses them\n→ dotcrate review\n"},
		{reviewEnd{shown: 2, left: list("skills/x", "skills/y")}, "! 2 components to approve, which takes a terminal and your yes\n→ dotcrate review\n"},
		{reviewEnd{shown: 1, left: unselected, interactive: true}, "! 1 component not approved\n→ dotcrate review skills/x\n"},
		{reviewEnd{shown: 1, left: unselected}, "! 1 component to approve, which takes a terminal and your yes\n→ dotcrate review skills/x\n"},
	} {
		s := c.end.unfinished()
		if s.next == nil {
			t.Errorf("%+v: what is next is known", c.end)
		}
		mustSay(t, fmt.Sprintf("%+v", c.end), seen(s), c.want)
	}
	s := reviewEnd{shown: 1, refused: unselected}.unfinished()
	mustSay(t, "one that no runtime selects", seen(s), "! No runtime selects it, so that stops no install\n")
	if s.next != nil {
		t.Errorf("next = %v, want what the config needs", s.next)
	}
	mustSay(t, "one of two that no runtime selects", seen(reviewEnd{shown: 2, refused: unselected}.unfinished()), "! No runtime selects skills/x, so that stops no install\n")
	mustSay(t, "one that no runtime selects, and another approved", seen(reviewEnd{shown: 2, approved: 1, refused: unselected, interactive: true}.unfinished()),
		"! Approved 1 component, skills/x cannot be approved\n\n  No runtime selects it, so that stops no install\n")
}

// The name of a source and a component can stand for a skill and an agent
// definition. Install waits only for the one that a runtime selects.
func TestReviewOfTwoThatShareAName(t *testing.T) {
	for answers, end := range map[string]string{
		"n\ny\n": "! Approved 1 component, 1 is left\n→ dotcrate review skills/gamma\n",
		"y\nn\n": "! Approved 1 component, 1 is left and install refuses it\n→ dotcrate review\n",
		"n\nn\n": "! 2 components not approved, install refuses agents/gamma\n→ dotcrate review\n",
	} {
		cfg, home := vendoredRepo(t)
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "agents", "gamma.md"), "---\nname: gamma\ndescription: d\n---\n")
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    agents: all\n")
		if out, _ := reviewWith(mustLoad(t, cfg, home), "src-a/gamma", answers, true); !strings.HasSuffix(out, "\n"+end) {
			t.Errorf("the answers %q: %s\nwant the end\n%s", answers, out, end)
		}
	}
}

// The findings have the form of dotcrate check. A file has its path in the
// component, since two can have one name.
func TestReviewNamesTheFileOfAFinding(t *testing.T) {
	at := filepath.Join("cfg", "upstream", "a", "skills", "x")
	found := func(gate, file, message string) app.FindingView {
		return app.FindingView{Gate: gate, Level: check.LevelWarning, Path: filepath.Join(at, filepath.FromSlash(file)), Message: message}
	}
	v := app.VetView{Source: "a", Key: "a/x", Type: app.Skills, Findings: []app.FindingView{
		found(check.GateStatic, "one/run.sh", "code file flagged for review"), found(check.GateStatic, "two/run.sh", "code file flagged for review"),
		found(check.GateInjection, "SKILL.md", "line 3: eval"), found(check.GateInjection, "SKILL.md", "line 9: base64 decode"),
		found(check.GateJunk, "logo.png", "binary file"),
	}}
	mustHave(t, "the review", seen(vetScreen("skills/x", v, false)), `

  ! logo.png   binary file

  Suspicious lines, read them once
  ! SKILL.md:3, 9   eval, base64 decode

  2 code files
    one/run.sh
    two/run.sh

`)
	v = app.VetView{Source: "a", Key: "a/x", Type: app.Agents, Findings: []app.FindingView{
		{Gate: check.GateInjection, Level: check.LevelWarning, Path: filepath.Join("cfg", "upstream", "a", "agents", "x.md"), Message: "line 3: eval"},
	}}
	mustHave(t, "the review of an agent definition", seen(vetScreen("agents/x", v, false)), "\n  Suspicious lines, read them once\n  ! x.md:3   eval\n")
}

// A borrowed component with a link in it can never be approved. Nothing sends
// the user to a review of it, which cannot help.
func TestNoReviewOfWhatCannotBeApproved(t *testing.T) {
	cfg, home := vendoredRepo(t)
	if err := os.Symlink("SKILL.md", filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "gamma", "l")); err != nil {
		t.Skip(err)
	}
	const why = "l is not a regular file; a vendored component must be plain files\n"
	for _, args := range []string{"install", "install --dry-run", "status", "check"} {
		out, _ := do(cfg, home, strings.Fields(args)...)
		mustHave(t, args, out, "cannot be approved: "+why)
		if strings.Contains(out, "→") || strings.Count(out, "✗ skills/gamma ") != 1 {
			t.Errorf("%s names a next step, or the same error twice:\n%s", args, out)
		}
	}
	out, err := reviewWith(mustLoad(t, cfg, home), "", "", false)
	if !errors.Is(err, errReported) {
		t.Errorf("the review: %v", err)
	}
	mustSay(t, "the review", out, "✗ skills/gamma   src-a, cannot be approved\n\n  "+why+"\n✗ Install refuses it, leave it out in install.yml or fix it in its source\n")
}
