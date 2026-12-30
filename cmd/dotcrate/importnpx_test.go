package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func skillText(name string) string {
	return "---\nname: " + name + "\ndescription: Something about " + name + ".\n---\n"
}

// npxSkill is one entry of the list that npx skills keeps.
type npxSkill struct {
	SourceType string `json:"sourceType"`
	SourceURL  string `json:"sourceUrl"`
	Ref        string `json:"ref,omitempty"`
	SkillPath  string `json:"skillPath,omitempty"`
}

func github(repo, path string) npxSkill {
	return npxSkill{SourceType: "github", SourceURL: "https://github.com/" + repo + ".git", SkillPath: path}
}

// npxHome is a home where npx skills installed the skills of list: a copy
// of each in ~/.agents/skills, and a link to it for Claude Code. The config
// is empty and selects every skill for Claude Code and Codex.
func npxHome(t *testing.T, list map[string]npxSkill) (cfg plan.Config, home string) {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	home = t.TempDir()
	cfg = plan.Config{RepoRoot: filepath.Join(home, "config")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: all\n")
	if err := os.MkdirAll(filepath.Join(home, ".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name := range list {
		write(t, filepath.Join(home, ".agents", "skills", name, "SKILL.md"), skillText(name))
		link(t, filepath.Join("..", "..", ".agents", "skills", name), filepath.Join(home, ".claude", "skills", name))
	}
	data, err := json.Marshal(map[string]any{"version": 3, "skills": list, "dismissed": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".agents", ".skill-lock.json"), string(data))
	return cfg, home
}

func link(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

// commandLines are the lines of out that a user pastes into a shell.
func commandLines(out string) []string {
	var cmds []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "  dotcrate ") || strings.HasPrefix(l, "  npx ") {
			cmds = append(cmds, strings.TrimSpace(l))
		}
	}
	return cmds
}

// The listing says where npx skills got each skill, and gives one command
// per source that adds them from there.
func TestImportNamesTheSourceThatNpxSkillsKnows(t *testing.T) {
	whole := github("acme/whole", "SKILL.md")
	whole.Ref = "v2"
	cfg, home := npxHome(t, map[string]npxSkill{
		"tidy": github("acme/skills", "skills/tidy/SKILL.md"),
		"form": github("acme/skills", "skills/form/SKILL.md"),
		"all":  whole,
		"mine": {SourceType: "local", SourceURL: "/home/me/mine"},
	})
	out, err := importOutput(t, cfg, home, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"skills/tidy\n  claude      content 1       " + filepath.Join(home, ".claude", "skills", "tidy") + "\n    a link to the copy of common\n",
		"  common      content 1       " + filepath.Join(home, ".agents", "skills", "tidy") + "\n",
		"  installed by npx skills from https://github.com/acme/skills.git\n",
		"  installed by npx skills from /home/me/mine\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
	}
	want := []string{
		"dotcrate add https://github.com/acme/skills.git --pick skills/form,skills/tidy",
		"dotcrate add https://github.com/acme/whole.git --ref v2 --pick .",
	}
	if got := commandLines(out); !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

// The list of npx skills holds text of other people's repositories, and a
// user pastes the commands of the listing into a shell. Text that a shell
// would read as more than one plain word never gets into one, and an
// address with a password is not printed at all.
// matrix: proceed
func TestImportPrintsNoCommandWithUnsafeText(t *testing.T) {
	at := func(url string) npxSkill {
		return npxSkill{SourceType: "git", SourceURL: url, SkillPath: "skills/x/SKILL.md"}
	}
	path := func(p string) npxSkill { return github("acme/skills", p) }
	ref := path("skills/ref/SKILL.md")
	ref.Ref = "main;touch pwned"
	cfg, home := npxHome(t, map[string]npxSkill{
		"url-command":  at("https://github.com/acme/$(touch pwned)"),
		"url-quote":    at("https://github.com/acme/x';touch pwned;'"),
		"url-line":     at("https://github.com/acme/x\ntouch pwned"),
		"url-option":   at("--upload-pack=pwned"),
		"url-ext":      at("ext::sh -c pwned"),
		"url-password": at("https://me:pwned@github.com/acme/x.git"),
		"url-token":    at("https://github.com/acme/x.git?token=pwned"),
		"path-command": path("skills/`touch pwned`/SKILL.md"),
		"path-comma":   path("skills/a,pwned/SKILL.md"),
		"path-up":      path("../pwned/SKILL.md"),
		"path-option":  path("--pwned/SKILL.md"),
		"path-other":   path("skills/pwned/README.md"),
		"ref":          ref,
		"good":         path("skills/good/SKILL.md"),
	})
	out, err := importOutput(t, cfg, home, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := commandLines(out); !slices.Equal(got, []string{"dotcrate add https://github.com/acme/skills.git --pick skills/good"}) {
		t.Errorf("commands = %q", got)
	}
	if strings.Contains(out, "me:pwned") || strings.Contains(out, "token=pwned") {
		t.Errorf("the listing prints a password:\n%s", out)
	}
}

// A skill that the config has too must leave npx skills before the next
// install. The command for it comes only then, and a copy that holds
// something the config does not is named apart, since the command can delete it.
func TestImportNamesWhatToTakeOutOfNpxSkills(t *testing.T) {
	cfg, home := npxHome(t, map[string]npxSkill{
		"tidy":  github("acme/skills", "skills/tidy/SKILL.md"),
		"form":  github("acme/skills", "skills/form/SKILL.md"),
		"later": github("acme/skills", "skills/later/SKILL.md"),
	})
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "more.md"), "only in the config\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "form", "SKILL.md"), skillText("form"))
	write(t, filepath.Join(home, ".agents", "skills", "form", "notes.md"), "my own notes\n")
	out, err := importOutput(t, cfg, home, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"dotcrate add https://github.com/acme/skills.git --pick skills/later",
		"npx skills remove -g tidy",
		"npx skills remove -g form",
	}
	if got := commandLines(out); !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q\n%s", got, want, out)
	}
	if !strings.Contains(out, "notes.md") {
		t.Errorf("the listing does not say how the copy of form differs:\n%s", out)
	}
	if want := "\nnpx skills takes them away from every runtime, also from those that DotCrate does not install into, such as Cursor.\n"; !strings.Contains(out, want) {
		t.Errorf("the listing lacks %q:\n%s", want, out)
	}
	if n := strings.Count(out, "\n    in the way of dotcrate install: "); n != 2 {
		t.Errorf("%d links are named as in the way, want those of tidy and form:\n%s", n, out)
	}
}

// A copy in ~/.agents/skills can be imported as the user's own. The preview
// says that this gives up the source, names the command that keeps it, and
// how to hand the skill over. It names no install into ~/.agents/skills.
func TestImportFromTheCommonDirectory(t *testing.T) {
	cfg, home := npxHome(t, map[string]npxSkill{"tidy": github("acme/skills", "skills/tidy/SKILL.md")})
	common := filepath.Join(home, ".agents", "skills", "tidy")
	for _, args := range []string{"skills/tidy", "skills/tidy --from common"} {
		out, err := importOutput(t, cfg, home, args)
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		for _, want := range []string{
			"PREVIEW: import skills/tidy from common. Nothing has been written.\n",
			"  read from: " + common + "\n",
			"installed by npx skills from https://github.com/acme/skills.git",
			"  This import makes it your own: DotCrate asks for no review of it and never updates it.\n",
			"To keep its source, run this instead: dotcrate add https://github.com/acme/skills.git --pick skills/tidy",
			"npx skills manages it too. After the import, run dotcrate import again: it says how to take it out there.\n",
			filepath.Join(home, ".claude", "skills", "tidy") + ": HANDOVER NEEDED",
			"--from common --apply ",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: the preview lacks %q:\n%s", args, want, out)
			}
		}
		if strings.Contains(out, "npx skills remove") { // only the listing compares every copy first
			t.Errorf("%s: the preview names a command that can delete a copy:\n%s", args, out)
		}
		if regexp.MustCompile(`(?m)^  common `).MatchString(out) {
			t.Errorf("%s: the preview lists the common directory as a place of the install:\n%s", args, out)
		}
	}
	out, _ := importOutput(t, cfg, home, "skills/tidy")
	m := applyLine.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("the preview does not end in the command that applies it:\n%s", out)
	}
	if out, err := importOutput(t, cfg, home, strings.TrimPrefix(m[1], "import ")); err != nil {
		t.Fatalf("import = %v\n%s", err, out)
	}
	if got := read(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md")); got != skillText("tidy") {
		t.Errorf("the config got %q", got)
	}
	out, err := importOutput(t, cfg, home, "skills/tidy")
	if err != nil || !strings.Contains(out, "npx skills manages it too. dotcrate import says how to take it out there.\n") || strings.Contains(out, "npx skills remove") {
		t.Errorf("the preview of a skill that the config has: %v\n%s", err, out)
	}
	if !exists(filepath.Join(common, "SKILL.md")) {
		t.Error("the import changed the common directory")
	}
	if _, err := importOutput(t, cfg, home, "agents/tidy --from common"); err == nil || !strings.Contains(err.Error(), "common holds only skills") {
		t.Errorf("agents/tidy --from common: %v", err)
	}
}

// Install refuses to write through a link, so running it again is not the
// next step. The listing is: it says whose the link is and what to do.
func TestNextStepAfterALinkInTheWay(t *testing.T) {
	cfg, home := npxHome(t, map[string]npxSkill{"tidy": github("acme/skills", "skills/tidy/SKILL.md")})
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	for _, verb := range []string{"review", "install", "status"} {
		if got := nextLine(verb, "", cfg.RepoRoot, home); !strings.HasPrefix(got, "next: dotcrate import (") || !strings.Contains(got, "1 link in the way") {
			t.Errorf("after %s: %q", verb, got)
		}
	}
	// what npx skills remove does
	for _, p := range []string{filepath.Join(home, ".claude", "skills", "tidy"), filepath.Join(home, ".agents")} {
		if err := os.Rename(p, p+".gone"); err != nil {
			t.Fatal(err)
		}
	}
	if got := nextLine("review", "", cfg.RepoRoot, home); !strings.HasPrefix(got, "next: dotcrate install (") {
		t.Errorf("without the link: %q", got)
	}
}

// The listing says one thing once: several places can lie behind one link.
func TestImportNamesALinkOnce(t *testing.T) {
	cfg, home := npxHome(t, nil)
	if err := os.Rename(filepath.Join(home, ".claude"), filepath.Join(home, "theirs")); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(home, "theirs"), filepath.Join(home, ".claude"))
	out, err := importOutput(t, cfg, home, "")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "  claude      "+filepath.Join(home, ".claude")+": a link to "); n != 1 {
		t.Errorf("the link is named %d times:\n%s", n, out)
	}
}

// npx skills also deletes a copy that DotCrate did not read, so the listing
// names each such directory before the command.
func TestImportNamesTheDirectoriesItDidNotRead(t *testing.T) {
	cfg, home := npxHome(t, map[string]npxSkill{"tidy": github("acme/skills", "skills/tidy/SKILL.md")})
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	link(t, t.TempDir(), filepath.Join(home, ".config")) // where OpenCode's skills are
	out, err := importOutput(t, cfg, home, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := "\nDotCrate did not read " + filepath.Join(home, ".config") + ". If you changed a copy there yourself, save it first, because npx skills can delete it too.\n  npx skills remove -g tidy\n"; !strings.Contains(out, want) {
		t.Errorf("the listing lacks %q:\n%s", want, out)
	}
}

// npx skills takes a skill away before install puts it back. So the listing
// names the command only for a skill that install then really puts back.
func TestImportHoldsTheRemoveCommandBack(t *testing.T) {
	list := map[string]npxSkill{"tidy": github("acme/skills", "skills/tidy/SKILL.md"), "form": github("acme/skills", "skills/form/SKILL.md")}
	setup := func(t *testing.T) (plan.Config, string) {
		cfg, home := npxHome(t, list)
		for name := range list {
			write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
		}
		return cfg, home
	}
	t.Run("install cannot run", func(t *testing.T) {
		cfg, home := setup(t)
		write(t, filepath.Join(cfg.RepoRoot, "skills", "broken", "SKILL.md"), "no frontmatter\n")
		out, err := importOutput(t, cfg, home, "")
		if err != nil {
			t.Fatal(err)
		}
		if want := "\nDo not take them out of npx skills yet, because dotcrate install cannot run:\n  1 check error blocks install: dotcrate check\nSolve that first. Then run dotcrate import again: it names the command.\n"; !strings.Contains(out, want) || strings.Contains(out, "npx skills remove") {
			t.Errorf("the listing lacks %q, or names the command:\n%s", want, out)
		}
	})
	t.Run("selected for no runtime", func(t *testing.T) {
		cfg, home := setup(t)
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [tidy]\n")
		out, err := importOutput(t, cfg, home, "")
		if err != nil {
			t.Fatal(err)
		}
		if want := "\ninstall.yml selects form for no runtime, so dotcrate install would not put it back. Name it in a runtime's skills list first.\n"; !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
		if got := commandLines(out); !slices.Equal(got, []string{"npx skills remove -g tidy"}) {
			t.Errorf("commands = %q\n%s", got, out)
		}
	})
}

// What an import means holds for every skill, also for one that has no
// repository to go back to.
func TestImportPreviewSaysThatTheSkillBecomesYourOwn(t *testing.T) {
	const own = "  This import makes it your own: DotCrate asks for no review of it and never updates it.\n"
	cfg, home := npxHome(t, map[string]npxSkill{"mine": {SourceType: "local", SourceURL: "/home/me/mine"}})
	write(t, filepath.Join(home, ".claude", "skills", "unlisted", "SKILL.md"), skillText("unlisted"))
	write(t, filepath.Join(home, ".claude", "skills", "there", "SKILL.md"), skillText("there"))
	write(t, filepath.Join(cfg.RepoRoot, "skills", "there", "SKILL.md"), skillText("there"))
	for name, says := range map[string]bool{"mine": true, "unlisted": true, "there": false} {
		out, err := importOutput(t, cfg, home, "skills/"+name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, own) != says || strings.Contains(out, "To keep its source") {
			t.Errorf("%s: says %q must be %v, without a source to keep:\n%s", name, own, says, out)
		}
	}
}
