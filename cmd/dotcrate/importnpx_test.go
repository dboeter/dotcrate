package main

import (
	"encoding/json"
	"os"
	"path/filepath"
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
		if cmd, ok := strings.CutPrefix(strings.TrimSpace(l), "→ "); ok {
			cmd, _, _ = strings.Cut(cmd, "   ") // and then why
			cmds = append(cmds, cmd)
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
	mustSay(t, "the listing", mustDo(t, cfg, home, "import"), `1 component to import

    skills/mine   claude, common   npx skills installed it

  3 skills of npx skills, add them from the source to keep getting updates
  → dotcrate add https://github.com/acme/skills.git --pick skills/form,skills/tidy
  → dotcrate add https://github.com/acme/whole.git --ref v2 --pick .

→ dotcrate import skills/mine   preview one
`)
	mustSay(t, "the listing -v", mustDo(t, cfg, home, "import", "-v"), `1 component to import

    skills/mine   claude, common   npx skills installed it
      ~/.claude/skills/mine   a link to the copy of common
      ~/.agents/skills/mine
      npx skills installed it from /home/me/mine

  3 skills of npx skills, add them from the source to keep getting updates
  → dotcrate add https://github.com/acme/skills.git --pick skills/form,skills/tidy
    skills/form
      ~/.claude/skills/form   a link to the copy of common
      ~/.agents/skills/form
    skills/tidy
      ~/.claude/skills/tidy   a link to the copy of common
      ~/.agents/skills/tidy
  → dotcrate add https://github.com/acme/whole.git --ref v2 --pick .
    skills/all
      ~/.claude/skills/all   a link to the copy of common
      ~/.agents/skills/all
  Then run dotcrate import again, it says how to take them out of npx skills
  Does a repository no longer have one? Leave it out, and import your copy: dotcrate import skills/<name>

→ dotcrate import skills/mine   preview one
`)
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
	if got := commandLines(out); !slices.Equal(got, []string{"dotcrate add https://github.com/acme/skills.git --pick skills/good", "dotcrate import skills/path-comma"}) {
		t.Errorf("commands = %q", got)
	}
	out += mustDo(t, cfg, home, "import", "-v")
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
	mustSay(t, "the listing", out, `✓ Nothing to import

  2 links in the way of dotcrate install, remove them with the tool that made them
  ✗ ~/.claude/skills/form   claude   leads to ../../.agents/skills/form
  ✗ ~/.claude/skills/tidy   claude   leads to ../../.agents/skills/tidy

  1 skill of npx skills, add it from the source to keep getting updates
  → dotcrate add https://github.com/acme/skills.git --pick skills/later

  2 skills of your config are managed by npx skills too, and one of the two must stop
  ! npx skills takes them away from every runtime, also from those that DotCrate does not know, such as Cursor
  → npx skills remove -g tidy
  ! The copy of form is not what your config has, most often an older version. Save your own changes to it first.
  → npx skills remove -g form
  → dotcrate install   puts them back, after that

  Left out, -v lists them
    2 that your config has already
`)
	mustHave(t, "the listing -v", mustDo(t, cfg, home, "import", "-v"), "notes.md") // how the copy of form differs
}

// A copy in ~/.agents/skills can be imported as the user's own. The preview
// says that this gives up the source, names the command that keeps it, and
// how to hand the skill over. It names no install into ~/.agents/skills.
func TestImportFromTheCommonDirectory(t *testing.T) {
	cfg, home := npxHome(t, map[string]npxSkill{"tidy": github("acme/skills", "skills/tidy/SKILL.md")})
	common := filepath.Join(home, ".agents", "skills", "tidy")
	for _, args := range []string{"skills/tidy", "skills/tidy --from common"} {
		// it names no command that can delete a copy: only the listing compares
		// every copy first
		mustSay(t, args, previewOf(t, cfg, home, args), `✗ skills/tidy would block every install, fix it first

  ✗ ~/.claude/skills/tidy   a link to ../../.agents/skills/tidy, DotCrate needs a real directory

  import    would copy 1 file to ~/config/skills/tidy
  install   would then put it in codex

  ! npx skills installed it. An import makes it your own, without updates. To keep those, run instead
    → dotcrate add https://github.com/acme/skills.git --pick skills/tidy

  To import it anyway, add --apply ID
`)
	}
	out, _ := importOutput(t, cfg, home, "skills/tidy")
	m := anyway.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("the preview does not say how to import it anyway:\n%s", out)
	}
	if out, err := importOutput(t, cfg, home, "skills/tidy "+m[1]); err != nil {
		t.Fatalf("import = %v\n%s", err, out)
	}
	if got := read(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md")); got != skillText("tidy") {
		t.Errorf("the config got %q", got)
	}
	mustSay(t, "the preview of a skill that the config has", previewOf(t, cfg, home, "skills/tidy"), `✓ Your config has skills/tidy already, with equal files

  install   cannot run yet: dotcrate install --dry-run says why
            then puts it in codex

  ! npx skills manages it too, dotcrate import says how to take it out there
`)
	if !exists(filepath.Join(common, "SKILL.md")) {
		t.Error("the import changed the common directory")
	}
	if out, err := importOutput(t, cfg, home, "agents/tidy --from common"); err == nil || !strings.Contains(out, "common holds only skills") {
		t.Errorf("agents/tidy --from common: %v\n%s", err, out)
	}
}

// Install refuses to write through a link, so running it again is not the
// next step. The listing is: it says whose the link is and what to do.
func TestNextStepAfterALinkInTheWay(t *testing.T) {
	cfg, home := npxHome(t, map[string]npxSkill{"tidy": github("acme/skills", "skills/tidy/SKILL.md")})
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	for _, verb := range []string{"review", "status"} {
		if out := mustDo(t, cfg, home, verb); !strings.HasSuffix(out, "→ dotcrate import   says whose the links are\n") {
			t.Errorf("%s says\n%s", verb, out)
		}
	}
	for _, args := range [][]string{{"install"}, {"install", "--dry-run"}} {
		if out, err := do(cfg, home, args...); err == nil || !strings.HasSuffix(out, "→ dotcrate import   says whose the links are\n") {
			t.Errorf("%v says\n%s", args, out)
		}
	}
	// what npx skills remove does
	for _, p := range []string{filepath.Join(home, ".claude", "skills", "tidy"), filepath.Join(home, ".agents")} {
		if err := os.Rename(p, p+".gone"); err != nil {
			t.Fatal(err)
		}
	}
	if out := mustDo(t, cfg, home, "review"); !strings.HasSuffix(out, "→ dotcrate install\n") {
		t.Errorf("without the link, review says\n%s", out)
	}
}

// The listing says one thing once: several places can lie behind one link.
func TestImportNamesALinkOnce(t *testing.T) {
	cfg, home := npxHome(t, nil)
	if err := os.Rename(filepath.Join(home, ".claude"), filepath.Join(home, "theirs")); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(home, "theirs"), filepath.Join(home, ".claude"))
	mustSay(t, "the listing", mustDo(t, cfg, home, "import"), `✓ Nothing to import

  ! ~/.claude   claude   not read, since it is a link to ~/theirs
`)
	if out := mustDo(t, cfg, home, "import", "-v"); strings.Count(filepath.ToSlash(out), "~/.claude ") != 1 {
		t.Errorf("the link is not named once:\n%s", out)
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
	mustHave(t, "the listing", out, "\n  ! It can also delete from ~/.config, where DotCrate did not look. Save what you changed there first.\n  → npx skills remove -g tidy\n")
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
		mustHave(t, "the listing", out, "\n  ! Not yet: dotcrate install must be able to put them back, and cannot run now\n    an error in the config stops the install\n  Then run dotcrate import again, it names the command\n")
		if !strings.HasSuffix(out, "\n→ dotcrate check   says what stops the install\n") {
			t.Errorf("the listing does not end with what is next:\n%s", out)
		}
		if strings.Contains(out, "npx skills remove") {
			t.Errorf("the listing names the command:\n%s", out)
		}
	})
	t.Run("selected for no runtime", func(t *testing.T) {
		cfg, home := setup(t)
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [tidy]\n")
		out, err := importOutput(t, cfg, home, "")
		if err != nil {
			t.Fatal(err)
		}
		mustHave(t, "the listing", out, "\n  ! No runtime selects form, so dotcrate install would not put it back. Name it in install.yml first.\n")
		if got := commandLines(out); !slices.Equal(got, []string{"npx skills remove -g tidy", "dotcrate install"}) {
			t.Errorf("commands = %q\n%s", got, out)
		}
	})
}

// What an import means holds for every skill, also for one that has no
// repository to go back to.
func TestImportPreviewSaysThatTheSkillBecomesYourOwn(t *testing.T) {
	const own = "  It is your own then: DotCrate asks for no review of it and never updates it\n"
	cfg, home := npxHome(t, map[string]npxSkill{"mine": {SourceType: "local", SourceURL: "/home/me/mine"}})
	write(t, filepath.Join(home, ".claude", "skills", "unlisted", "SKILL.md"), skillText("unlisted"))
	write(t, filepath.Join(home, ".claude", "skills", "there", "SKILL.md"), skillText("there"))
	write(t, filepath.Join(cfg.RepoRoot, "skills", "there", "SKILL.md"), skillText("there"))
	for name, says := range map[string]bool{"mine": true, "unlisted": true, "there": false} {
		out := previewOf(t, cfg, home, "skills/"+name+" -v")
		if strings.Contains(out, own) != says || strings.Contains(out, "dotcrate add") {
			t.Errorf("%s: says %q must be %v, without a source to keep:\n%s", name, own, says, out)
		}
	}
}
