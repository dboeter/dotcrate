package adapters

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
)

// The handover runbook in core.md §Recovery, run with its own commands
// against a fake Dotagents tree: install refuses while ~/.claude/agents
// is a link, succeeds after the runbook, and the Dotagents tree is left
// as it was.
func TestHandoverRunbook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks and the runbook's shell commands")
	}
	if out, err := exec.Command("cp", "--remove-destination", "--version").CombinedOutput(); err != nil {
		t.Skipf("the runbook's cp --remove-destination needs GNU cp: %s", out)
	}
	cfg, home := fixture(t, "runtimes:\n  claude:\n    agents: [helper]\n    instructions: instructions/claude.md\n    settings: settings/claude.json\n")
	repo := cfg.RepoRoot
	write(t, filepath.Join(repo, "agents", "helper.md"), "---\nname: helper\ndescription: d\n---\nmine\n")
	write(t, filepath.Join(repo, "instructions", "claude.md"), "# mine\n")
	write(t, filepath.Join(repo, "settings", "claude.json"), `{"model": "opus"}`)

	dot := filepath.Join(home, "dotagents")
	tree := map[string]string{
		"agents/helper.md": "theirs\n",
		"agents/other.md":  "other\n",
		"CLAUDE.md":        "# theirs\n",
		"settings.json":    `{"model": "sonnet", "env": {"A": "1"}}`,
	}
	for rel, content := range tree {
		write(t, filepath.Join(dot, rel), content)
	}
	claude := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agents", "CLAUDE.md", "settings.json"} {
		if err := os.Symlink(filepath.Join(dot, name), filepath.Join(claude, name)); err != nil {
			t.Fatal(err)
		}
	}
	installErr := func() error {
		records, err := ClaudePlan(cfg, home)
		if err != nil {
			t.Fatal(err)
		}
		_, err = core.ApplyInstall(cfg, home, records)
		return err
	}
	if err := installErr(); err == nil || !strings.Contains(err.Error(), "is a symlink to") {
		t.Fatalf("install before the handover: %v", err)
	}
	sh := func(script string) {
		t.Helper()
		cmd := exec.Command("sh", "-c", script)
		cmd.Dir = claude
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", script, err, out)
		}
	}
	// the runbook's commands, verbatim but for the placeholder
	sh(`D=agents; cp -R "$(readlink -f $D)" $D.tmp && rm $D && mv $D.tmp $D`)
	sh(`F=settings.json; cp --remove-destination "$(readlink -f $F)" $F`)
	if err := installErr(); err != nil {
		t.Fatalf("install after the handover: %v", err)
	}
	for rel, content := range tree {
		if got := read(t, filepath.Join(dot, rel)); got != content {
			t.Errorf("Dotagents' %s changed: %q", rel, got)
		}
	}
	for _, name := range []string{"agents", "CLAUDE.md", "settings.json"} {
		if fi, err := os.Lstat(filepath.Join(claude, name)); err != nil || fi.Mode()&os.ModeSymlink != 0 {
			t.Errorf("~/.claude/%s is still a link or missing: %v", name, err)
		}
	}
	if got := read(t, filepath.Join(claude, "agents", "other.md")); got != "other\n" {
		t.Errorf("a file dotcrate did not place changed: %q", got)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
