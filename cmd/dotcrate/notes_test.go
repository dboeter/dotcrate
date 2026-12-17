package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const codexStop = "---\ndescription: d\ncodex:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n"

// dotcrate install prints the Codex approval note when hooks.json changed; an
// unchanged reinstall and uninstall print none.
func TestInstallPrintsTheCodexApprovalNoteOnlyWhenHooksJSONChanged(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), codexStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  codex:\n    hooks: all\n")
	note := "NOTE " + filepath.Join(home, ".codex", "hooks.json")
	run := func(fn func() error) string {
		t.Helper()
		return captureStdout(t, func() {
			if err := fn(); err != nil {
				t.Fatal(err)
			}
		})
	}
	if out := run(func() error { return runInstall(cfg, home) }); !strings.Contains(out, note) || !strings.Contains(out, "/hooks") {
		t.Fatalf("first install printed %q, want a line starting %q that names /hooks", out, note)
	}
	if out := run(func() error { return runInstall(cfg, home) }); strings.Contains(out, "NOTE") {
		t.Fatalf("unchanged reinstall printed %q, want no NOTE", out)
	}
	if out := run(func() error { return runUninstall(cfg, home) }); strings.Contains(out, "NOTE") {
		t.Fatalf("uninstall printed %q, want no NOTE", out)
	}
}
