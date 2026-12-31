package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const codexStop = "---\ndescription: d\ncodex:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n"

var claudeStop = strings.Replace(codexStop, "codex:", "claude:", 1)

// dotcrate install says that Codex asks for an approval when hooks.json
// changed; an unchanged reinstall and uninstall do not.
func TestInstallPrintsTheCodexApprovalNoteOnlyWhenHooksJSONChanged(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), codexStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  codex:\n    hooks: all\n")
	const note = "! ~/.codex/hooks.json"
	out := mustDo(t, cfg, home, "install")
	mustHave(t, "the first install", out, "✓ Installed, 1 component changed\n\n  + hooks/guard   codex\n\n  "+note, "/hooks")
	if out := mustDo(t, cfg, home, "install"); strings.Contains(filepath.ToSlash(out), note) {
		t.Errorf("an unchanged reinstall says\n%s", out)
	}
	if out := mustDo(t, cfg, home, "uninstall"); strings.Contains(filepath.ToSlash(out), note) {
		t.Errorf("uninstall says\n%s", out)
	}
}
