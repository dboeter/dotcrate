package app

import (
	"path/filepath"
	"strings"
	"testing"
)

// The facade's diff of the settings file shows the hook registration a
// renderer builds (ADR 0009), with {dir} replaced, before any install.
func TestDiffShowsARenderedHookRegistration(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}\n")
	write(t, filepath.Join(repo, "hooks", "guard", "HOOK.md"),
		"---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n")
	write(t, filepath.Join(repo, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	s := load(t, repo, home)
	if e := s.PlanError(); e != "" {
		t.Fatal(e)
	}
	d, err := s.Diff(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.ToSlash(filepath.Join(home, ".claude", "hooks", "guard", "g.sh"))
	if u := d.Unified(3); !strings.Contains(u, script) || !strings.Contains(u, `"Stop"`) {
		t.Fatalf("diff lacks the registration:\n%s", u)
	}
}

func TestHookComponentViewPreviewsHookMD(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "hooks", "lib", "HOOK.md"), "---\ndescription: Shared shell functions.\n---\n")
	s := load(t, repo, home)
	v := component(t, s, Hooks, "lib")
	if filepath.Base(v.Preview) != "HOOK.md" || v.Runtimes["pi"] != Unsupported {
		t.Fatalf("view = %+v", v)
	}
}

// A changed hook registration changes the plan digest even while the
// settings file reads the same verdict: the digest hashes the fragment
// the renderer builds, not the HOOK.md path.
func TestPlanDigestFollowsARenderedHookRegistration(t *testing.T) {
	repo, home := fixture(t)
	hook := func(event string) {
		write(t, filepath.Join(repo, "hooks", "guard", "HOOK.md"),
			"---\ndescription: d\nclaude:\n  "+event+":\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n")
	}
	hook("Stop")
	write(t, filepath.Join(repo, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	s := load(t, repo, home)
	before := s.PlanDigest()
	hook("SessionStart")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if s.PlanDigest() == before || s.PlanDigest() == "" {
		t.Fatalf("digest %q did not follow the registration change", s.PlanDigest())
	}
}
