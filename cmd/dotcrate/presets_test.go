package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// selectionTranscript installs every approved skill into two runtimes,
// then switches both to the selection install writes and records all that
// follows: plan records, approvals, findings, status, what install says
// and leaves on disk (so what it prunes), and the same for uninstall.
func selectionTranscript(t *testing.T, overrides, presets, skills string) string {
	t.Helper()
	cfg, home := minimalRepo(t)
	repo := cfg.RepoRoot
	for _, dir := range []string{"skills/alpha", "skills/beta", "upstream/src-a/skills/gamma"} {
		name := filepath.Base(dir)
		write(t, filepath.Join(repo, dir, "SKILL.md"), "---\nname: "+name+"\ndescription: "+name+" for tests\n---\n")
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
	write(t, filepath.Join(repo, "sources.yml"), "directories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: u, ref: v1}\n")
	write(t, filepath.Join(repo, "dotcrate.lock"), "directories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n")
	vettest.Approve(repo)
	if err := runInstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	// delta arrives without an approval
	write(t, filepath.Join(repo, "upstream/src-a/skills/delta/SKILL.md"), "---\nname: delta\ndescription: delta for tests\n---\n")
	write(t, filepath.Join(repo, "install.yml"),
		overrides+presets+"runtimes:\n  claude: {skills: "+skills+"}\n  codex: {skills: "+skills+"}\n")

	var b strings.Builder
	say := func(head string, v any, err error) {
		fmt.Fprintf(&b, "%s: %+v\nerror: %v\n", head, v, err)
	}
	records, err := plan.Compose(cfg, home)
	say("plan", records, err)
	verdicts, err := core.Status(cfg, home, records)
	say("status", verdicts, err)
	pending, err := vet.Pending(cfg)
	say("approvals", pending, err)
	findings, err := check.ForInstall(cfg, home)
	say("findings", findings, err)
	s, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	say("digest", s.PlanDigest() != "", nil)
	disk := func() string {
		tree := homeTree(t, home, repo)
		var lines []string
		for _, path := range slices.Sorted(maps.Keys(tree)) {
			if !strings.Contains(path, "/backups/") { // named by the clock
				lines = append(lines, path+" "+tree[path])
			}
		}
		return strings.Join(lines, "\n")
	}
	say("install", nil, runInstall(cfg, home))
	say("disk", disk(), nil)
	say("uninstall", nil, runUninstall(cfg, home))
	say("disk", disk(), nil)
	out := hideHome(b.String(), home)
	// a message may name the preset; nothing else may differ
	return strings.ReplaceAll(out, " (preset shared)", "")
}

// hideHome replaces home by HOME in each form a message writes it: as it
// is, quoted with %q (a Windows path doubles its backslashes), and with
// forward slashes.
func hideHome(s, home string) string {
	quoted := strings.Trim(strconv.Quote(home), `"`)
	for _, form := range []string{quoted, home, strings.ReplaceAll(home, `\`, "/")} {
		s = strings.ReplaceAll(s, form, "HOME")
	}
	return s
}

// The Windows forms, checked on every platform.
func TestHideHomeCoversEveryFormOfAPath(t *testing.T) {
	const home = `C:\Users\R~1\001`
	in := fmt.Sprintf("%s\\repo %q C:/Users/R~1/001/repo", home, home+`\repo`)
	if got, want := hideHome(in, home), `HOME\repo "HOME\\repo" HOME/repo`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// TestAPresetEqualsItsExplicitList proves ADR 0022's rule for every row
// of its table that loads: a preset and the same list written out give
// the same plan, approvals, findings, status, prune and refusals.
func TestAPresetEqualsItsExplicitList(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	const rename = "overrides: {src-a/gamma: gamma-a}\n"
	for _, tc := range []struct {
		name, overrides, list string
		want                  string // in both transcripts, so a case tests what it says
	}{
		{"all, with an unapproved skill", "", "all", "src-a/delta"},
		{"all minus names", "", "{all: true, exclude: [delta, beta]}", "error: <nil>\ndisk: "},
		{"literal list, order kept", "", "[gamma, alpha]", "error: <nil>\ndisk: "},
		{"an unapproved skill alone", "", "[delta]", "src-a/delta"},
		{"empty", "", "[]", "STALE"},
		{"one name twice", "", "[alpha, alpha]", "check failed"},
		{"unknown name", "", "[alpha, ghost]", `unknown skill "ghost"`},
		{"unknown exclude", "", "{all: true, exclude: [ghost]}", `exclude names unknown skill "ghost"`},
		{"exclude twice", "", "{all: true, exclude: [delta, delta]}", "exclude repeats"},
		{"exclude leaves nothing", "", "{all: true, exclude: [alpha, beta, gamma, delta]}", "zero components"},
		{"renamed by an override", rename, "[gamma-a]", "skills/gamma-a/SKILL.md"},
		{"exclude by the renamed name", rename, "{all: true, exclude: [gamma-a, delta]}", "error: <nil>\ndisk: "},
		{"the shipped name after a rename", rename, "[gamma]", `unknown skill "gamma"`},
		{"two skills with one name", "overrides: {src-a/gamma: alpha}\n", "[alpha]", "collision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			explicit := selectionTranscript(t, tc.overrides, "", tc.list)
			preset := selectionTranscript(t, tc.overrides, "presets:\n  shared: "+tc.list+"\n", "preset:shared")
			if explicit != preset {
				t.Errorf("explicit list:\n%s\npreset:\n%s", explicit, preset)
			}
			if !strings.Contains(explicit, tc.want) {
				t.Errorf("the case does not show %q:\n%s", tc.want, explicit)
			}
		})
	}
}

// TestAnInvalidPresetReferenceStopsEveryVerbBeforeAWrite covers a config
// whose upstream/ is also out of sync: install must not fetch first.
// matrix: block
func TestAnInvalidPresetReferenceStopsEveryVerbBeforeAWrite(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for name, body := range map[string]string{
		"missing": "runtimes: {claude: {skills: preset:typo}}\n",
		"nested":  "presets: {a: all, b: preset:a}\nruntimes: {claude: {skills: preset:b}}\n",
		"type":    "presets: {a: all}\nruntimes: {claude: {hooks: preset:a}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := minimalRepo(t)
			repo := cfg.RepoRoot
			write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: alpha\n---\n")
			write(t, filepath.Join(repo, "install.yml"), "runtimes: {claude: {skills: all}}\n")
			if err := runInstall(cfg, home); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(repo, "sources.yml"), "directories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: u, ref: v1}\n")
			write(t, filepath.Join(repo, "dotcrate.lock"), "directories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n")
			write(t, filepath.Join(repo, "install.yml"), body)
			before := homeTree(t, home, repo)
			for verb, run := range map[string]command{
				"check": runCheck, "install": runInstall, "uninstall": runUninstall,
				"dry run": dryRunCommand(false), "status": runStatus,
			} {
				if err := run(cfg, home); err == nil || !strings.Contains(err.Error(), "preset") {
					t.Errorf("%s: err = %v, want the preset named", verb, err)
				}
			}
			if after := homeTree(t, home, repo); !maps.Equal(before, after) {
				t.Errorf("home changed: %v, was %v", after, before)
			}
			if _, err := os.Stat(filepath.Join(repo, "upstream")); err == nil {
				t.Error("install fetched before it read the selection")
			}
			if _, err := os.Stat(core.HistoryPath(home, repo)); err == nil {
				t.Error("install recorded a fetch it did not start")
			}
		})
	}
}

// TestExplainNamesWhySkillsAreSelected covers the three reasons, and that
// plain output does not mention them.
func TestExplainNamesWhySkillsAreSelected(t *testing.T) {
	cfg, home := explainFixture(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"),
		"presets: {shared: {all: true, exclude: [alpha]}}\noverrides: {src-a/alpha: alpha-vendored}\n"+
			"runtimes:\n  claude: {skills: preset:shared}\n  codex: {skills: preset:shared}\n  opencode: {skills: [alpha]}\n  pi: {skills: all}\n")
	explained, err := planLines(cfg, home, true)
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Join(explained, "\n")
	for _, want := range []string{
		"# src-a/alpha, override renames to alpha-vendored, selected by preset:shared",
		"# own/alpha, selected by list",
		"# own/alpha, selected by all",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("--explain lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "selected by preset:shared"); n != 2 {
		t.Errorf("preset named on %d records, want claude's and codex's", n)
	}
	plain, err := planLines(cfg, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(plain, "\n"), "preset") {
		t.Errorf("the canonical plan names the preset:\n%s", strings.Join(plain, "\n"))
	}
}
