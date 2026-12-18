package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func TestAntigravityAllExpansion(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    skills: all\n"+overrides)
	records, err := AntigravityPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"render|antigravity|REPO/skills/my-deploy/SKILL.md|HOME/.gemini/config/skills/my-deploy/SKILL.md|managed",
		"render|antigravity|REPO/upstream/anthropic-skills/skills/pdf/SKILL.md|HOME/.gemini/config/skills/pdf/SKILL.md|managed",
		"render|antigravity|REPO/upstream/anthropic-skills/skills/pdf/scripts/x.py|HOME/.gemini/config/skills/pdf/scripts/x.py|managed",
		"render|antigravity|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.gemini/config/skills/pdf-tools/SKILL.md|managed",
	}
	var got []string
	for _, r := range records {
		line := strings.ReplaceAll(r.Line(), cfg.RepoRoot, "REPO")
		got = append(got, filepath.ToSlash(strings.ReplaceAll(line, home, "HOME")))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAntigravityIgnoresClaudeOnlyManifest(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: all\n")
	records, err := AntigravityPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("antigravity planned %d records without an antigravity runtime entry", len(records))
	}
}

// An installation that owns the rule under an earlier file name: agy loads
// every file in rules/, so the next install places the new file and
// removes the old one, after a backup when it was edited. A rule of the
// user's own stays, and uninstall then leaves no rule of dotcrate's.
func TestAntigravityRuleUnderAnEarlierNameIsReplaced(t *testing.T) {
	for name, edit := range map[string]string{"unchanged": "", "edited": agyAlwaysOn + "# my edit\n"} {
		t.Run(name, func(t *testing.T) {
			cfg, home := fixture(t, "runtimes:\n  antigravity:\n    instructions: instructions/AGENTS.md\n")
			write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), "# me\n")
			records, err := AntigravityPlan(cfg, home)
			if err != nil || len(records) != 1 {
				t.Fatalf("records = %v, %v; want one", records, err)
			}
			rule := records[0].Destination
			earlier := filepath.Join(filepath.Dir(rule), "earlier.md")
			mine := filepath.Join(filepath.Dir(rule), "mine.md")
			old := records[0]
			old.Destination = earlier
			if _, err := core.ApplyInstall(cfg, home, []plan.Record{old}); err != nil {
				t.Fatal(err)
			}
			write(t, mine, "# mine\n")
			if edit != "" {
				write(t, earlier, edit)
			}
			if _, err := core.ApplyInstall(cfg, home, records); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(rule); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(earlier); !os.IsNotExist(err) {
				t.Errorf("install left the earlier rule file: %v", err)
			}
			backups, err := core.Backups(home, earlier)
			if err != nil || (len(backups) == 1) != (edit != "") {
				t.Fatalf("backups = %v, %v", backups, err)
			}
			if edit != "" {
				if got, err := os.ReadFile(backups[0]); err != nil || string(got) != edit {
					t.Errorf("backup = %q, %v; want the edited rule", got, err)
				}
			}
			if _, err := core.ApplyUninstall(cfg, home, records); err != nil {
				t.Fatal(err)
			}
			left, err := os.ReadDir(filepath.Dir(rule))
			if err != nil || len(left) != 1 || left[0].Name() != "mine.md" {
				t.Errorf("rules after uninstall = %v, %v; want only mine.md", left, err)
			}
		})
	}
}

func TestAntigravityInstructionsBecomeAnAlwaysOnRule(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    instructions: instructions/AGENTS.md\n")
	src := filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md")
	write(t, src, "# me\n")
	want := []string{"render|antigravity|REPO/instructions/AGENTS.md|HOME/.gemini/config/rules/dotcrate.md|managed"}
	if got := planLines(t, AntigravityPlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	records, _ := AntigravityPlan(cfg, home)
	got, err := core.Render(cfg, records[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\ntrigger: always_on\n---\n\n# me\n"; string(got) != want {
		t.Fatalf("rule = %q, want %q", got, want)
	}
	// a source with its own frontmatter chose its trigger
	write(t, src, "---\ntrigger: manual\n---\n# me\n")
	if got, _ := core.Render(cfg, records[0]); string(got) != "---\ntrigger: manual\n---\n# me\n" {
		t.Fatalf("rule with frontmatter = %q", got)
	}
	// frontmatter without a trigger gains always_on; a leading horizontal
	// rule is not frontmatter
	for in, want := range map[string]string{
		"---\ndescription: house rules\n---\n# me\n": "---\ntrigger: always_on\ndescription: house rules\n---\n# me\n",
		"---\n# me\n": "---\ntrigger: always_on\n---\n\n---\n# me\n",
	} {
		write(t, src, in)
		if got, err := core.Render(cfg, records[0]); err != nil || string(got) != want {
			t.Fatalf("rule from %q = %q, %v; want %q", in, got, err, want)
		}
	}
}

// agy truncates a rule over 24,000 bytes; dotcrate refuses before mutation.
// matrix: block
func TestAntigravityRefusesARuleOverTheLimit(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    instructions: instructions/AGENTS.md\n")
	src := filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md")
	// the limit counts the added frontmatter
	write(t, src, strings.Repeat("x", agyRuleLimit-len(agyAlwaysOn)+1))
	_, err := AntigravityPlan(cfg, home)
	if err == nil || !strings.Contains(err.Error(), "24000") {
		t.Fatalf("err = %v, want the 24000-byte limit", err)
	}
	write(t, src, strings.Repeat("x", agyRuleLimit-len(agyAlwaysOn)))
	if _, err := AntigravityPlan(cfg, home); err != nil {
		t.Fatalf("a rule of exactly 24000 bytes: %v", err)
	}
}
