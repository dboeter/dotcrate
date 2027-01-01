package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

const takenOver = "\n  Equal already (=): DotCrate manages it from then on, so an uninstall removes it too\n"

// A settings file has one key for all hooks of an event. It follows from the
// hooks that change, so their lines say it, and -v names it. When nothing about
// a hook explains what is the matter with the key, it has a line of its own.
func TestAHookKeyIsNamedWhenNoHookExplainsIt(t *testing.T) {
	type config struct {
		plan.Config
		home, installed string
	}
	hook := func(t *testing.T, c config, name, event string) {
		write(t, filepath.Join(c.RepoRoot, "hooks", name, "HOOK.md"), strings.Replace(claudeStop, "Stop:", event+":", 1))
		write(t, filepath.Join(c.RepoRoot, "hooks", name, "g.sh"), "exit 0\n")
	}
	selects := func(t *testing.T, c config, which string) {
		write(t, filepath.Join(c.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: "+which+"\n")
	}
	ownSettings := func(t *testing.T, c config, doc string) {
		write(t, filepath.Join(c.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n    settings: claude.json\n")
		write(t, filepath.Join(c.RepoRoot, "claude.json"), doc)
	}
	edit := func(t *testing.T, c config, name string) {
		for _, f := range []string{"HOOK.md", "g.sh"} {
			write(t, filepath.Join(c.installed, "hooks", name, f), "# mine\n")
		}
	}
	unregister := func(t *testing.T, c config, event string) {
		path := filepath.Join(c.installed, "settings.json")
		var doc map[string]map[string]any
		if err := json.Unmarshal([]byte(read(t, path)), &doc); err != nil {
			t.Fatal(err)
		}
		delete(doc["hooks"], event)
		out, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		write(t, path, string(out))
	}
	remove := func(t *testing.T, path string) {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		change func(t *testing.T, c config) // after an install of hook g
		want   map[string]string
	}{
		"a second hook of the same event": {
			func(t *testing.T, c config) { hook(t, c, "h", "Stop") },
			map[string]string{
				"status":            "! 1 component needs attention\n\n  + hooks/h   claude   missing\n\n→ dotcrate install\n",
				"install --dry-run": "1 component would change\n\n  + hooks/h   claude\n\n→ dotcrate install\n",
				"status -v": `! 1 component needs attention

  + hooks/h         claude   missing
      + ~/.claude/hooks/h/HOOK.md
      + ~/.claude/hooks/h/g.sh
  ~ settings.json   claude   hooks.Stop, out of date
      ~ ~/.claude/settings.json#/hooks/Stop

→ dotcrate install
`,
			},
		},
		"a new hook, and a file of the old one is gone": {
			func(t *testing.T, c config) {
				hook(t, c, "h", "Stop")
				remove(t, filepath.Join(c.installed, "hooks", "g", "g.sh"))
			},
			map[string]string{"status": "! 2 components need attention\n\n  ~ hooks/g   claude   g.sh missing\n  + hooks/h   claude   missing\n\n→ dotcrate install\n"},
		},
		"somebody removed the key, and another hook is new": {
			func(t *testing.T, c config) {
				unregister(t, c, "Stop")
				hook(t, c, "h", "SessionEnd")
			},
			map[string]string{
				"status":            "! 1 component and 1 setting need attention\n\n  + hooks/h         claude   missing\n  + settings.json   claude   hooks.Stop, missing\n\n→ dotcrate install\n",
				"install --dry-run": "1 component and 1 setting would change\n\n  + hooks/h         claude\n  + settings.json   claude   hooks.Stop\n\n→ dotcrate install\n",
			},
		},
		"somebody removed the key, and a borrowed hook waits": {
			func(t *testing.T, c config) {
				unregister(t, c, "Stop")
				vendored, _ := vendoredRepo(t)
				for _, f := range []string{"sources.yml", "dotcrate.lock"} {
					write(t, filepath.Join(c.RepoRoot, f), read(t, filepath.Join(vendored.RepoRoot, f)))
				}
				write(t, filepath.Join(c.RepoRoot, "upstream", "src-a", "hooks", "b", "HOOK.md"), claudeStop)
				write(t, filepath.Join(c.RepoRoot, "upstream", "src-a", "hooks", "b", "g.sh"), "exit 0\n")
			},
			map[string]string{"status": "! 1 component and 1 setting need attention\n\n  ! hooks/b         src-a    not approved yet\n  + settings.json   claude   hooks.Stop, missing\n\n→ dotcrate review\n"},
		},
		"the hook goes and stays, since every file is edited": {
			func(t *testing.T, c config) {
				hook(t, c, "k", "Stop")
				if _, err := do(c.Config, c.home, "install"); err != nil {
					t.Fatal(err)
				}
				edit(t, c, "g")
				selects(t, c, "[k]")
			},
			map[string]string{
				"status":            "! 1 component and 1 setting need attention\n\n  ! hooks/g         claude   no longer selected, stays because you edited it\n  ~ settings.json   claude   hooks.Stop, out of date\n\n→ dotcrate install\n",
				"install --dry-run": "1 setting would change\n\n  ! hooks/g         claude   stays, you edited it\n  ~ settings.json   claude   hooks.Stop\n\n→ dotcrate install\n",
			},
		},
		"an uninstall of a hook that stays": {
			func(t *testing.T, c config) { edit(t, c, "g") },
			map[string]string{"uninstall": "✓ Removed 1 setting from claude\n\n  ! hooks/g   claude   left there, you edited it\n\n→ dotcrate install   puts everything back\n"},
		},
		"the key is there already": {
			func(t *testing.T, c config) {
				settings := read(t, filepath.Join(c.installed, "settings.json"))
				if _, err := do(c.Config, c.home, "uninstall"); err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(c.installed, "settings.json"), settings)
			},
			map[string]string{
				"install --dry-run": "1 component would change\n\n  + hooks/g   claude\n\n→ dotcrate install\n",
			},
		},
		"only the files are there already": {
			func(t *testing.T, c config) {
				if _, err := do(c.Config, c.home, "uninstall"); err != nil {
					t.Fatal(err)
				}
				for _, f := range []string{"HOOK.md", "g.sh"} {
					write(t, filepath.Join(c.installed, "hooks", "g", f), read(t, filepath.Join(c.RepoRoot, "hooks", "g", f)))
				}
			},
			map[string]string{
				"install --dry-run": "1 setting would change\n\n  = hooks/g         claude\n  + settings.json   claude   hooks.Stop\n" + takenOver + "\n→ dotcrate install\n",
				"status":            "! 1 setting needs attention\n\n  + settings.json   claude   hooks.Stop, missing\n\n→ dotcrate install\n",
			},
		},
		"the hook moves to another event": {
			func(t *testing.T, c config) { hook(t, c, "g", "SessionEnd") },
			map[string]string{
				"status": "! 1 component needs attention\n\n  ~ hooks/g   claude   out of date\n\n→ dotcrate install\n",
				"install": `✓ Installed, 1 component changed

  ~ hooks/g   claude
`,
			},
		},
		"the settings file of the config registers one too": {
			func(t *testing.T, c config) {
				ownSettings(t, c, `{"model": "opus", "hooks": {"SessionStart": [{"command": "one"}]}}`)
				mustDo(t, c.Config, c.home, "install")
				ownSettings(t, c, `{"model": "opus", "hooks": {"SessionStart": [{"command": "two"}]}}`)
				hook(t, c, "h", "Stop")
			},
			map[string]string{
				"status":            "! 1 component and 1 setting need attention\n\n  + hooks/h         claude   missing\n  ~ settings.json   claude   hooks.SessionStart, out of date\n\n→ dotcrate install\n",
				"install --dry-run": "1 component and 1 setting would change\n\n  + hooks/h         claude\n  ~ settings.json   claude   hooks.SessionStart\n\n→ dotcrate install\n",
				"uninstall":         "✓ Removed 1 component and 2 settings from claude\n→ dotcrate install   puts everything back\n",
			},
		},
		"the settings file does not register it any more": {
			func(t *testing.T, c config) {
				ownSettings(t, c, `{"model": "opus", "hooks": {"SessionStart": [{"command": "one"}]}}`)
				mustDo(t, c.Config, c.home, "install")
				ownSettings(t, c, `{"model": "opus"}`)
				hook(t, c, "h", "Stop")
			},
			map[string]string{
				"install --dry-run": "1 component and 1 setting would change\n\n  + hooks/h         claude\n  - settings.json   claude   hooks.SessionStart\n\n→ dotcrate install\n",
			},
		},
		"the settings file does not register it any more, and the hook changes": {
			func(t *testing.T, c config) {
				ownSettings(t, c, `{"model": "opus", "hooks": {"SessionStart": [{"command": "one"}]}}`)
				mustDo(t, c.Config, c.home, "install")
				ownSettings(t, c, `{"model": "opus"}`)
				write(t, filepath.Join(c.RepoRoot, "hooks", "g", "HOOK.md"), strings.Replace(claudeStop, "description: ", "description: now ", 1))
			},
			map[string]string{
				"status":            "! 1 component and 1 setting need attention\n\n  ~ hooks/g         claude   out of date\n  - settings.json   claude   hooks.SessionStart, no longer selected\n\n→ dotcrate install\n",
				"install --dry-run": "1 component and 1 setting would change\n\n  ~ hooks/g         claude\n  - settings.json   claude   hooks.SessionStart\n\n→ dotcrate install\n",
				"install":           "✓ Installed, 1 component and 1 setting changed\n\n  ~ hooks/g         claude\n  - settings.json   claude   hooks.SessionStart\n",
			},
		},
	} {
		for args, want := range c.want {
			t.Run(name+"/"+args, func(t *testing.T) {
				cfg, home := minimalRepo(t)
				at := config{cfg, home, filepath.Join(home, ".claude")}
				hook(t, at, "g", "Stop")
				selects(t, at, "all")
				mustDo(t, cfg, home, "install")
				c.change(t, at)
				mustSay(t, args, outputOf(cfg, home, strings.Fields(args)...), want)
			})
		}
	}
	// with -v an install names every key that it wrote, next to the hooks
	cfg, home := minimalRepo(t)
	at := config{cfg, home, filepath.Join(home, ".claude")}
	hook(t, at, "g", "Stop")
	selects(t, at, "all")
	mustSay(t, "install -v", mustDo(t, cfg, home, "install", "-v"), `✓ Installed, 1 component changed

  + hooks/g           claude
      + ~/.claude/hooks/g/HOOK.md
      + ~/.claude/hooks/g/g.sh
  + settings.json     claude   hooks.Stop
      + ~/.claude/settings.json#/hooks/Stop
  + skill-index.txt            DotCrate's own list of your skills
      + ~/.dotcrate/skill-index.txt
`)
}

// A key follows from a hook only when the install writes what that registers, or
// when it writes neither of the two.
func TestAHookKeyFollowsFromAHook(t *testing.T) {
	for _, c := range []struct {
		hook, key fate
		follows   bool
	}{
		{fateMissing, fateMissing, true}, {fateMissing, fateOld, true}, {fateMissing, fateEqual, true},
		{fateOld, fateOld, true}, {fateEdited, fateDropped, true},
		{fateDropped, fateOld, true}, {fateDropped, fateDropped, true}, {fateDropped, fateGone, true},
		{fateEqual, fateEqual, true}, {fateGone, fateGone, true},
		{fateMissing, fateDropped, false}, // a new hook takes no key away
		{fateEqual, fateMissing, false}, {fateKept, fateOld, false}, {fateOther, fateDropped, false}, {fateGone, fateDropped, false}, {fateFine, fateOld, false},
	} {
		key := item{kind: kindSetting, name: "settings.json#/hooks/Stop", where: "claude", registers: true, fate: c.key}
		hook := item{kind: kindHook, where: "claude", fate: c.hook}
		if c.hook != fateMissing { // so its HOOK.md is installed
			hook.events = []string{"SessionEnd", "Stop"}
		}
		if got := key.followsOneOf([]item{{kind: kindSkill, where: "claude", fate: fateMissing}, hook}); got != c.follows {
			t.Errorf("%+v: follows = %v", c, got)
		}
		elsewhere := hook
		if elsewhere.where = "codex"; key.followsOneOf([]item{elsewhere}) {
			t.Errorf("%+v: follows from a hook of another runtime", c)
		}
		other := hook
		if other.events = []string{"SessionEnd"}; key.fate == fateDropped && key.followsOneOf([]item{other}) {
			t.Errorf("%+v: follows from a hook that never registered it", c)
		}
		if key.removed = true; key.followsOneOf([]item{hook}) {
			t.Errorf("%+v: somebody took it out, which is news", c)
		}
	}
}
