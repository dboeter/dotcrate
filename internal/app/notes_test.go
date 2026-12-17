package app

import (
	"path/filepath"
	"strings"
	"testing"
)

// Install from the TUI reports the Codex approval note in its lines when
// hooks.json changed; an unchanged reinstall and uninstall report none.
func TestSessionInstallReportsTheCodexApprovalNote(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "hooks", "guard", "HOOK.md"),
		"---\ndescription: d\ncodex:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n")
	write(t, filepath.Join(repo, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  codex:\n    hooks: all\n")
	s := load(t, repo, home)
	note := "NOTE " + filepath.Join(home, ".codex", "hooks.json")
	notes := func(verb string) []string {
		t.Helper()
		rep, err := s.Run(verb)
		if err != nil || rep.Failed {
			t.Fatalf("%s: %v %+v", verb, err, rep)
		}
		var out []string
		for _, l := range rep.Lines {
			if strings.HasPrefix(l, "NOTE ") {
				out = append(out, l)
			}
		}
		return out
	}
	if got := notes("install"); len(got) != 1 || !strings.HasPrefix(got[0], note) {
		t.Fatalf("first install notes = %q, want one starting %q", got, note)
	}
	if got := notes("install"); len(got) != 0 {
		t.Fatalf("unchanged reinstall notes = %q, want none", got)
	}
	if got := notes("uninstall"); len(got) != 0 {
		t.Fatalf("uninstall notes = %q, want none", got)
	}
}
