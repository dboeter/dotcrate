package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
)

func runInit(t *testing.T, repo, home string) error {
	t.Helper()
	_, err := do(plan.Config{RepoRoot: repo}, home, "init")
	return err
}

func installedRuntimes(t *testing.T, repo string) []string {
	t.Helper()
	in, err := manifest.LoadInstall(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range adapters.Runtimes() {
		got, ok := in.Runtimes[rt.Name]
		if !ok {
			continue
		}
		if !got.Skills.All {
			t.Fatalf("scaffolded runtime %q does not select all skills", rt.Name)
		}
		// dotcrate init scaffolds only the types a runtime supports (planning.md, Manifests)
		if want := rt.Supports(components.Agent); got.Agents.All != want || got.Agents.Selected() != want {
			t.Fatalf("scaffolded runtime %q selects agent definitions: %+v, want all=%v", rt.Name, got.Agents, want)
		}
	}
	return slices.Sorted(maps.Keys(in.Runtimes))
}

func TestInitThenUpInstallsNothing(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "myconfig")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}\n")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // the config is plain files: no git
	if err := runInit(t, repo, home); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Fatalf("init wrote more than skills/, agents/, hooks/ and the two manifests: %v", entries)
	}
	for _, f := range []string{"sources.yml", "install.yml", "skills", "agents/.gitkeep", "skills/.gitkeep", "hooks/.gitkeep"} {
		if !exists(filepath.Join(repo, f)) {
			t.Fatalf("init did not create %s", f)
		}
	}
	cfg := plan.Config{RepoRoot: repo}
	const nothing = `Nothing to install yet, your config has no components

→ dotcrate import          copy in what your runtimes already have
→ dotcrate add <git-url>   borrow from a repository
`
	for _, args := range [][]string{{"status"}, {"install", "--dry-run"}, {"install"}, {"install"}, {"install", "--dry-run"}} {
		mustSay(t, strings.Join(args, " "), mustDo(t, cfg, home, args...), nothing)
	}
	if entries, err = os.ReadDir(repo); err != nil || len(entries) != 5 {
		t.Fatalf("install wrote into the config dir: %v %v", entries, err)
	}
	if entries, err = os.ReadDir(home); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{".claude", ".dotcrate", "myconfig"}) {
		t.Fatalf("up on an empty config wrote into HOME: %v", names)
	}
	for _, dir := range []string{"skills", "agents"} {
		if exists(filepath.Join(home, ".claude", dir)) {
			t.Fatalf("up on an empty config created ~/.claude/%s", dir)
		}
	}
	mustSay(t, "status", mustDo(t, cfg, home, "status", "--strict"), nothing)
	mustSay(t, "check", mustDo(t, cfg, home, "check"), "✓ No problems found\n")
	mustSay(t, "uninstall", mustDo(t, cfg, home, "uninstall"), "✓ Nothing to remove, DotCrate has nothing installed\n")
	mustSay(t, "import", mustDo(t, cfg, home, "import"), "✓ Nothing to import\n→ dotcrate add <git-url>   borrow from a repository\n")
}

// With a component in the config, another one does not help.
func TestAConfigThatSelectsNothingSaysSo(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {}\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "one", "SKILL.md"), skillText("one"))
	all := [][]string{{"status"}, {"status", "--runtimes"}, {"install", "--dry-run"}, {"install"}, {"install"}, {"status"}}
	for _, args := range all {
		mustSay(t, strings.Join(args, " "), mustDo(t, cfg, home, args...), "Nothing to install yet\n\n  ! No runtime selects skills/one yet, name it in install.yml\n")
	}
	for _, name := range []string{"two", "three", "four"} {
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
	}
	for _, args := range all {
		mustSay(t, strings.Join(args, " "), mustDo(t, cfg, home, args...), "Nothing to install yet\n\n  ! No runtime selects 4 components yet, name them in install.yml\n")
	}
	mustSay(t, "import", mustDo(t, cfg, home, "import"), "✓ Nothing to import\n")
}

// matrix: block
func TestInitRefusesToOverwrite(t *testing.T) {
	for _, existing := range []string{"install.yml", "sources.yml", "dotcrate.lock", "skills/x/SKILL.md", "agents/x.md", "hooks/x/HOOK.md", "upstream/src/f"} {
		t.Run(existing, func(t *testing.T) {
			repo := t.TempDir()
			write(t, filepath.Join(repo, existing), "mine\n")
			if err := runInit(t, repo, t.TempDir()); err == nil {
				t.Fatal("init overwrote an existing config")
			}
			if got := read(t, filepath.Join(repo, existing)); got != "mine\n" {
				t.Fatalf("%s changed to %q", existing, got)
			}
			entries, err := os.ReadDir(repo)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Fatalf("refused init still wrote into the repo: %v", entries)
			}
		})
	}
}

func TestInitTargetsDetectedRuntimes(t *testing.T) {
	all := adapters.Runtimes()
	if len(all) < 2 {
		t.Fatalf("need two runtimes to test detection, have %v", all)
	}

	home := t.TempDir()
	for _, rt := range all {
		if err := os.MkdirAll(filepath.Join(home, rt.Marker), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repo := t.TempDir()
	if err := runInit(t, repo, home); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, rt := range all {
		names = append(names, rt.Name)
	}
	if got := installedRuntimes(t, repo); !slices.Equal(got, names) {
		t.Fatalf("with every runtime present, install.yml targets %v, want %v", got, names)
	}

	home = t.TempDir()
	only := all[0]
	if err := os.MkdirAll(filepath.Join(home, only.Marker), 0o755); err != nil {
		t.Fatal(err)
	}
	repo = t.TempDir()
	if err := runInit(t, repo, home); err != nil {
		t.Fatal(err)
	}
	if got := installedRuntimes(t, repo); !slices.Equal(got, []string{only.Name}) {
		t.Fatalf("with only %s present, install.yml targets %v", only.Name, got)
	}
	text := read(t, filepath.Join(repo, "install.yml"))
	for _, rt := range all[1:] {
		if !strings.Contains(text, "# "+rt.Name+":") {
			t.Fatalf("undetected runtime %s is not offered as a comment:\n%s", rt.Name, text)
		}
	}
}

func TestInitCreatesTheConfigDir(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", configdir.Name)
	if err := runInit(t, dir, home); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "install.yml")) {
		t.Fatal("init into a missing dir did not create it")
	}
}

// init and the other verbs pick their config directory by different
// rules: from a directory that holds a config, init still targets the
// user config directory (it never picks the current directory
// implicitly), and every other verb uses the current directory. With no
// config anywhere, init has a target and another verb fails.
func TestConfigForInitAndOtherVerbs(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "with")
	write(t, filepath.Join(cwd, "install.yml"), "runtimes: {}\n")
	userConfig := filepath.Join(root, "userconfig")
	def := filepath.Join(userConfig, configdir.Name)
	noEnv := func(string) string { return "" }

	if got, err := configFor("init", "", noEnv, cwd, userConfig); err != nil || got != def {
		t.Errorf("init: got %q, %v; want the user config dir %q", got, err, def)
	}
	if got, err := configFor("init", "sub", noEnv, cwd, userConfig); err != nil || got != filepath.Join(cwd, "sub") {
		t.Errorf("init sub: got %q, %v; want %q", got, err, filepath.Join(cwd, "sub"))
	}
	for _, verb := range []string{"install", "status", "tui"} {
		if got, err := configFor(verb, "", noEnv, cwd, userConfig); err != nil || got != cwd {
			t.Errorf("%s: got %q, %v; want the current directory %q", verb, got, err, cwd)
		}
	}
	empty := t.TempDir()
	if got, err := configFor("init", "", noEnv, empty, userConfig); err != nil || got != def {
		t.Errorf("init with no config anywhere: got %q, %v; want %q", got, err, def)
	}
	if _, err := configFor("install", "", noEnv, empty, userConfig); err == nil || !strings.Contains(err.Error(), "dotcrate init") {
		t.Errorf("install with no config anywhere: err = %v, want it to point at dotcrate init", err)
	}
}
