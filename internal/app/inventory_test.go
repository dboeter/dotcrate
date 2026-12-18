package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/adapters"
)

// runtimeLayout is where one runtime keeps things, written out here by
// hand so the tests do not take the paths from the code they check.
// A path is relative to home; "" means the runtime has none.
type runtimeLayout struct {
	marker                 string
	skills, agents, hooks  string
	agentEntry             string // an agent definition named %s under agents
	instructions, settings string
	registration           string // a registration file of its own
	unsupported            string // a file the runtime reads and DotCrate does not manage
	private                string // a credential file beside the configuration
}

var layouts = map[string]runtimeLayout{
	"antigravity": {
		marker: ".gemini/antigravity", skills: ".gemini/config/skills", agents: ".gemini/config/agents", hooks: ".gemini/config/hooks",
		agentEntry: "%s/agent.md", instructions: ".gemini/config/rules/dotcrate.md", settings: ".gemini/antigravity-cli/settings.json",
		registration: ".gemini/config/hooks.json", unsupported: ".gemini/AGENTS.md", private: ".gemini/oauth_creds.json",
	},
	"claude": {
		marker: ".claude", skills: ".claude/skills", agents: ".claude/agents", hooks: ".claude/hooks",
		agentEntry: "%s.md", instructions: ".claude/CLAUDE.md", settings: ".claude/settings.json",
		unsupported: ".claude/commands", private: ".claude/.credentials.json",
	},
	"codex": {
		marker: ".codex", skills: ".codex/skills", agents: ".codex/agents", hooks: ".codex/hooks",
		agentEntry: "%s.toml", instructions: ".codex/AGENTS.md", settings: ".codex/config.toml",
		registration: ".codex/hooks.json", unsupported: ".codex/AGENTS.override.md", private: ".codex/auth.json",
	},
	"freehand": {
		marker: ".freehand", skills: ".freehand/skills", hooks: ".freehand/hooks",
		instructions: ".freehand/AGENTS.md", settings: ".freehand/config.json",
		unsupported: ".freehand/commands", private: ".freehand/auth.json",
	},
	"opencode": {
		marker: ".config/opencode", skills: ".config/opencode/skills", agents: ".config/opencode/agents",
		agentEntry: "%s.md", instructions: ".config/opencode/AGENTS.md", settings: ".config/opencode/opencode.json",
		unsupported: ".config/opencode/opencode.jsonc", private: ".config/opencode/auth.json",
	},
	"pi": {
		marker: ".pi/agent", skills: ".pi/agent/skills", instructions: ".pi/agent/AGENTS.md", settings: ".pi/agent/settings.json",
		private: ".pi/agent/auth.json",
	},
}

// tree records every path under root: type, mode, modification time and
// content, or the link's target. No link is followed.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil && !errors.Is(err, fs.ErrPermission) {
			return err
		}
		fi, lerr := os.Lstat(p)
		if lerr != nil {
			return lerr
		}
		content := ""
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			content, _ = os.Readlink(p)
		case fi.Mode().IsRegular():
			data, rerr := os.ReadFile(p)
			content = fmt.Sprint(string(data), rerr)
		}
		out[p] = fmt.Sprintf("%v %d %s", fi.Mode(), fi.ModTime().UnixNano(), content)
		if err != nil {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// inventory runs Inventory and fails the test if any path under roots
// (home always included) differs afterwards.
func inventory(t *testing.T, home string, roots ...string) InventoryView {
	t.Helper()
	roots = append(roots, home)
	var before []map[string]string
	for _, r := range roots {
		before = append(before, tree(t, r))
	}
	v, err := Inventory(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range roots {
		after := tree(t, r)
		for p := range before[i] {
			if after[p] != before[i][p] {
				t.Errorf("the inventory changed %s:\n%s\n%s", p, before[i][p], after[p])
			}
		}
		for p := range after {
			if _, ok := before[i][p]; !ok {
				t.Errorf("the inventory created %s", p)
			}
		}
	}
	return v
}

func runtimeOf(t *testing.T, v InventoryView, name string) InventoryRuntime {
	t.Helper()
	i := slices.IndexFunc(v.Runtimes, func(r InventoryRuntime) bool { return r.Name == name })
	if i < 0 {
		t.Fatalf("the inventory has no runtime %s", name)
	}
	return v.Runtimes[i]
}

func locationAt(t *testing.T, rt InventoryRuntime, p string) InventoryLocation {
	t.Helper()
	i := slices.IndexFunc(rt.Locations, func(l InventoryLocation) bool { return l.Path == p })
	if i < 0 {
		t.Fatalf("%s has no location %s", rt.Name, p)
	}
	return rt.Locations[i]
}

func itemNamed(t *testing.T, l InventoryLocation, name string) InventoryItem {
	t.Helper()
	i := slices.IndexFunc(l.Items, func(it InventoryItem) bool { return it.Name == name })
	if i < 0 {
		t.Fatalf("%s lists no %q: %+v", l.Path, name, l.Items)
	}
	return l.Items[i]
}

func want(t *testing.T, it InventoryItem, state InventoryState, owner Ownership) {
	t.Helper()
	if it.State != state || it.Ownership != owner {
		t.Errorf("%s is %s and %s (%s; %s); want %s and %s", it.Path, it.State, it.Ownership, it.Reason, it.OwnershipReason, state, owner)
	}
	if (it.Digest != "") != (it.State == FoundOK) {
		t.Errorf("%s is %s with digest %q", it.Path, it.State, it.Digest)
	}
	if it.State != FoundOK && it.Reason == "" {
		t.Errorf("%s is %s without a reason", it.Path, it.State)
	}
}

func link(t *testing.T, target, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, at); err != nil {
		if goruntime.GOOS == "windows" {
			t.Skipf("this Windows account may not create symlinks: %v", err)
		}
		t.Fatal(err)
	}
}

// lock makes p unreadable until the test ends.
func lock(t *testing.T, p string) {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, fi.Mode().Perm()) })
}

func needUnixModes(t *testing.T) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("chmod cannot take read access away on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
}

// installEverything installs one component of every type name supports,
// its instructions and a settings key, through the facade's own install.
func installEverything(t *testing.T, name string, lay runtimeLayout) (home string) {
	t.Helper()
	repo, home := fixture(t)
	settings := `{"theme": "dark"}`
	if strings.HasSuffix(lay.settings, ".toml") {
		settings = "theme = \"dark\"\n"
	}
	write(t, filepath.Join(repo, "settings", "s"), settings)
	write(t, filepath.Join(repo, "instructions", "i.md"), "Be brief.\n")
	yml := "runtimes:\n  " + name + ":\n    skills: [alpha]\n    settings: settings/s\n    instructions: instructions/i.md\n"
	if lay.agents != "" {
		yml += "    agents: [helper]\n"
	}
	if lay.hooks != "" {
		block := "    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n"
		event := "Stop"
		if name == "antigravity" || name == "freehand" {
			block = "    - type: command\n      command: bash \"{dir}/g.sh\"\n"
		}
		if name == "freehand" {
			event = "post_turn"
		}
		write(t, filepath.Join(repo, "hooks", "guard", "HOOK.md"), "---\ndescription: d\n"+name+":\n  "+event+":\n"+block+"---\n")
		write(t, filepath.Join(repo, "hooks", "guard", "g.sh"), "exit 0\n")
		yml += "    hooks: [guard]\n"
	}
	write(t, filepath.Join(repo, "install.yml"), yml)
	s := load(t, repo, home)
	if e := s.PlanError(); e != "" {
		t.Fatal(e)
	}
	if rep, err := s.Run("install"); err != nil {
		t.Fatalf("install: %v %+v", err, rep)
	}
	return home
}

// Every runtime's setup, part installed by DotCrate and part by hand,
// reads back as managed, unmanaged, unsupported, excluded and linked,
// and the whole home is the same afterwards.
func TestInventoryOfEveryRuntime(t *testing.T) {
	for name, lay := range layouts {
		t.Run(name, func(t *testing.T) {
			home := installEverything(t, name, lay)
			at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
			if err := os.MkdirAll(at(lay.marker), 0o755); err != nil {
				t.Fatal(err)
			}

			write(t, at(lay.skills+"/mine/SKILL.md"), "---\nname: mine\n---\n")
			write(t, at(lay.skills+"/mine/ref/deep.md"), "deep\n")
			write(t, at(lay.skills+"/alpha/extra.md"), "added by hand\n")
			write(t, at(lay.skills+"/no-main/README.md"), "not a skill\n")
			write(t, at(lay.skills+"/stray.txt"), "stray\n")
			write(t, at(lay.skills+"/cache/SKILL.md"), "named like a cache\n")
			write(t, at(lay.skills+"/cloned/SKILL.md"), "---\nname: cloned\n---\n")
			write(t, at(lay.skills+"/cloned/.git/config"), "SECRET-VALUE\n")
			write(t, at(lay.skills+"/cloned/.env"), "SECRET-VALUE\n")
			write(t, at(lay.private), "SECRET-VALUE\n")
			write(t, at(filepath.ToSlash(filepath.Dir(lay.skills))+"/sessions/1.jsonl"), "SECRET-VALUE\n")
			if lay.unsupported != "" {
				write(t, at(lay.unsupported), "{}\n")
			}

			v := inventory(t, home)
			if v.RecordsError != "" {
				t.Fatal(v.RecordsError)
			}
			rt := runtimeOf(t, v, name)
			if !rt.Installed {
				t.Error("the runtime reads as not installed")
			}
			for _, other := range v.Runtimes {
				if other.Name != name && other.Installed {
					t.Errorf("%s reads as installed", other.Name)
				}
			}

			skills := locationAt(t, rt, at(lay.skills))
			if skills.State != FoundOK || skills.Kind != "skills" {
				t.Fatalf("skills location = %+v", skills)
			}
			want(t, itemNamed(t, skills, "mine"), FoundOK, OwnerUnmanaged)
			want(t, itemNamed(t, skills, "alpha"), FoundOK, OwnerMixed)
			want(t, itemNamed(t, skills, "no-main"), FoundUnsupported, OwnerUnmanaged)
			want(t, itemNamed(t, skills, "stray.txt"), FoundUnsupported, OwnerUnmanaged)
			want(t, itemNamed(t, skills, "cache"), FoundExcluded, OwnerUnmanaged)
			cloned := itemNamed(t, skills, "cloned")
			want(t, cloned, FoundIncomplete, OwnerUnmanaged)
			var states []string
			for _, f := range cloned.Files {
				states = append(states, f.Path+" "+string(f.State))
			}
			if !slices.Equal(states, []string{".env excluded", ".git excluded", "SKILL.md ok"}) {
				t.Errorf("cloned files = %v", states)
			}
			mine := itemNamed(t, skills, "mine")
			if len(mine.Files) != 2 || mine.Files[1].Path != "ref/deep.md" || mine.Files[1].Size != 5 || len(mine.Files[1].SHA256) != 64 {
				t.Errorf("mine files = %+v", mine.Files)
			}

			if lay.agents != "" {
				agents := locationAt(t, rt, at(lay.agents))
				helper := itemNamed(t, agents, "helper")
				want(t, helper, FoundOK, OwnerManaged)
				if agents.Translated != (name != "claude") {
					t.Errorf("agents Translated = %v", agents.Translated)
				}
			}
			if lay.hooks != "" {
				want(t, itemNamed(t, locationAt(t, rt, at(lay.hooks)), "guard"), FoundOK, OwnerManaged)
			}
			instr := locationAt(t, rt, at(lay.instructions))
			if instr.Translated != (name == "antigravity") {
				t.Errorf("instructions Translated = %v", instr.Translated)
			}
			want(t, itemNamed(t, instr, filepath.Base(lay.instructions)), FoundOK, OwnerManaged)
			want(t, itemNamed(t, locationAt(t, rt, at(lay.settings)), filepath.Base(lay.settings)), FoundOK, OwnerManaged)
			if lay.registration != "" {
				want(t, itemNamed(t, locationAt(t, rt, at(lay.registration)), filepath.Base(lay.registration)), FoundOK, OwnerManaged)
			}
			if lay.unsupported != "" {
				if l := locationAt(t, rt, at(lay.unsupported)); l.State != FoundUnsupported || l.Reason == "" || len(l.Items) != 0 {
					t.Errorf("unsupported location = %+v", l)
				}
			}

			all, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{"SECRET-VALUE", filepath.Base(lay.private), "1.jsonl"} {
				if strings.Contains(string(all), secret) {
					t.Errorf("the inventory mentions %s", secret)
				}
			}
		})
	}
}

// A home nothing was installed into: every location of every runtime is
// absent, and not even DotCrate's state directory appears.
func TestInventoryOfAnEmptyHome(t *testing.T) {
	home := t.TempDir()
	for _, rt := range inventory(t, home).Runtimes {
		if rt.Installed {
			t.Errorf("%s reads as installed", rt.Name)
		}
		for _, l := range rt.Locations {
			if l.State != FoundAbsent || len(l.Items) != 0 {
				t.Errorf("%s = %+v", l.Path, l)
			}
		}
	}
}

// Each runtime's locations are the ones layouts states, and a runtime
// added later is inventoried from its adapter alone: this loops over the
// registered runtimes, not over layouts.
func TestInventoryCoversEveryRegisteredRuntime(t *testing.T) {
	home := t.TempDir()
	for _, rt := range adapters.Runtimes() {
		for _, l := range rt.Locations(home) {
			body := "x\n"
			if l.Format != "" {
				body = "" // an empty TOML document
				if l.Format == "json" {
					body = "{}\n"
				}
			}
			switch {
			case l.Unsupported != "":
			case l.Directory():
				write(t, filepath.Join(l.Path, filepath.FromSlash(strings.Replace(l.Entry, "*", "one", 1))), body)
			default:
				write(t, l.Path, body)
			}
		}
	}
	v := inventory(t, home)
	for _, rt := range adapters.Runtimes() {
		got := runtimeOf(t, v, rt.Name)
		paths := map[string]bool{}
		for _, l := range got.Locations {
			paths[l.Path] = true
			if l.State == FoundAbsent {
				continue // an unsupported one; nothing was written there
			}
			if l.State != FoundOK || len(l.Items) != 1 {
				t.Errorf("%s: %+v", rt.Name, l)
				continue
			}
			want(t, l.Items[0], FoundOK, OwnerUnmanaged)
		}
		lay, ok := layouts[rt.Name]
		if !ok {
			continue
		}
		stated := map[string]bool{}
		for _, p := range []string{lay.skills, lay.agents, lay.hooks, lay.instructions, lay.settings, lay.registration, lay.unsupported} {
			if p != "" {
				stated[filepath.Join(home, filepath.FromSlash(p))] = true
			}
		}
		if !maps.Equal(paths, stated) {
			t.Errorf("%s locations = %v, want %v", rt.Name, paths, stated)
		}
	}
	for name := range layouts {
		runtimeOf(t, v, name)
	}
}

// A link at a component, inside one, at a location or at any directory
// above it is reported with its target, and what it points to is neither
// read nor listed.
// matrix: proceed
func TestInventoryNeverFollowsLinks(t *testing.T) {
	for name, lay := range layouts {
		t.Run(name, func(t *testing.T) {
			outside := t.TempDir()
			write(t, filepath.Join(outside, "SKILL.md"), "OUTSIDE\n")
			write(t, filepath.Join(outside, "skills", "theirs", "SKILL.md"), "OUTSIDE\n")

			t.Run("component", func(t *testing.T) {
				home := t.TempDir()
				dir := filepath.Join(home, filepath.FromSlash(lay.skills))
				link(t, outside, filepath.Join(dir, "linked"))
				link(t, filepath.Join(outside, "gone"), filepath.Join(dir, "dangling"))
				write(t, filepath.Join(dir, "partly", "SKILL.md"), "own\n")
				link(t, outside, filepath.Join(dir, "partly", "ref"))
				link(t, filepath.Join(outside, "SKILL.md"), filepath.Join(home, filepath.FromSlash(lay.instructions)))
				rt := runtimeOf(t, inventory(t, home, outside), name)
				skills := locationAt(t, rt, dir)
				for n, target := range map[string]string{"linked": outside, "dangling": filepath.Join(outside, "gone")} {
					it := itemNamed(t, skills, n)
					want(t, it, FoundLinked, OwnerUncertain)
					if it.Target != target || len(it.Files) != 0 {
						t.Errorf("%s = %+v", n, it)
					}
				}
				partly := itemNamed(t, skills, "partly")
				want(t, partly, FoundIncomplete, OwnerUncertain)
				if len(partly.Files) != 2 || partly.Files[1].State != FoundLinked || partly.Files[1].Target != outside {
					t.Errorf("partly files = %+v", partly.Files)
				}
				if l := locationAt(t, rt, filepath.Join(home, filepath.FromSlash(lay.instructions))); l.State != FoundLinked || len(l.Items) != 0 {
					t.Errorf("instructions = %+v", l)
				}
			})

			// every directory on the way to skills, the last one included
			segs := strings.Split(lay.skills, "/")
			for i := range segs {
				parent := strings.Join(segs[:i+1], "/")
				t.Run("parent "+parent, func(t *testing.T) {
					home := t.TempDir()
					real := filepath.Join(outside, "parent"+fmt.Sprint(i))
					write(t, filepath.Join(real, filepath.FromSlash(strings.Join(segs[i+1:], "/")), "theirs", "SKILL.md"), "OUTSIDE\n")
					at := filepath.Join(home, filepath.FromSlash(parent))
					link(t, real, at)
					rt := runtimeOf(t, inventory(t, home, outside), name)
					l := locationAt(t, rt, filepath.Join(home, filepath.FromSlash(lay.skills)))
					if l.State != FoundLinked || l.Link != at || l.Target != real || l.Reason == "" || len(l.Items) != 0 {
						t.Errorf("location = %+v", l)
					}
				})
			}
		})
	}
}

// swapAt is a context that calls swap at its nth check.
type swapAt struct {
	context.Context
	n    int
	swap func()
}

func (c *swapAt) Err() error {
	if c.n--; c.n == 0 {
		c.swap()
	}
	return nil
}

// A directory that becomes a link while the scan runs is not followed,
// whenever that happens.
// matrix: proceed
func TestInventoryDoesNotFollowADirectorySwappedForALink(t *testing.T) {
	for n := 1; ; n++ {
		home, outside := t.TempDir(), t.TempDir()
		skills := filepath.Join(home, ".claude", "skills")
		for _, name := range []string{"a", "b"} {
			write(t, filepath.Join(skills, name, "SKILL.md"), "mine\n")
			write(t, filepath.Join(skills, name, "sub", "x.md"), "mine\n")
			write(t, filepath.Join(outside, name, "SKILL.md"), "OUTSIDE\n")
			write(t, filepath.Join(outside, name, "sub", "x.md"), "OUTSIDE\n")
		}
		link(t, outside, filepath.Join(home, "probe")) // skips where links cannot be made
		ctx := &swapAt{context.Background(), n, func() {
			if err := os.Rename(skills, filepath.Join(home, "aside")); err != nil {
				t.Skip("cannot move a directory that is being read: ", err)
			}
			link(t, outside, skills)
		}}
		v, err := Inventory(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		if ctx.n > 0 {
			if n < 10 {
				t.Fatalf("only %d checks: the swap covered too little", n)
			}
			return // the scan was over before the swap
		}
		sum := sha256.Sum256([]byte("OUTSIDE\n"))
		if data, _ := json.Marshal(v); strings.Contains(string(data), hex.EncodeToString(sum[:])) {
			t.Fatalf("swap at check %d: the inventory read behind the link", n)
		}
	}
}

// Paths the user may not read are reported where they stand, and the
// rest of the inventory is complete.
// matrix: proceed
func TestInventoryReportsUnreadablePaths(t *testing.T) {
	needUnixModes(t)
	for name, lay := range layouts {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
			write(t, at(lay.skills+"/shut/SKILL.md"), "x\n")
			lock(t, at(lay.skills+"/shut"))
			write(t, at(lay.skills+"/partly/SKILL.md"), "x\n")
			write(t, at(lay.skills+"/partly/secret.md"), "x\n")
			lock(t, at(lay.skills+"/partly/secret.md"))
			write(t, at(lay.skills+"/partly/sub/x.md"), "x\n")
			lock(t, at(lay.skills+"/partly/sub"))
			write(t, at(lay.skills+"/good/SKILL.md"), "x\n")
			write(t, at(lay.settings), "{}\n")
			lock(t, at(lay.settings))
			if lay.agents != "" {
				if err := os.MkdirAll(at(lay.agents), 0o755); err != nil {
					t.Fatal(err)
				}
				lock(t, at(lay.agents))
			}

			rt := runtimeOf(t, inventory(t, home), name)
			skills := locationAt(t, rt, at(lay.skills))
			want(t, itemNamed(t, skills, "shut"), FoundUnreadable, OwnerUnmanaged)
			want(t, itemNamed(t, skills, "good"), FoundOK, OwnerUnmanaged)
			partly := itemNamed(t, skills, "partly")
			want(t, partly, FoundIncomplete, OwnerUnmanaged)
			var states []string
			for _, f := range partly.Files {
				states = append(states, f.Path+" "+string(f.State))
			}
			if !slices.Equal(states, []string{"SKILL.md ok", "secret.md unreadable", "sub unreadable"}) {
				t.Errorf("partly files = %v", states)
			}
			want(t, itemNamed(t, locationAt(t, rt, at(lay.settings)), filepath.Base(lay.settings)), FoundUnreadable, OwnerUnmanaged)
			if lay.agents != "" {
				if l := locationAt(t, rt, at(lay.agents)); l.State != FoundUnreadable || l.Reason == "" {
					t.Errorf("agents = %+v", l)
				}
			}
		})
	}

	t.Run("runtime directory", func(t *testing.T) {
		home := t.TempDir()
		write(t, filepath.Join(home, ".claude", "skills", "a", "SKILL.md"), "x\n")
		lock(t, filepath.Join(home, ".claude"))
		for _, l := range runtimeOf(t, inventory(t, home), "claude").Locations {
			if l.State != FoundUnreadable || l.Reason == "" {
				t.Errorf("%s = %+v", l.Path, l)
			}
		}
	})
}

// What DotCrate placed and somebody changed, deleted or replaced with a
// link is uncertain, not managed and not simply unmanaged.
func TestInventoryOwnershipIsUncertainAfterAChange(t *testing.T) {
	home := installEverything(t, "claude", layouts["claude"])
	dir := filepath.Join(home, ".claude")
	write(t, filepath.Join(dir, "agents", "helper.md"), "edited\n")
	write(t, filepath.Join(dir, "hooks", "guard", "g.sh"), "exit 1\n")
	if err := os.Remove(filepath.Join(dir, "skills", "alpha", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	rt := runtimeOf(t, inventory(t, home), "claude")
	want(t, itemNamed(t, locationAt(t, rt, filepath.Join(dir, "agents")), "helper"), FoundOK, OwnerUncertain)
	want(t, itemNamed(t, locationAt(t, rt, filepath.Join(dir, "hooks")), "guard"), FoundOK, OwnerUncertain)

	if err := os.Remove(filepath.Join(dir, "hooks", "guard", "g.sh")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "skills", "alpha", "notes.md"), "x\n")
	rt = runtimeOf(t, inventory(t, home), "claude")
	guard := itemNamed(t, locationAt(t, rt, filepath.Join(dir, "hooks")), "guard")
	want(t, guard, FoundOK, OwnerUncertain)
	if !strings.Contains(guard.OwnershipReason, "g.sh, which is gone") {
		t.Errorf("reason = %q", guard.OwnershipReason)
	}
	want(t, itemNamed(t, locationAt(t, rt, filepath.Join(dir, "skills")), "alpha"), FoundUnsupported, OwnerUncertain)
}

// A settings file is split by key: what DotCrate wrote, what it did not,
// and what changed since. Keys a runtime keeps per machine are marked,
// and no value is returned.
func TestInventorySettingsKeys(t *testing.T) {
	home := installEverything(t, "codex", layouts["codex"])
	p := filepath.Join(home, ".codex", "config.toml")
	write(t, p, read(t, p)+"model = \"SECRET-VALUE\"\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n")
	keys := func() (InventoryItem, []string) {
		v := inventory(t, home)
		if all, _ := json.Marshal(v); strings.Contains(string(all), "SECRET-VALUE") {
			t.Error("the inventory returns a settings value")
		}
		it := itemNamed(t, locationAt(t, runtimeOf(t, v, "codex"), p), "config.toml")
		var out []string
		for _, k := range it.Keys {
			out = append(out, fmt.Sprint(k.Pointer, " ", k.Ownership, " ", k.Owner, " ", k.Machine))
		}
		return it, out
	}
	it, got := keys()
	want(t, it, FoundOK, OwnerMixed)
	if w := []string{"/model unmanaged  false", "/projects unmanaged  true", "/theme managed codex false"}; !slices.Equal(got, w) {
		t.Errorf("keys = %q, want %q", got, w)
	}

	write(t, p, strings.Replace(read(t, p), "dark", "light", 1))
	it, got = keys()
	want(t, it, FoundOK, OwnerUncertain)
	if !slices.Contains(got, "/theme uncertain codex false") {
		t.Errorf("keys = %q", got)
	}

	write(t, p, "api_key = \"SECRET-VALUE\" SECRET-VALUE\n")
	it, _ = keys()
	want(t, it, FoundUnsupported, OwnerUncertain)
}

// Install records DotCrate cannot read leave every ownership uncertain;
// the inventory still lists what is there.
// matrix: proceed
func TestInventoryWithUnreadableInstallRecords(t *testing.T) {
	home := installEverything(t, "claude", layouts["claude"])
	write(t, filepath.Join(home, ".dotcrate", "state.json"), "{")
	v := inventory(t, home)
	if v.RecordsError == "" {
		t.Error("RecordsError is empty")
	}
	n := 0
	for _, l := range runtimeOf(t, v, "claude").Locations {
		for _, it := range l.Items {
			want(t, it, FoundOK, OwnerUncertain)
			n++
		}
	}
	if n != 5 {
		t.Errorf("%d items, want the skill, agent definition, hook, instructions and settings", n)
	}
}

// Two digests are equal exactly when the paths and contents are, whatever
// runtime or name holds the copy: grouping copies builds on it.
func TestInventoryDigestComparesTheWholeTree(t *testing.T) {
	home := t.TempDir()
	skill := func(dir, name, ref string) {
		write(t, filepath.Join(home, dir, "skills", name, "SKILL.md"), "same\n")
		write(t, filepath.Join(home, dir, "skills", name, "ref", "r.md"), ref)
	}
	skill(".claude", "a", "one\n")
	skill(".codex", "b", "one\n")
	skill(".codex", "a", "two\n")
	v := inventory(t, home)
	digest := func(rt, dir, name string) string {
		return itemNamed(t, locationAt(t, runtimeOf(t, v, rt), filepath.Join(home, dir, "skills")), name).Digest
	}
	one := digest("claude", ".claude", "a")
	if one == "" || one != digest("codex", ".codex", "b") || one == digest("codex", ".codex", "a") {
		t.Error("digests do not follow the content")
	}
}

func TestInventoryRefusesABadHomeAndAnEndedContext(t *testing.T) {
	if _, err := Inventory(context.Background(), "relative"); err == nil {
		t.Error("a relative home is accepted")
	}
	if _, err := Inventory(context.Background(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing home is accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Inventory(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}
