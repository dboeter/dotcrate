package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/dboeter/dotcrate/internal/core"
)

// contents maps each file of home to its content, a link to its target.
// DotCrate's own directory is left out.
func contents(t *testing.T, home string) map[string]string {
	t.Helper()
	return scenarioTree(t, home)
}

// moved lists what differs: "+" new, "-" gone, "~" other content.
func moved(before, after map[string]string) []string {
	var out []string
	for p := range before {
		if now, ok := after[p]; !ok {
			out = append(out, "- "+p)
		} else if now != before[p] {
			out = append(out, "~ "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "+ "+p)
		}
	}
	slices.Sort(out)
	return out
}

// promised lists, in moved's form, what p says the next install does, and
// the files it says stay.
func promised(t *testing.T, home string, p ImportPreview) (changes, stay []string) {
	t.Helper()
	rel := func(path string) string {
		r, err := filepath.Rel(home, path)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(r)
	}
	for _, x := range p.Targets {
		file := func(f string) string {
			if f == filepath.Base(x.Path) { // Path is the file, or a directory that holds one of its own name
				if fi, err := os.Stat(x.Path); err != nil && strings.Contains(f, ".") || err == nil && !fi.IsDir() {
					return rel(x.Path)
				}
			}
			return rel(filepath.Join(x.Path, filepath.FromSlash(f)))
		}
		for mark, files := range map[string][]string{"+ ": x.Created, "~ ": x.Replaced, "- ": x.Deleted} {
			for _, f := range files {
				changes = append(changes, mark+file(f))
			}
		}
		for _, l := range x.DeadLinks {
			changes = append(changes, "~ "+rel(l.Path))
		}
		for _, f := range slices.Concat(x.Kept, x.Released) {
			stay = append(stay, file(f))
		}
		if x.Effect == EffectNone && x.Present {
			stay = append(stay, rel(x.Path))
		}
	}
	mark := map[ImportEffect]string{EffectCreate: "+ ", EffectReplace: "~ ", EffectDelete: "- "}
	for _, x := range p.Settings {
		if m := mark[x.Effect]; m != "" {
			changes = append(changes, m+rel(x.Path))
		}
	}
	for _, x := range p.Others {
		if m := mark[x.Effect]; m != "" {
			changes = append(changes, m+rel(x.Path))
		} else {
			stay = append(stay, rel(x.Path))
		}
	}
	slices.Sort(changes)
	return changes, stay
}

// owns lists what the install records prove DotCrate placed, with the
// value: each file by path, and each settings key as path#pointer.
func owns(t *testing.T, home string) map[string]string {
	t.Helper()
	owned, err := core.ReadOwned(home)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range owned.Placed(home) {
		rel, _ := filepath.Rel(home, p)
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(p)
		if err != nil || strings.HasPrefix(rel, ".dotcrate/") {
			continue
		}
		sum := sha256.Sum256(data)
		if o, _ := owned.File(p, hex.EncodeToString(sum[:])); o == core.OwnershipManaged {
			out[rel] = string(data)
			continue
		}
		format := core.FormatJSON
		if filepath.Ext(p) == ".toml" {
			format = core.FormatTOML
		}
		keys, _, err := owned.Keys(p, data, format)
		if err != nil {
			continue // a file whose record is a whole file's
		}
		for _, k := range keys {
			if k.Ownership == core.OwnershipManaged {
				v, _ := valueAt(t, data, p, k.Pointer)
				out[rel+"#"+k.Pointer] = v
			}
		}
	}
	return out
}

// valueAt is the value of one key of a settings file, as JSON.
func valueAt(t *testing.T, data []byte, path, pointer string) (string, bool) {
	t.Helper()
	var doc any
	var err error
	if filepath.Ext(path) == ".toml" {
		m := map[string]any{}
		err = toml.Unmarshal(data, &m)
		doc = m
	} else {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		return "", false
	}
	for _, seg := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		m, ok := doc.(map[string]any)
		if !ok {
			return "", false
		}
		if doc, ok = m[strings.NewReplacer("~1", "/", "~0", "~").Replace(seg)]; !ok {
			return "", false
		}
	}
	v, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(v), true
}

// held is the value that what names, a file or path#pointer, has in files.
func held(t *testing.T, files map[string]string, what string) (string, bool) {
	path, pointer, key := strings.Cut(what, "#")
	if !key {
		v, ok := files[path]
		return v, ok
	}
	return valueAt(t, []byte(files[path]), path, pointer)
}

// promisedAdoptions lists, in owns' form, what p says install starts to
// manage without a write.
func promisedAdoptions(t *testing.T, home string, p ImportPreview) []string {
	t.Helper()
	var out []string
	add := func(path, key string) {
		rel, err := filepath.Rel(home, path)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(rel)+key)
	}
	for _, x := range p.Targets {
		for _, f := range x.Taken {
			at := filepath.Join(x.Path, filepath.FromSlash(f))
			if fi, err := os.Stat(x.Path); err == nil && !fi.IsDir() {
				at = x.Path
			}
			add(at, "")
		}
	}
	for _, x := range p.Settings {
		for _, k := range x.Adopted {
			add(x.Path, "#"+k)
		}
	}
	for _, x := range p.Others {
		if x.Effect == EffectTakeOver && len(x.Adopted) == 0 {
			add(x.Path, "")
		}
		for _, k := range x.Adopted {
			add(x.Path, "#"+k)
		}
	}
	slices.Sort(out)
	return out
}

// agreeWithInstall previews, imports and installs one component, and compares the
// whole home with the preview after each step: the files, and what install
// starts to manage although it stays as it is. An uninstall at the end must
// remove exactly that. It returns the preview.
func agreeWithInstall(t *testing.T, repo, home string, typ ComponentType, name, from string) ImportPreview {
	t.Helper()
	s := load(t, repo, home)
	p := mustPreview(t, s, typ, name, from)
	start := contents(t, home)
	config, err := filepath.Rel(home, repo)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := s.Import(context.Background(), typ, name, from, p.ID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	imported := contents(t, home)
	var copied []string
	for _, f := range p.Files {
		copied = append(copied, "+ "+filepath.ToSlash(config)+"/"+f.To)
	}
	slices.Sort(copied)
	sameLines(t, moved(start, imported), copied)
	for _, f := range rep.Findings {
		if f.Level == "error" && !f.Unselected && len(p.Refused) == 0 {
			t.Errorf("the import brought an error the preview did not name: %+v", f)
		}
	}

	want, stay := promised(t, home, p)
	adoptions, before := promisedAdoptions(t, home, p), owns(t, home)
	_, ierr := load(t, repo, home).Run("install")
	installed := contents(t, home)
	if len(p.Refused) > 0 {
		if ierr == nil {
			t.Errorf("install ran, although the preview said it refuses: %+v", p.Refused)
		}
		sameLines(t, moved(imported, installed), nil)
		return p
	}
	if ierr != nil {
		t.Errorf("install refused, and the preview did not say so: %v", ierr)
	}
	sameLines(t, moved(imported, installed), want)
	for _, f := range stay {
		for q, content := range imported {
			if (q == f || strings.HasPrefix(q, f+"/")) && installed[q] != content {
				t.Errorf("%s was to stay", q)
			}
		}
	}
	for _, w := range want {
		path, replaced := strings.CutPrefix(w, "~ ")
		if !replaced || strings.HasPrefix(imported[path], "link to ") {
			continue
		}
		gens, err := core.Backups(home, filepath.Join(home, filepath.FromSlash(path)))
		settings := slices.ContainsFunc(p.Settings, func(x ImportSettings) bool { return strings.HasSuffix(filepath.ToSlash(x.Path), path) }) ||
			slices.ContainsFunc(p.Others, func(x ImportOther) bool {
				return strings.HasPrefix(x.What, "settings keys change") && strings.HasSuffix(filepath.ToSlash(x.Path), path)
			}) // a settings file that only gains keys loses nothing
		if !settings && (err != nil || len(gens) == 0) {
			t.Errorf("%s was replaced without a backup: %v", path, err)
		}
	}

	var adopted []string
	for what, v := range owns(t, home) {
		if _, had := before[what]; had {
			continue
		}
		if old, was := held(t, imported, what); was && old == v && !strings.HasPrefix(imported[what], "link to ") {
			adopted = append(adopted, what)
		}
	}
	slices.Sort(adopted)
	sameLines(t, adoptions, adopted)
	if _, err := load(t, repo, home).Run("uninstall"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	left := contents(t, home)
	for _, what := range adopted {
		if _, still := held(t, left, what); still {
			t.Errorf("uninstall left %s, which the preview said it removes", what)
		}
	}
	return p
}

const hookFor = `---
description: "d"
%s:
  Stop:
    - hooks:
        - type: command
          command: bash "{dir}/g.sh"
---
`

// registered is a settings file that holds hookFor's registration of the
// hook installed at dir, written by hand.
func registered(dir string) string {
	cmd, _ := json.Marshal(fmt.Sprintf("bash %q", filepath.ToSlash(dir)+"/g.sh"))
	return `{"hooks": {"Stop": [{"hooks": [{"command": ` + string(cmd) + `, "type": "command"}]}]}}`
}

// The same for setups drawn at random from what can stand at each path: a
// seed names a failure. They mix what the cases above hold one by one.
func TestImportPreviewAgreesWithInstallAtRandom(t *testing.T) {
	adoptions := 0
	for seed := range uint64(40) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 30))
			repo, home := emptyConfig(t)
			at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
			maybe := func(p string, texts ...string) { // one of texts, or nothing
				if i := r.IntN(len(texts) + 1); i < len(texts) {
					write(t, at(p), texts[i])
				}
			}
			guard := "---\ndescription: d\n"
			for _, rt := range []string{"claude", "codex"} {
				guard += strings.TrimSuffix(strings.TrimPrefix(fmt.Sprintf(hookFor, rt), "---\ndescription: \"d\"\n"), "---\n")
			}
			guard += "---\n"
			write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude: {hooks: all, instructions: i.md, settings: s.json}\n  codex: {hooks: all, instructions: i.md, settings: s.toml}\n")
			write(t, filepath.Join(repo, "i.md"), "Be brief.\n")
			write(t, filepath.Join(repo, "s.json"), `{"verbose": true, "env": {"A": "1"}}`)
			write(t, filepath.Join(repo, "s.toml"), "model = \"m\"\n\n[tui]\nnotifications = true\n")
			if r.IntN(3) == 0 { // an earlier install of the config, without the hook
				if _, err := load(t, repo, home).Run("install"); err != nil {
					t.Fatal(err)
				}
			}
			write(t, at(".claude/hooks/guard/HOOK.md"), guard)
			write(t, at(".claude/hooks/guard/g.sh"), "exit 0\n")
			maybe(".codex/hooks/guard/HOOK.md", guard, guard+"more\n")
			maybe(".codex/hooks/guard/g.sh", "exit 0\n", "exit 1\n")
			maybe(".codex/hooks.json", registered(at(".codex/hooks/guard")), `{"hooks": {"Stop": []}}`, `{"hooks": {"SessionStart": []}}`, "{}")
			mine := strings.TrimSuffix(registered(at(".claude/hooks/guard")), "}") + `, "verbose": true, "env": {"A": "2"}}`
			maybe(".claude/settings.json", mine, registered(at(".claude/hooks/guard")), `{"verbose": true, "env": {"A": "1"}, "hooks": {"Stop": []}}`, `{"env": {"B": "1"}}`)
			maybe(".codex/config.toml", "model = \"m\"\n", "model = \"m\"\n\n[tui]\nnotifications = true\n", "model = \"n\"\n")
			maybe(".claude/CLAUDE.md", "Be brief.\n", "Mine.\n")
			maybe(".codex/AGENTS.md", "Be brief.\n", "Mine.\n")
			p := agreeWithInstall(t, repo, home, Hooks, "guard", "claude")
			for _, x := range p.Settings {
				adoptions += len(x.Adopted)
			}
			for _, x := range p.Others {
				adoptions += len(x.Adopted)
			}
		})
	}
	if adoptions < 10 {
		t.Errorf("only %d settings keys were adopted", adoptions)
	}
}

// The preview of an import and the install that follows it agree on every
// path of the home, whatever an earlier install, another tool or the user
// left there. The install is the judge: nothing here says what to expect.
// matrix: proceed
func TestImportPreviewAgreesWithInstall(t *testing.T) {
	type env struct {
		repo, home string
		at         func(string) string
	}
	yml := func(t *testing.T, e env, text string) { write(t, filepath.Join(e.repo, "install.yml"), text) }
	install := func(t *testing.T, e env) {
		t.Helper()
		if _, err := load(t, e.repo, e.home).Run("install"); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(t *testing.T, p string) {
		t.Helper()
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	// an earlier config installed foo with one more file, for claude and codex
	earlier := func(t *testing.T, e env) {
		t.Helper()
		yml(t, e, "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
		write(t, filepath.Join(e.repo, "skills", "foo", "SKILL.md"), tidy)
		write(t, filepath.Join(e.repo, "skills", "foo", "extra.md"), "extra\n")
		write(t, filepath.Join(e.repo, "skills", "old", "SKILL.md"), tidy)
		install(t, e)
		remove(t, filepath.Join(e.repo, "skills", "old"))
	}
	const all = "runtimes:\n  antigravity: {skills: all, agents: all}\n  claude: {skills: all, agents: all, hooks: all}\n  codex: {skills: all, agents: all, hooks: all}\n  opencode: {skills: all, agents: all}\n  pi: {skills: all}\n"
	agent := "---\nname: helper\ndescription: d\n---\n\nHelp.\n"
	for _, c := range []struct {
		name   string
		typ    ComponentType
		comp   string
		from   string
		setup  func(t *testing.T, e env)
		expect func(t *testing.T, p ImportPreview) // beyond agreeing: the case must be the one its name says
	}{
		{"a runtime that is no longer selected", Skills, "foo", "pi", func(t *testing.T, e env) {
			earlier(t, e)
			remove(t, filepath.Join(e.repo, "skills", "foo"))
			yml(t, e, "runtimes:\n  claude: {skills: all}\n")
			write(t, e.at(".pi/agent/skills/foo/SKILL.md"), tidy)
		}, func(t *testing.T, p ImportPreview) {
			x := targetOf(t, p, "codex")
			if x.Effect != EffectDelete || !slices.Equal(x.Deleted, []string{"SKILL.md", "extra.md"}) {
				t.Errorf("codex = %+v", x)
			}
			if x = targetOf(t, p, "claude"); !slices.Equal(x.Deleted, []string{"extra.md"}) || len(x.Kept) != 0 {
				t.Errorf("claude = %+v", x)
			}
			if len(p.Others) == 0 {
				t.Error("the deleted old skill is not named")
			}
		}},
		{"a component already in the config", Skills, "foo", "claude", func(t *testing.T, e env) {
			earlier(t, e)
			yml(t, e, "runtimes:\n  claude: {skills: all}\n")
		}, func(t *testing.T, p ImportPreview) {
			if !p.InConfig || targetOf(t, p, "codex").Effect != EffectDelete || targetOf(t, p, "claude").Effect != EffectUnchanged {
				t.Errorf("preview = %+v", p)
			}
		}},
		{"files of an earlier install that were edited or replaced", Skills, "foo", "pi", func(t *testing.T, e env) {
			earlier(t, e)
			remove(t, filepath.Join(e.repo, "skills", "foo"))
			yml(t, e, "runtimes:\n  claude: {skills: all}\n")
			write(t, e.at(".pi/agent/skills/foo/SKILL.md"), tidy)
			write(t, e.at(".codex/skills/foo/extra.md"), "edited\n")
			remove(t, e.at(".codex/skills/foo/SKILL.md"))
			write(t, e.at(".codex/skills/foo/SKILL.md/in.md"), "a directory now\n")
			remove(t, e.at(".claude/skills/foo/extra.md"))
		}, func(t *testing.T, p ImportPreview) {
			if x := targetOf(t, p, "codex"); len(x.Released) != 2 || len(x.Deleted) != 0 {
				t.Errorf("codex = %+v", x)
			}
		}},
		{"a linked settings file", Hooks, "guard", "", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {hooks: all}\n")
			write(t, e.at(".claude/hooks/guard/HOOK.md"), fmt.Sprintf(hookFor, "claude"))
			write(t, e.at(".claude/hooks/guard/g.sh"), "exit 0\n")
			write(t, e.at("dotfiles/settings.json"), "{}\n")
			link(t, e.at("dotfiles/settings.json"), e.at(".claude/settings.json"))
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Settings) != 1 || p.Settings[0].Effect != EffectHandover || len(p.Refused) != 1 || p.Refused[0].Already {
				t.Errorf("settings = %+v, refused = %+v", p.Settings, p.Refused)
			}
		}},
		{"a settings file that does not parse", Hooks, "guard", "", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  codex: {hooks: all}\n")
			write(t, e.at(".codex/hooks/guard/HOOK.md"), fmt.Sprintf(hookFor, "codex"))
			write(t, e.at(".codex/hooks/guard/g.sh"), "exit 0\n")
			write(t, e.at(".codex/hooks.json"), "{\"TOKEN\": SECRET-VALUE}\n")
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Settings) != 1 || p.Settings[0].Effect != EffectFails || !strings.Contains(p.Settings[0].Reason, "not valid JSON at line 1") {
				t.Errorf("settings = %+v", p.Settings)
			}
		}},
		{"another tool's hook on the same event", Hooks, "guard", "", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {hooks: all}\n")
			write(t, e.at(".claude/hooks/guard/HOOK.md"), fmt.Sprintf(hookFor, "claude"))
			write(t, e.at(".claude/hooks/guard/g.sh"), "exit 0\n")
			write(t, e.at(".claude/settings.json"), `{"env": {"T": "SECRET-VALUE"}, "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "tool --token SECRET-VALUE"}]}], "SessionEnd": []}}`)
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Settings) != 1 || len(p.Settings[0].Keys) != 1 || !strings.HasPrefix(p.Settings[0].Keys[0], "/hooks/Stop REPLACES what the user or another tool") {
				t.Errorf("settings = %+v", p.Settings)
			}
		}},
		{"a hook registered by hand exactly as planned, for two runtimes", Hooks, "guard", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {hooks: all}\n  codex: {hooks: all}\n")
			both := strings.Replace(fmt.Sprintf(hookFor, "claude"), "claude:\n", "claude: &b\n", 1)
			both = strings.TrimSuffix(both, "---\n") + "codex: *b\n---\n"
			for runtime, file := range map[string]string{".claude": "settings.json", ".codex": "hooks.json"} {
				dir := e.at(runtime + "/hooks/guard")
				write(t, filepath.Join(dir, "HOOK.md"), both)
				write(t, filepath.Join(dir, "g.sh"), "exit 0\n")
				write(t, e.at(runtime+"/"+file), registered(dir))
			}
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Settings) != 2 {
				t.Fatalf("settings = %+v", p.Settings)
			}
			for _, x := range p.Settings {
				if x.Effect != EffectTakeOver || !slices.Equal(x.Adopted, []string{"/hooks/Stop"}) || !strings.Contains(x.Keys[0], "uninstall removes it") {
					t.Errorf("settings = %+v", x)
				}
			}
		}},
		{"equal settings keys and instructions beside the component", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {skills: all, instructions: i.md, settings: s.json}\n  codex: {skills: all, instructions: i.md, settings: s.toml}\n")
			write(t, filepath.Join(e.repo, "i.md"), "Be brief.\n")
			write(t, filepath.Join(e.repo, "s.json"), `{"verbose": true, "env": {"A": "1"}}`)
			write(t, filepath.Join(e.repo, "s.toml"), "model = \"m\"\n\n[tui]\nnotifications = true\n")
			write(t, e.at(".claude/CLAUDE.md"), "Be brief.\n")
			write(t, e.at(".claude/settings.json"), `{"verbose": true, "env": {"A": "1", "B": "2"}}`)
			write(t, e.at(".codex/config.toml"), "model = \"m\"\n\n[tui]\nnotifications = false\n")
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Others) != 4 {
				t.Errorf("others = %+v", p.Others)
			}
		}},
		{"a file edited to what the next install places", Skills, "foo", "pi", func(t *testing.T, e env) {
			earlier(t, e)
			remove(t, filepath.Join(e.repo, "skills", "foo"))
			yml(t, e, "runtimes:\n  claude: {skills: all}\n")
			changed := tidy + "more\n"
			write(t, e.at(".pi/agent/skills/foo/SKILL.md"), changed)
			write(t, e.at(".claude/skills/foo/SKILL.md"), changed)
		}, func(t *testing.T, p ImportPreview) {
			if x := targetOf(t, p, "claude"); !slices.Equal(x.Taken, []string{"SKILL.md"}) {
				t.Errorf("claude = %+v", x)
			}
		}},
		{"a hook that makes the settings file", Hooks, "guard", "", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {hooks: all}\n")
			write(t, e.at(".claude/hooks/guard/HOOK.md"), fmt.Sprintf(hookFor, "claude"))
			write(t, e.at(".claude/hooks/guard/g.sh"), "exit 0\n")
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Settings) != 1 || p.Settings[0].Effect != EffectCreate {
				t.Errorf("settings = %+v", p.Settings)
			}
		}},
		{"a hook without a block for a selected runtime", Hooks, "guard", "", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  antigravity: {hooks: all}\n  claude: {hooks: all}\n")
			write(t, e.at(".claude/hooks/guard/HOOK.md"), fmt.Sprintf(hookFor, "claude"))
			write(t, e.at(".claude/hooks/guard/g.sh"), "exit 0\n")
		}, func(t *testing.T, p ImportPreview) {
			if x := targetOf(t, p, "antigravity"); x.Effect != EffectFails || !strings.Contains(x.Reason, "no antigravity: block") {
				t.Errorf("antigravity = %+v", x)
			}
			if x := targetOf(t, p, "claude"); x.Effect != EffectTakeOver {
				t.Errorf("claude = %+v", x)
			}
		}},
		{"an agent definition with another name inside", Agents, "helper", "", func(t *testing.T, e env) {
			yml(t, e, all)
			write(t, e.at(".claude/agents/helper.md"), strings.Replace(agent, "name: helper", "name: bar", 1))
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 1 || !strings.Contains(p.Refused[0].Reason, "differs from file stem") || !strings.Contains(p.Refused[0].Reason, filepath.Join(p.ConfigDir, "agents", "helper.md")) {
				t.Errorf("refused = %+v", p.Refused)
			}
		}},
		{"a README among the agent definitions", Agents, "README", "", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {agents: all}\n")
			write(t, e.at(".claude/agents/README.md"), "# Notes\n")
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 1 || !strings.Contains(p.Refused[0].Reason, "frontmatter") {
				t.Errorf("refused = %+v", p.Refused)
			}
		}},
		{"an agent definition for every runtime", Agents, "helper", "", func(t *testing.T, e env) {
			yml(t, e, all)
			write(t, filepath.Join(e.repo, "agents", "other.md"), strings.ReplaceAll(agent, "helper", "other")+"See [helper](helper.md).\n")
			write(t, e.at(".claude/agents/helper.md"), agent+"See [other](other.md).\n")
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 0 {
				t.Errorf("a link between two definitions: %+v", p.Refused)
			}
		}},
		{"a file where a directory must go", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, all)
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
			write(t, e.at(".claude/skills/foo/ref/form.md"), "one\n")
			write(t, e.at(".codex/skills/foo/SKILL.md"), tidy)
			write(t, e.at(".codex/skills/foo/ref"), "a file\n")
			write(t, e.at(".pi/agent/skills/foo"), "a file\n")
		}, func(t *testing.T, p ImportPreview) {
			for _, rt := range []string{"codex", "pi"} {
				if x := targetOf(t, p, rt); x.Effect != EffectFails || !strings.Contains(x.Reason, "is a file, and") {
					t.Errorf("%s = %+v", rt, x)
				}
			}
		}},
		{"a directory where a file must go", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, all)
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
			write(t, e.at(".claude/skills/foo/ref"), "a file\n")
			write(t, e.at(".codex/skills/foo/SKILL.md"), tidy)
			write(t, e.at(".codex/skills/foo/ref/form.md"), "one\n")
		}, func(t *testing.T, p ImportPreview) {
			if x := targetOf(t, p, "codex"); x.Effect != EffectFails || !strings.Contains(x.Reason, "is a directory, and") {
				t.Errorf("codex = %+v", x)
			}
		}},
		{"links in three places", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, all)
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
			write(t, e.at("theirs/foo/SKILL.md"), "theirs\n")
			link(t, e.at("theirs/foo"), e.at(".codex/skills/foo"))
			link(t, e.at("theirs"), e.at(".pi/agent/skills"))
			link(t, e.at("theirs/foo/SKILL.md"), e.at(".config/opencode/skills/foo/SKILL.md"))
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 2 || targetOf(t, p, "opencode").Effect != EffectReplace {
				t.Errorf("preview = %+v", p)
			}
		}},
		{"a link that install replaces", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {skills: all}\n  opencode: {skills: all}\n")
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
			write(t, e.at("theirs.md"), "theirs\n")
			link(t, e.at("theirs.md"), e.at(".config/opencode/skills/foo/SKILL.md"))
		}, nil},
		{"a link in a skill that leads to nothing", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
			link(t, e.at("gone/SKILL.md"), e.at(".codex/skills/foo/SKILL.md"))
		}, func(t *testing.T, p ImportPreview) {
			x := targetOf(t, p, "codex")
			if x.Effect != EffectReplace || len(x.Created) != 0 || !strings.Contains(x.Reason, "without a backup") ||
				len(x.DeadLinks) != 1 || x.DeadLinks[0].Path != filepath.Join(x.Path, "SKILL.md") || filepath.Base(filepath.Dir(x.DeadLinks[0].Target)) != "gone" {
				t.Errorf("codex = %+v", x)
			}
		}},
		{"an agent definition that is a link to nothing", Agents, "helper", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {agents: all}\n  codex: {agents: all}\n")
			write(t, e.at(".claude/agents/helper.md"), agent)
			link(t, e.at("gone/helper.toml"), e.at(".codex/agents/helper.toml"))
		}, func(t *testing.T, p ImportPreview) {
			x := targetOf(t, p, "codex")
			if x.Effect != EffectReplace || len(x.DeadLinks) != 1 || x.DeadLinks[0].Path != x.Path {
				t.Errorf("codex = %+v", x)
			}
		}},
		// a link to itself cannot be read by anyone, root included
		{"a file that cannot be read", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, all)
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
			link(t, e.at(".codex/skills/foo/SKILL.md"), e.at(".codex/skills/foo/SKILL.md"))
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 1 || targetOf(t, p, "codex").Effect != EffectHandover && targetOf(t, p, "codex").Effect != EffectFails {
				t.Errorf("refused = %+v", p.Refused)
			}
		}},
		{"a refusal that was there before", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {skills: all, instructions: gone.md}\n")
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 1 || !p.Refused[0].Already {
				t.Errorf("refused = %+v", p.Refused)
			}
		}},
		{"other changes that wait for an install", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {skills: all, instructions: i.md, settings: s.json}\n")
			write(t, filepath.Join(e.repo, "i.md"), "Be brief.\n")
			write(t, filepath.Join(e.repo, "s.json"), `{"verbose": true}`)
			write(t, filepath.Join(e.repo, "skills", "waits", "SKILL.md"), strings.ReplaceAll(tidy, "tidy", "waits"))
			write(t, e.at(".claude/CLAUDE.md"), "Mine.\n")
			write(t, e.at(".claude/settings.json"), `{"verbose": false, "mine": 1}`)
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Others) != 3 || slices.ContainsFunc(p.Others, func(o ImportOther) bool { return !o.Already }) {
				t.Errorf("others = %+v", p.Others)
			}
		}},
		{"sources without a lock", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes:\n  claude: {skills: all}\n")
			write(t, filepath.Join(e.repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src\n        git:\n          url: https://example.com/a\n          ref: v1\n")
			write(t, e.at(".claude/skills/foo/SKILL.md"), tidy)
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) == 0 || !p.Refused[0].Already {
				t.Errorf("refused = %+v", p.Refused)
			}
		}},
		{"selected nowhere, with a check error", Skills, "foo", "claude", func(t *testing.T, e env) {
			yml(t, e, "runtimes: {}\n")
			write(t, e.at(".claude/skills/foo/SKILL.md"), "no frontmatter\n")
		}, func(t *testing.T, p ImportPreview) {
			if len(p.Refused) != 0 || len(p.Findings) == 0 {
				t.Errorf("preview = %+v", p)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, home := emptyConfig(t)
			c.setup(t, env{repo, home, func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }})
			p := agreeWithInstall(t, repo, home, c.typ, c.comp, c.from)
			if c.expect != nil {
				c.expect(t, p)
			}
			if strings.Contains(fmt.Sprintf("%+v", p), "SECRET-VALUE") {
				t.Errorf("the preview quotes a setting: %+v", p)
			}
		})
	}
}

// The same for the migration cases: every component that can be imported
// from them, and the ones the config already has.
func TestImportPreviewAgreesWithInstallInTheScenarios(t *testing.T) {
	archives, err := filepath.Glob(filepath.Join("testdata", "import", "*.txtar"))
	if err != nil || len(archives) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}
	ran := 0
	for _, a := range archives {
		name := strings.TrimSuffix(filepath.Base(a), ".txtar")
		home, _ := importScenario(t, name)
		l, err := load(t, filepath.Join(home, "config"), home).Imports(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range l.Components {
			for _, from := range c.Copies {
				t.Run(name+" "+c.Name+" "+from.Runtime, func(t *testing.T) {
					home, _ := importScenario(t, name) // a fresh one
					repo := filepath.Join(home, "config")
					_, err := load(t, repo, home).PreviewImport(context.Background(), c.Type, c.Name, from.Runtime)
					if errors.Is(err, ErrNotImportable) {
						return // the reason is TestImportScenariosPreview's
					}
					ran++
					agreeWithInstall(t, repo, home, c.Type, c.Name, from.Runtime)
				})
			}
		}
	}
	if ran < 2 {
		t.Errorf("only %d imports ran", ran)
	}
}

// A name that a plan cannot hold is refused by the preview, not by the
// apply that follows it.
func TestImportPreviewRefusesANameAPlanCannotHold(t *testing.T) {
	names := []string{}
	if goruntime.GOOS != "windows" { // whose file systems refuse both; core's test has them too
		names = []string{"a|b", "a\nb"}
	}
	for _, n := range names {
		repo, home := emptyConfig(t)
		write(t, filepath.Join(home, ".claude", "skills", "foo", "SKILL.md"), tidy)
		write(t, filepath.Join(home, ".claude", "skills", "foo", n), "x\n")
		if _, err := preview(t, load(t, repo, home), Skills, "foo", ""); !errors.Is(err, ErrNotImportable) || !strings.Contains(err.Error(), "cannot hold") {
			t.Errorf("%q: %v", n, err)
		}
	}
}

// The advice for a name that the config already uses frees the name.
func TestImportAdviceForATakenNameWorks(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(home, ".pi", "agent", "skills", "gamma", "SKILL.md"), strings.ReplaceAll(tidy, "tidy", "gamma"))
	yml := read(t, filepath.Join(repo, "install.yml"))
	take := func() error {
		_, err := preview(t, load(t, repo, home), Skills, "gamma", "pi")
		return err
	}
	err := take()
	const line = "src-a/gamma: <another name>"
	if err == nil || !strings.Contains(err.Error(), line+" under overrides: in install.yml") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(yml, "\noverrides:") {
		yml += "overrides:\n"
	}
	write(t, filepath.Join(repo, "install.yml"), strings.Replace(yml, "overrides:\n", "overrides:\n  "+strings.Replace(line, "<another name>", "gamma-upstream", 1)+"\n", 1))
	if err := take(); err != nil {
		t.Fatalf("after following the advice: %v", err)
	}
	if p := agreeWithInstall(t, repo, home, Skills, "gamma", "pi"); len(p.Refused) != 0 {
		t.Errorf("refused = %+v", p.Refused)
	}

	// a hook cannot be renamed: only leaving the config frees its name
	repo, home = emptyConfig(t)
	vendored := filepath.Join(repo, "upstream", "src", "hooks", "guard")
	for _, dir := range []string{vendored, filepath.Join(home, ".claude", "hooks", "guard")} {
		write(t, filepath.Join(dir, "HOOK.md"), fmt.Sprintf(hookFor, "claude"))
		write(t, filepath.Join(dir, "g.sh"), "exit 0\n")
	}
	if _, err := preview(t, load(t, repo, home), Hooks, "guard", ""); err == nil || !strings.Contains(err.Error(), "narrow the includePaths of src") {
		t.Fatalf("err = %v", err)
	}
	if err := os.RemoveAll(vendored); err != nil { // what the next dotcrate update does
		t.Fatal(err)
	}
	if _, err := preview(t, load(t, repo, home), Hooks, "guard", ""); err != nil {
		t.Errorf("after following the advice: %v", err)
	}
}

// On a file system that ignores case, another spelling in a runtime is
// the same entry, so it is there, and an import asks for its own spelling.
// On any other it is nothing.
func TestImportSeesAnotherSpelling(t *testing.T) {
	repo, home := emptyConfig(t)
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
	write(t, filepath.Join(home, ".claude", "skills", "foo", "SKILL.md"), tidy)
	write(t, filepath.Join(home, ".codex", "skills", "Foo", "SKILL.md"), tidy)
	_, err := os.Stat(filepath.Join(home, ".codex", "skills", "foo"))
	ignoresCase := err == nil
	s := load(t, repo, home)
	x := targetOf(t, mustPreview(t, s, Skills, "foo", "claude"), "codex")
	_, err = preview(t, s, Skills, "foo", "codex")
	if ignoresCase {
		if !x.Present || x.Effect != EffectTakeOver || err == nil || !strings.Contains(err.Error(), "it is called Foo there") {
			t.Errorf("codex = %+v, %v", x, err)
		}
		return
	}
	if x.Present || x.Effect != EffectCreate || err == nil {
		t.Errorf("codex = %+v, %v", x, err)
	}
}
