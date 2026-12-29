package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/plan"
)

func planFixture(t *testing.T) (plan.Config, string) {
	t.Helper()
	cfg, home := minimalRepo(t)
	repo := cfg.RepoRoot
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: own alpha\n---\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: vendored alpha\n---\n")
	write(t, filepath.Join(repo, "install.yml"),
		"runtimes:\n  claude:\n    skills: all\noverrides:\n  src-a/alpha: alpha-vendored\n")
	return cfg, home
}

// planLines is the plan as dotcrate install --dry-run --verbose prints it.
// Without verbose, each line ends before the tab, as the canonical one does.
func planLines(cfg plan.Config, home string, verbose bool) ([]string, error) {
	records, err := validPlan(cfg, home)
	if err != nil {
		return nil, err
	}
	lines, err := recordLines(cfg, records)
	for i := range lines {
		if !verbose {
			lines[i], _, _ = strings.Cut(lines[i], "\t")
		}
	}
	return lines, err
}

func TestVerbosePlanStartsWithTheCanonicalSerialization(t *testing.T) {
	cfg, home := planFixture(t)
	records, err := plan.Compose(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := planLines(cfg, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != len(records) {
		t.Fatalf("%d lines for %d records", len(lines), len(records))
	}
	for i, r := range records {
		if lines[i] != r.Line() {
			t.Fatalf("line %d = %q, want canonical %q", i, lines[i], r.Line())
		}
	}
}

// TestPlanGolden pins both serializations byte for byte. The temp home
// is written as $HOME so the files are stable across runs and machines.
func TestPlanGolden(t *testing.T) {
	cfg, home := planFixture(t)
	for golden, verbose := range map[string]bool{"plan.golden": false, "plan-verbose.golden": true} {
		lines, err := planLines(cfg, home, verbose)
		if err != nil {
			t.Fatal(err)
		}
		// slashes keep one golden valid on windows too
		got := filepath.ToSlash(strings.ReplaceAll(strings.Join(lines, "\n")+"\n", home, "$HOME"))
		want := read(t, filepath.Join("testdata", golden))
		if got != want {
			t.Errorf("%s mismatch\n got:\n%s\nwant:\n%s", golden, got, want)
		}
	}
}

// agentsFixture extends planFixture with agent definitions: an
// own one, and a vendored src-a/alpha that the src-a/alpha override
// renames along with the skill of the same key.
func agentsFixture(t *testing.T) (plan.Config, string) {
	t.Helper()
	cfg, home := planFixture(t)
	repo := cfg.RepoRoot
	write(t, filepath.Join(repo, "agents", "reviewer.md"),
		"---\nname: reviewer\ndescription: own reviewer\n---\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "agents", "alpha.md"),
		"---\nname: alpha\ndescription: vendored alpha agent definition\n---\n")
	write(t, filepath.Join(repo, "install.yml"),
		"runtimes:\n  claude:\n    skills: {all: true, exclude: [alpha]}\n    agents: all\n  codex:\n    skills: all\n"+
			"overrides:\n  src-a/alpha: alpha-vendored\n")
	return cfg, home
}

func TestPlanAgentsGolden(t *testing.T) {
	cfg, home := agentsFixture(t)
	for golden, verbose := range map[string]bool{"plan-agents.golden": false, "plan-agents-verbose.golden": true} {
		lines, err := planLines(cfg, home, verbose)
		if err != nil {
			t.Fatal(err)
		}
		got := filepath.ToSlash(strings.ReplaceAll(strings.Join(lines, "\n")+"\n", home, "$HOME"))
		want := read(t, filepath.Join("testdata", golden))
		if got != want {
			t.Errorf("%s mismatch\n got:\n%s\nwant:\n%s", golden, got, want)
		}
	}
}

// An error about a component can quote a name or a text from a borrowed file.
// A line break in it does not start a line of its own.
func TestPlanErrorsKeepABorrowedTextOnOneLine(t *testing.T) {
	for _, c := range []struct{ file, frontmatter, selects string }{
		{"hooks/guard/HOOK.md", "requires", "claude:\n    hooks: all"},
		{"agents/a.md", "name: a\neffort", "codex:\n    agents: all"},
	} {
		home := t.TempDir()
		cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
		write(t, filepath.Join(cfg.RepoRoot, filepath.FromSlash(c.file)), "---\ndescription: d\n"+c.frontmatter+": [\"x\\nremoved 3 files\"]\n---\nDo it.\n")
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  "+c.selects+"\n")
		for name, run := range map[string]command{"install --dry-run": dryRunCommand(false), "uninstall": runUninstall, "status --runtimes": runtimeStatus} {
			if err := run(cfg, home); err == nil || !strings.Contains(errorLine(err), `x\nremoved 3 files`) {
				t.Errorf("%s, %s: %v", c.file, name, err)
			}
		}
	}
}

// An error about the user's own install.yml keeps its lines.
func TestConfigErrorsKeepTheirLines(t *testing.T) {
	cfg, home := planFixture(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    skills: all\n")
	if err := dryRunCommand(false)(cfg, home); err == nil || !strings.Contains(errorLine(err), "\n  line 4: ") {
		t.Errorf("dry run: %v", err)
	}
}

// The system quotes a path as it is in an error. A line break in a name of
// that path does not start a line of its own, whichever command reads it.
func TestAnUnreadablePathStaysOnOneLine(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a line break in a file name and a directory that cannot be read")
	}
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	hook := filepath.Join(cfg.RepoRoot, "hooks", "guard\nremoved 3 files")
	write(t, filepath.Join(hook, "HOOK.md"), "---\ndescription: d\n---\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	if err := os.Mkdir(filepath.Join(hook, "lib"), 0); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]command{
		"check": runCheck, "status": strictStatus, "status --runtimes": runtimeStatus, "review": reviewCommand("", false),
		"install": runInstall, "install --dry-run": dryRunCommand(false), "uninstall": runUninstall,
	} {
		if err := run(cfg, home); err == nil || !strings.Contains(errorLine(err), `guard\nremoved 3 files/lib: `) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The same holds for the warning that a run is not in the source history.
func TestAWarningKeepsAPathOnOneLine(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a line break in a file name and a directory that cannot be read")
	}
	repo := t.TempDir()
	write(t, filepath.Join(repo, "sources.yml"), "directories:\n  - path: upstream\n    contents:\n      - path: src\n        git: {url: file:///x, ref: main}\n")
	write(t, filepath.Join(repo, "upstream", "src", "keep"), "")
	if err := os.Mkdir(filepath.Join(repo, "upstream", "src", "a\nb"), 0); err != nil {
		t.Fatal(err)
	}
	out := capture(t, &os.Stderr, func() {
		finishRecord(history.Start(repo, filepath.Join(repo, "history"), history.Update, ""), nil, "")
	})
	if !strings.Contains(out, `src/a\nb: `) {
		t.Errorf("got %q", out)
	}
}
