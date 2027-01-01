package adapters

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

const guardHook = `---
description: Refuses rm -rf outside the project.
requires: [hook-lib]
claude:
  PreToolUse:
    - matcher: Bash
      hooks:
        - type: command
          command: bash "{dir}/guard.sh"
          timeout: 10
---
`

const auditHook = `---
description: Logs every tool call.
requires: [hook-lib]
claude:
  PreToolUse:
    - hooks:
        - type: command
          command: bash "{dir}/../hook-lib/timer.sh" bash "{dir}/audit.sh"
  Stop:
    - hooks:
        - type: command
          command: bash "{dir}/audit.sh" stop
---
`

// hookFixture adds own hook components to an adapters fixture: guard
// (needs hook-lib), audit (uses hook-lib's timer), and hook-lib, a
// library.
func hookFixture(t *testing.T, installYML string) (plan.Config, string) {
	t.Helper()
	cfg, home := fixture(t, installYML)
	repo := cfg.RepoRoot
	write(t, filepath.Join(repo, "hooks", "guard", "HOOK.md"), guardHook)
	write(t, filepath.Join(repo, "hooks", "guard", "guard.sh"), "exit 0\n")
	write(t, filepath.Join(repo, "hooks", "audit", "HOOK.md"), auditHook)
	write(t, filepath.Join(repo, "hooks", "audit", "audit.sh"), "exit 0\n")
	write(t, filepath.Join(repo, "hooks", "hook-lib", "HOOK.md"), "---\ndescription: Shared shell functions.\n---\n")
	write(t, filepath.Join(repo, "hooks", "hook-lib", "lib.sh"), "true\n")
	write(t, filepath.Join(repo, "hooks", "hook-lib", "timer.sh"), "\"$@\"\n")
	return cfg, home
}

func TestHooksPlanFilesThenOneRegistration(t *testing.T) {
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n")
	want := []string{
		"render|claude|REPO/hooks/guard/HOOK.md|HOME/.claude/hooks/guard/HOOK.md|managed",
		"render|claude|REPO/hooks/guard/guard.sh|HOME/.claude/hooks/guard/guard.sh|managed",
		"render|claude|REPO/hooks/hook-lib/HOOK.md|HOME/.claude/hooks/hook-lib/HOOK.md|managed",
		"render|claude|REPO/hooks/hook-lib/lib.sh|HOME/.claude/hooks/hook-lib/lib.sh|managed",
		"render|claude|REPO/hooks/hook-lib/timer.sh|HOME/.claude/hooks/hook-lib/timer.sh|managed",
		"merge|claude|REPO|HOME/.claude/settings.json|json",
	}
	if got := normalized(t, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if last := records[len(records)-1]; last.Renderer != "claude-hooks" {
		t.Fatalf("registration renderer = %q", last.Renderer)
	}
}

func TestHooksRegistrationFollowsSettingsFragment(t *testing.T) {
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n    settings: settings/claude.json\n")
	got := normalized(t, cfg, home)
	if len(got) < 2 || !strings.HasPrefix(got[len(got)-2], "merge|claude|REPO/settings/claude.json") ||
		!strings.HasPrefix(got[len(got)-1], "merge|claude|REPO|") {
		t.Fatalf("merge records are not last, settings first:\n%s", strings.Join(got, "\n"))
	}
}

func renderHooks(t *testing.T, cfg plan.Config, home string) map[string]any {
	t.Helper()
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	reg := records[len(records)-1]
	first, err := core.Render(cfg, reg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := core.Render(cfg, reg)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("the hook renderer gave different bytes on two calls:\n%s\n%s", first, second)
	}
	var doc map[string]any
	if err := json.Unmarshal(first, &doc); err != nil {
		t.Fatalf("fragment %s: %v", first, err)
	}
	return doc
}

func TestHooksFragmentSortsByComponentAndReplacesDir(t *testing.T) {
	// the include list order is not the fragment order
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [hook-lib, guard, audit]\n")
	doc := renderHooks(t, cfg, home)
	root := filepath.ToSlash(filepath.Join(home, ".claude", "hooks"))
	want := map[string]any{"hooks": map[string]any{
		"PreToolUse": []any{
			map[string]any{"hooks": []any{map[string]any{"type": "command",
				"command": `bash "` + root + `/audit/../hook-lib/timer.sh" bash "` + root + `/audit/audit.sh"`}}},
			map[string]any{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command",
				"command": `bash "` + root + `/guard/guard.sh"`, "timeout": float64(10)}}},
		},
		"Stop": []any{
			map[string]any{"hooks": []any{map[string]any{"type": "command", "command": `bash "` + root + `/audit/audit.sh" stop`}}},
		},
	}}
	gotJSON, _ := json.Marshal(doc)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("fragment:\n%s\nwant:\n%s", gotJSON, wantJSON)
	}
}

func TestHooksOnlyLibrariesPlanNoRegistration(t *testing.T) {
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [hook-lib]\n")
	for _, line := range normalized(t, cfg, home) {
		if strings.HasPrefix(line, "merge|") {
			t.Fatalf("a library alone planned a registration: %s", line)
		}
	}
}

// matrix: block
func TestHooksRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		yml  string
		hook string // HOOK.md of hooks/extra, when set
		want string
		rt   string // runtime, claude when empty
		// dirCmd replaces guard's command, when set
		dirCmd string
	}{
		"no block for the runtime":       {yml: "hooks: [extra]", hook: "---\ndescription: d\ncodex:\n  Stop:\n    - hooks:\n        - type: command\n          command: echo\n---\n", want: "no claude: block"},
		"unknown key":                    {yml: "hooks: [extra]", hook: "---\ndescription: d\ncluade:\n  Stop: []\n---\n", want: `unknown key "cluade"`},
		"name key":                       {yml: "hooks: [extra]", hook: "---\nname: extra\ndescription: d\n---\n", want: "the directory is the name"},
		"unknown event":                  {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  PreTooluse:\n    - hooks:\n        - type: command\n          command: echo\n---\n", want: `unknown claude event "PreTooluse"`},
		"handler not planned":            {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: prompt\n          prompt: x\n---\n", want: "only type: command"},
		"handler without type":           {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - command: x\n---\n", want: `unknown claude handler type ""`},
		"unknown handler":                {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: shell\n          command: x\n---\n", want: `unknown claude handler type "shell"`},
		"command starts with dir":        {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: '\"{dir}/x.sh\"'\n---\n", want: "name its interpreter"},
		"command starts with quoted dir": {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: \" '{dir}/x.sh'\"\n---\n", want: "name its interpreter"},
		"command after a blank line":     {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: |\n\n            \"{dir}/x.sh\"\n---\n", want: "name its interpreter"},
		"empty block":                    {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude: {}\n---\n", want: "at least one event"},
		"empty event":                    {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop: []\n---\n", want: "non-empty list"},
		"path through a missing dir":     {yml: "hooks: [guard, hook-lib]\n", hook: "", want: "places no file", dirCmd: `bash "{dir}/empty/../guard.sh"`},
		"trailing slash":                 {yml: "hooks: [guard, hook-lib]\n", want: "plain name", dirCmd: `bash "{dir}/"`},
		"library without file":           {yml: "hooks: [guard, hook-lib]\n", want: "plain name", dirCmd: `bash "{dir}/../hook-lib/"`},
		"path not placed":                {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash {dir}/missing.sh\n---\n", want: "missing.sh"},
		"args path not placed":           {yml: "hooks: [extra]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash\n          args: ['{dir}/gone.sh']\n---\n", want: "gone.sh"},
		"library not required":           {yml: "hooks: [extra, hook-lib]", hook: "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash {dir}/../hook-lib/lib.sh\n---\n", want: "requires"},
		"library not selected":           {yml: "hooks: [guard]", want: `requires hook-lib`},
		"override":                       {yml: "hooks: [guard2, hook-lib]\noverrides:\n  own/guard: guard2", want: "cannot be renamed"},
		"unsupported runtime":            {yml: "hooks: all", want: "no destination for hooks", rt: "pi"},
	} {
		t.Run(name, func(t *testing.T) {
			rt := c.rt
			if rt == "" {
				rt = "claude"
			}
			yml := "runtimes:\n  " + rt + ":\n    " + c.yml + "\n"
			if before, overrides, ok := strings.Cut(c.yml, "\noverrides:"); ok {
				yml = "runtimes:\n  " + rt + ":\n    " + before + "\noverrides:" + overrides + "\n"
			}
			cfg, home := hookFixture(t, yml)
			if c.hook != "" {
				write(t, filepath.Join(cfg.RepoRoot, "hooks", "extra", "HOOK.md"), c.hook)
			}
			if c.dirCmd != "" {
				write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"),
					strings.Replace(guardHook, `bash "{dir}/guard.sh"`, "'"+c.dirCmd+"'", 1))
			}
			var err error
			if rt == "pi" {
				_, err = PiPlan(cfg, home)
			} else {
				_, err = ClaudePlan(cfg, home)
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// The registered command, run as the runtime runs it, starts the
// installed script with the payload on stdin and returns its exit code.
func TestInstalledHookCommandRunsTheInstalledScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the command through sh")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "guard.sh"),
		"grep -q 'rm -rf /' && { echo blocked >&2; exit 2; }\nexit 0\n")
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	command := settings.Hooks["PreToolUse"][0].Hooks[0].Command
	for payload, want := range map[string]int{
		`{"tool_input": {"command": "rm -rf /"}}`: 2,
		`{"tool_input": {"command": "ls"}}`:       0,
	} {
		cmd := exec.Command("sh", "-c", command)
		cmd.Stdin = strings.NewReader(payload)
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != want {
			t.Fatalf("payload %s: exit %d, want %d", payload, code, want)
		}
	}
}

func install(t *testing.T, cfg plan.Config, home, yml string) []string {
	t.Helper()
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), yml)
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	reports, err := core.ApplyInstall(cfg, home, records)
	if err != nil {
		t.Fatal(err)
	}
	return reports
}

func settingsDoc(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// matrix: leave
func TestHookLifecycle(t *testing.T) {
	both := "runtimes:\n  claude:\n    hooks: [guard, audit, hook-lib]\n"
	cfg, home := hookFixture(t, both)
	settings := filepath.Join(home, ".claude", "settings.json")
	write(t, settings, `{"model": "opus", "hooks": {"Notification": [{"hooks": [{"type": "command", "command": "mine"}]}]}}`)
	install(t, cfg, home, both)

	// reinstalling an unchanged config writes nothing
	before, _ := os.ReadFile(settings)
	fi, _ := os.Stat(settings)
	if reports := install(t, cfg, home, both); len(reports) != 0 {
		t.Fatalf("reinstall reported %v", reports)
	}
	after, _ := os.ReadFile(settings)
	fi2, _ := os.Stat(settings)
	if string(before) != string(after) || !fi.ModTime().Equal(fi2.ModTime()) {
		t.Fatal("reinstalling an unchanged config rewrote settings.json")
	}

	// dropping audit removes its files and its entries, and nothing else
	install(t, cfg, home, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n")
	if _, err := os.Stat(filepath.Join(home, ".claude", "hooks", "audit")); !os.IsNotExist(err) {
		t.Fatal("a dropped hook's files survived")
	}
	doc := settingsDoc(t, home)
	hooks := doc["hooks"].(map[string]any)
	if _, ok := hooks["Stop"]; ok {
		t.Fatal("an event only the dropped hook used survived")
	}
	if pre := hooks["PreToolUse"].([]any); len(pre) != 1 {
		t.Fatalf("PreToolUse = %v, want only guard's entry", pre)
	}
	if doc["model"] != "opus" || hooks["Notification"] == nil {
		t.Fatalf("keys dotcrate does not own changed: %v", doc)
	}

	// a hand-edited owned event is overwritten after a backup on install
	doc["hooks"].(map[string]any)["PreToolUse"] = []any{"edited"}
	data, _ := json.Marshal(doc)
	write(t, settings, string(data))
	reports := install(t, cfg, home, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n")
	if len(reports) != 1 || !strings.HasPrefix(reports[0], "OVERWROTE "+settings+"#/hooks/PreToolUse") {
		t.Fatalf("reports = %v", reports)
	}

	// and left in place, reported, and dropped from the state on uninstall
	doc = settingsDoc(t, home)
	doc["hooks"].(map[string]any)["PreToolUse"] = []any{"edited again"}
	data, _ = json.Marshal(doc)
	write(t, settings, string(data))
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	reports, err = core.ApplyUninstall(cfg, home, records)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || !strings.HasPrefix(reports[0], "DRIFTED "+settings+"#/hooks/PreToolUse left in place") {
		t.Fatalf("uninstall reports = %v", reports)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "hooks")); !os.IsNotExist(err) {
		t.Fatal("uninstall left hook files")
	}
	doc = settingsDoc(t, home)
	if doc["model"] != "opus" || doc["hooks"].(map[string]any)["Notification"] == nil {
		t.Fatalf("uninstall changed keys dotcrate does not own: %v", doc)
	}
	vs, err := core.Status(cfg, home, nil)
	if err != nil || len(vs) != 0 {
		t.Fatalf("status after uninstall = %v, %v; want nothing stated", vs, err)
	}
}

// Every hook file is placed before any write to the settings file: core
// applies records in plan order and every merge record of one file at
// the first of them, so the adapter emits every render record first.
func TestHookFilesComeBeforeEveryMergeRecord(t *testing.T) {
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    skills: all\n    hooks: all\n    settings: settings/claude.json\n")
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	seenMerge := false
	for _, r := range records {
		if r.Kind == plan.KindMerge {
			seenMerge = true
		} else if seenMerge {
			t.Fatalf("render record %s follows a merge record", r.Line())
		}
	}
	if !seenMerge {
		t.Fatal("no merge record planned")
	}
}

// The renderer finds the hooks directory from the settings destination;
// the planner from home. They must name the same directory.
func TestHookRendererAndPlannerAgreeOnDir(t *testing.T) {
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n")
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	var placed string
	for _, r := range records {
		if strings.HasSuffix(r.Destination, "guard.sh") {
			placed = filepath.ToSlash(r.Destination)
		}
	}
	data, err := core.Render(cfg, records[len(records)-1])
	if err != nil {
		t.Fatal(err)
	}
	if placed == "" || !strings.Contains(string(data), placed) {
		t.Fatalf("registration %s does not name the placed script %s", data, placed)
	}
}

// A {dir} path through a symlinked directory of the source names a file
// planning never places (it skips symlinks), so the plan refuses it.
func TestHookPathThroughASymlinkedDirIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [guard, hook-lib]\n")
	elsewhere := filepath.Join(t.TempDir(), "real")
	write(t, filepath.Join(elsewhere, "x.sh"), "exit 0\n")
	if err := os.Symlink(elsewhere, filepath.Join(cfg.RepoRoot, "hooks", "guard", "lnk")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"),
		strings.Replace(guardHook, `bash "{dir}/guard.sh"`, `bash "{dir}/lnk/x.sh"`, 1))
	if _, err := ClaudePlan(cfg, home); err == nil || !strings.Contains(err.Error(), "places no file") {
		t.Fatalf("err = %v", err)
	}
}

// Before a fetch (plan.Config.Before), a hook can require one that the source
// has. That is no error when the runtime selects it, nor is a file of it that is
// not there.
func TestAHookCanWaitForTheOneThatItRequires(t *testing.T) {
	for hooks, want := range map[string]string{
		"all":                                  "",
		"[audit, hook-lib]":                    "",
		"[audit]":                              "requires hook-lib, which is not selected",
		"{all: true, exclude: [hook-lib]}":     "requires hook-lib, which is not selected",
		"{all: true, exclude: [guard, other]}": "",
	} {
		cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: "+hooks+"\n")
		lib := filepath.Join(cfg.RepoRoot, "hooks", "hook-lib")
		if err := os.Rename(lib, filepath.Join(t.TempDir(), "hook-lib")); err != nil {
			t.Fatal(err)
		}
		known, err := cfg.Before([]string{"away"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = ClaudePlan(known, home)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("hooks: %s: %v, want %q", hooks, err, want)
		}
		if _, err := ClaudePlan(cfg, home); err == nil {
			t.Errorf("hooks: %s: with nothing to fetch, the hook that is not there is no error", hooks)
		}
	}
	// one that is here and that nothing selects is an error now
	cfg, home := hookFixture(t, "runtimes:\n  claude:\n    hooks: [audit]\n")
	known, err := cfg.Before([]string{"away"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ClaudePlan(known, home); err == nil || !strings.Contains(err.Error(), "requires hook-lib") {
		t.Errorf("a hook that is here and not selected: %v", err)
	}
}

// A type that a runtime cannot have is an error, also when all that is named of
// it is still to come.
func TestATypeWithoutAPlaceIsKnownBeforeAFetch(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  pi:\n    agents: [later]\n")
	known, err := cfg.Before([]string{"away"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PiPlan(known, home); err == nil || !strings.Contains(err.Error(), "no destination for agent definitions") {
		t.Errorf("err = %v", err)
	}
}
