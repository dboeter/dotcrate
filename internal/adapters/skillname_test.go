package adapters

import (
	"path/filepath"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func TestSkillNameRendersInstalledName(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"lf", "---\nname: tdd\ndescription: \"x: y\"\n---\n\nname: tdd\n",
			"---\nname: pstack-tdd\ndescription: \"x: y\"\n---\n\nname: tdd\n"},
		{"crlf", "---\r\nname: \"tdd\"\r\ndescription: x\r\n---\r\n",
			"---\r\nname: pstack-tdd\r\ndescription: x\r\n---\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "tdd", "SKILL.md")
			write(t, src, tc.in)
			got, err := renderSkillName(plan.Config{}, src, filepath.Join(t.TempDir(), "pstack-tdd", "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSkillNameRejectsMissingName(t *testing.T) {
	src := filepath.Join(t.TempDir(), "SKILL.md")
	write(t, src, "---\ndescription: x\n---\nname: body\n")
	if _, err := renderSkillName(plan.Config{}, src, "/h/pstack-tdd/SKILL.md"); err == nil {
		t.Fatal("expected error for frontmatter without name")
	}
}

func TestRenamedSkillMDUsesSkillNameRenderer(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: all\n"+overrides)
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		filepath.Join(home, ".claude", "skills", "pdf-tools", "SKILL.md"):  "skill-name",
		filepath.Join(home, ".claude", "skills", "pdf", "SKILL.md"):        "identity",
		filepath.Join(home, ".claude", "skills", "pdf", "scripts", "x.py"): "identity",
		filepath.Join(home, ".claude", "skills", "my-deploy", "SKILL.md"):  "identity",
	}
	for _, r := range records {
		if r.Renderer != want[r.Destination] {
			t.Errorf("%s: renderer %q, want %q", r.Destination, r.Renderer, want[r.Destination])
		}
	}
}
