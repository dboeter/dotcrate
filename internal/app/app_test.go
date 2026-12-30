package app

import (
	"errors"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const installYML = `# install.yml — kept by the facade
runtimes:
  claude:
    skills: all # every skill
    agents: all
  codex:
    skills: all
`

// fixture is a hermetic config: two own skills, one own agent
// definition, one vendored skill, coherent manifests, nothing installed.
func fixture(t *testing.T) (repo, home string) {
	t.Helper()
	home = t.TempDir()
	repo = filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	for _, name := range []string{"alpha", "beta"} {
		write(t, filepath.Join(repo, "skills", name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: "+name+" skill for tests\n---\n\n# "+name+"\n")
	}
	write(t, filepath.Join(repo, "agents", "helper.md"), "---\nname: helper\ndescription: helper agent for tests\n---\n\n# Helper\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md"),
		"---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# Gamma\n")
	write(t, filepath.Join(repo, "sources.yml"), `# sources header
apiVersion: vendir.k14s.io/v1alpha1
kind: Config
directories:
  - path: upstream
    contents:
      - path: src-a
        git:
          url: https://example.com/a
          ref: v1 # pinned on purpose
`)
	write(t, filepath.Join(repo, "dotcrate.lock"), `apiVersion: vendir.k14s.io/v1alpha1
kind: LockConfig
directories:
  - path: upstream
    contents:
      - path: src-a
        git:
          sha: aaaa
`)
	write(t, filepath.Join(repo, "install.yml"), installYML)
	vettest.Approve(repo)
	return repo, home
}

func load(t *testing.T, repo, home string) *Session {
	t.Helper()
	s, err := Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func component(t *testing.T, s *Session, typ ComponentType, installed string) ComponentView {
	t.Helper()
	for _, c := range s.Components() {
		if c.Type == typ && c.Installed == installed {
			return c
		}
	}
	t.Fatalf("no %s %q", typ, installed)
	return ComponentView{}
}

func destinations(s *Session, owner string) []string {
	var out []string
	for _, r := range s.Records() {
		if r.Owner == owner {
			out = append(out, r.Destination)
		}
	}
	return out
}

func TestComponentsShowPerRuntimeState(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if len(s.Findings()) != 0 {
		t.Fatalf("clean fixture has findings: %v", s.Findings())
	}
	helper := component(t, s, Agents, "helper")
	if helper.Runtimes["claude"] != Included || helper.Runtimes["codex"] != NotSelected || helper.Runtimes["pi"] != Unsupported {
		t.Fatalf("helper states %v", helper.Runtimes)
	}
	gamma := component(t, s, Skills, "gamma")
	if gamma.Origin != "src-a" || gamma.Runtimes["codex"] != Included || gamma.Runtimes["antigravity"] != NotSelected {
		t.Fatalf("gamma %+v", gamma)
	}
	if gamma.Preview != filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md") {
		t.Fatalf("gamma preview %s", gamma.Preview)
	}
}

func TestToggleStagesExcludeAndSaveKeepsComments(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	before := len(destinations(s, "codex"))
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	if got := len(destinations(s, "codex")); got != before-1 {
		t.Fatalf("codex plans %d records after excluding beta, want %d", got, before-1)
	}
	if component(t, s, Skills, "beta").Runtimes["codex"] != Excluded {
		t.Fatal("beta should read excluded on codex")
	}
	if !slices.Equal(s.Dirty(), []string{"install.yml"}) {
		t.Fatalf("dirty = %v", s.Dirty())
	}
	if read(t, filepath.Join(repo, "install.yml")) != installYML {
		t.Fatal("staging wrote install.yml")
	}
	pending, err := s.Pending()
	if err != nil || len(pending) != 1 || !strings.Contains(pending[0].Unified(1), "+      exclude: [beta]") {
		t.Fatalf("pending diff %v, err %v", pending, err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(repo, "install.yml"))
	if !strings.Contains(got, "# install.yml — kept by the facade\n") || !strings.Contains(got, "skills: all # every skill\n") ||
		!strings.Contains(got, "  codex:\n    skills:\n      all: true\n      exclude: [beta]\n") {
		t.Fatalf("saved install.yml:\n%s", got)
	}
	if len(s.Dirty()) != 0 {
		t.Fatalf("still dirty after save: %v", s.Dirty())
	}

	// re-including the last excluded skill writes the scalar back
	if _, err := s.Toggle("codex", Skills, "beta", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "install.yml")); got != strings.TrimSuffix(installYML, "") {
		t.Fatalf("round trip changed install.yml:\n%s", got)
	}
}

// Excluding the last component under "all" has no legal "all" form
// (an exclude covering everything fails the plan), so Toggle refuses
// rather than silently switching the runtime to a literal list.
// matrix: block
func TestToggleLastOffUnderAllIsRefused(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	for _, name := range []string{"alpha", "beta"} {
		if _, err := s.Toggle("codex", Skills, name, false); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.Toggle("codex", Skills, "gamma", false)
	if err == nil || !strings.Contains(err.Error(), "codex") || !strings.Contains(err.Error(), "SetList") {
		t.Fatalf("err = %v, want a refusal naming codex and SetList", err)
	}
	if l := runtime(t, s, "codex").Lists[Skills]; l.Mode != "all" || !slices.Equal(l.Exclude, []string{"alpha", "beta"}) {
		t.Fatalf("refused toggle changed the list to %+v", l)
	}
	// selecting none is explicit; toggling on from a literal list then
	// inserts in sorted position
	if _, err := s.SetList("codex", Skills, []string{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gamma", "alpha"} {
		if _, err := s.Toggle("codex", Skills, name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "install.yml")); !strings.Contains(got, "  codex:\n    skills: [alpha, gamma]\n") {
		t.Fatalf("saved:\n%s", got)
	}
}

// An "all" that leaves out every installed component selects nothing
// and fails the plan, so SetExclude refuses it as Toggle does.
func TestSetExcludeCoveringEverythingIsRefused(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	before := runtime(t, s, "codex").Lists[Skills]
	_, err := s.SetExclude("codex", Skills, []string{"alpha", "beta", "gamma"})
	if err == nil || !strings.Contains(err.Error(), "codex") || !strings.Contains(err.Error(), "SetList") {
		t.Fatalf("err = %v, want a refusal naming codex and SetList", err)
	}
	if l := runtime(t, s, "codex").Lists[Skills]; l.Mode != before.Mode || !slices.Equal(l.Exclude, before.Exclude) || !slices.Equal(l.Names, before.Names) {
		t.Fatalf("refused SetExclude changed the list to %+v", l)
	}
	if _, err := s.SetExclude("codex", Skills, []string{"alpha", "beta"}); err != nil {
		t.Fatalf("leaving out all but one: %v", err)
	}
}

func runtime(t *testing.T, s *Session, name string) RuntimeView {
	t.Helper()
	for _, rt := range s.Runtimes() {
		if rt.Name == name {
			return rt
		}
	}
	t.Fatalf("no runtime %q", name)
	return RuntimeView{}
}

// matrix: block
func TestToggleUnsupportedTypeIsRefused(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "install.yml"), installYML+"  pi:\n    skills: all\n")
	s := load(t, repo, home)
	_, err := s.Toggle("pi", Agents, "helper", true)
	if err == nil || !strings.Contains(err.Error(), "pi") || !strings.Contains(err.Error(), "agent definition") {
		t.Fatalf("err = %v, want a refusal naming pi and agent definitions", err)
	}
	if len(s.Dirty()) != 0 {
		t.Fatal("refused toggle staged an edit")
	}
	if _, err := s.Toggle("codex", Skills, "nope", false); err == nil {
		t.Fatal("unknown component must be refused")
	}
	if _, err := s.Toggle("nope", Skills, "alpha", false); err == nil {
		t.Fatal("unknown runtime must be refused")
	}
}

func TestSetOverrideRenamesReferences(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [gamma, alpha]\n  codex:\n    skills:\n      all: true\n      exclude: [gamma]\n")
	s := load(t, repo, home)
	if _, err := s.SetOverride("src-a/gamma", "gamma-v"); err != nil {
		t.Fatal(err)
	}
	if len(s.Findings()) != 0 {
		t.Fatalf("rename left findings: %v", s.Findings())
	}
	if c := component(t, s, Skills, "gamma-v"); c.Runtimes["claude"] != Included || c.Runtimes["codex"] != Excluded {
		t.Fatalf("renamed gamma states %v", c.Runtimes)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(repo, "install.yml"))
	for _, want := range []string{"skills: [gamma-v, alpha]", "exclude: [gamma-v]", "src-a/gamma: gamma-v"} {
		if !strings.Contains(got, want) {
			t.Fatalf("saved install.yml lacks %q:\n%s", want, got)
		}
	}
	// renaming back to the shipped name removes the override
	if _, err := s.SetOverride("src-a/gamma", "gamma"); err != nil {
		t.Fatal(err)
	}
	if len(s.Overrides()) != 0 {
		t.Fatalf("overrides %v, want none", s.Overrides())
	}
	if _, err := s.SetOverride("src-a/nope", "x"); err == nil {
		t.Fatal("override key matching nothing must be refused")
	}
}

// matrix: block
func TestSetOverrideRefusesUnsafeNameAndRepairsOne(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	for _, name := range []string{"../agents/evil", "a: b", "true"} {
		if _, err := s.SetOverride("src-a/gamma", name); err == nil {
			t.Fatalf("override to %q must be refused", name)
		}
	}
	if len(s.Overrides()) != 0 || len(s.Dirty()) != 0 {
		t.Fatalf("a refused override was staged: %v", s.Overrides())
	}
	// A saved config that already holds such an override does not plan;
	// removing the override is the repair and must stay possible.
	write(t, filepath.Join(repo, "install.yml"), "overrides:\n  src-a/gamma: \"a: b\"\nruntimes:\n  claude:\n    skills: all\n")
	s = load(t, repo, home)
	if s.PlanError() == "" {
		t.Fatal("a saved unsafe override must fail the plan")
	}
	if _, err := s.SetOverride("src-a/gamma", ""); err != nil {
		t.Fatal(err)
	}
	if len(s.Overrides()) != 0 || s.PlanError() != "" {
		t.Fatalf("after the repair: overrides %v, plan error %q", s.Overrides(), s.PlanError())
	}
}

func TestStagedEditFindingsShowBeforeSave(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "skills", "gamma", "SKILL.md"), "---\nname: gamma\ndescription: own gamma\n---\n")
	write(t, filepath.Join(repo, "install.yml"), "overrides:\n  src-a/gamma: gamma-v\nruntimes:\n  claude:\n    skills: all\n")
	s := load(t, repo, home)
	if len(s.Findings()) != 0 {
		t.Fatalf("findings %v", s.Findings())
	}
	if _, err := s.SetOverride("src-a/gamma", ""); err != nil {
		t.Fatal(err)
	}
	var gates []string
	for _, f := range s.Findings() {
		gates = append(gates, f.Gate+"/"+f.Level)
	}
	if !slices.Contains(gates, "collision/error") {
		t.Fatalf("dropping the override should surface the collision, got %v", gates)
	}
}

// matrix: block
func TestSaveRefusesWhenManifestChangedOnDisk(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), installYML+"# edited elsewhere\n")
	if err := s.Save(); !errors.Is(err, ErrChangedOnDisk) {
		t.Fatalf("err = %v, want ErrChangedOnDisk", err)
	}
	if got := read(t, filepath.Join(repo, "install.yml")); got != installYML+"# edited elsewhere\n" {
		t.Fatal("refused save overwrote the edit")
	}
	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	if len(s.Dirty()) != 0 {
		t.Fatal("discard left staged edits")
	}
}

// matrix: block
func TestRunRefusesWhileEditsAreUnsaved(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"update", "check", "install", "uninstall"} {
		if _, err := s.Run(verb); !errors.Is(err, ErrUnsaved) {
			t.Fatalf("%s: err = %v, want ErrUnsaved", verb, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); err == nil {
		t.Fatal("a refused run wrote into home")
	}
}

func TestRunInstallThenDiffAndBackups(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	rep, err := s.Run("install")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed {
		t.Fatalf("install report failed: %+v", rep)
	}
	for _, v := range s.Status() {
		if v.Code != "OK" {
			t.Fatalf("after install: %+v", v)
		}
	}
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	write(t, dest, "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	var drifted *VerdictView
	for _, v := range s.Status() {
		if v.Destination == dest {
			drifted = &v
		}
	}
	if drifted == nil || drifted.Code != "DRIFTED" || drifted.Origin != "own" || drifted.Component != "alpha" {
		t.Fatalf("verdict %+v", drifted)
	}
	d, err := s.Diff(dest)
	if err != nil {
		t.Fatal(err)
	}
	if u := d.Unified(0); !strings.Contains(u, "-# alpha, edited") || !strings.Contains(u, "+# alpha") {
		t.Fatalf("diff installed → rendered:\n%s", u)
	}

	if _, err := s.Run("install"); err != nil { // backs up the drifted file
		t.Fatal(err)
	}
	gens, err := s.Backups(dest)
	if err != nil || len(gens) != 1 {
		t.Fatalf("backups %v, err %v", gens, err)
	}
	bd, err := s.BackupDiff(dest, gens[0])
	if err != nil {
		t.Fatal(err)
	}
	if u := bd.Unified(0); !strings.Contains(u, "-# alpha, edited") {
		t.Fatalf("backup → installed:\n%s", u)
	}
	if _, err := s.BackupDiff(dest, "../../state.json"); err == nil {
		t.Fatal("a generation outside the destination's backups must be refused")
	}

	rep, err = s.Run("uninstall")
	if err != nil || rep.Failed {
		t.Fatalf("uninstall %+v, err %v", rep, err)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("uninstall left the skill")
	}
}

func TestRunCheckReportsFindings(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "no frontmatter\n")
	s := load(t, repo, home)
	rep, err := s.Run("check")
	if err == nil || !rep.Failed || len(rep.Findings) == 0 || rep.Findings[0].Gate != "structural" {
		t.Fatalf("check report %+v, err %v", rep, err)
	}
}

func TestUpstreamDiffAgainstLatestSnapshot(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	d, err := s.UpstreamDiff("src-a")
	if err != nil {
		t.Fatal(err)
	}
	if d.Old != "" || len(d.Files) != 1 || d.Files[0].Change != "added" {
		t.Fatalf("without a snapshot everything reads added: %+v", d)
	}
	snap := filepath.Join(core.SnapshotDir(home, repo), "src-a", "20261101T000000.000000000_aaaa")
	write(t, filepath.Join(snap, "skills", "gamma", "SKILL.md"), "---\nname: gamma\ndescription: old gamma\n---\n\n# Gamma\n")
	write(t, filepath.Join(snap, "skills", "gone", "SKILL.md"), "bye\n")
	d, err = s.UpstreamDiff("src-a")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range d.Files {
		got = append(got, f.Change+"|"+f.Path)
	}
	if want := []string{"changed|skills/gamma/SKILL.md", "removed|skills/gone/SKILL.md"}; !slices.Equal(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	if !strings.Contains(d.Files[0].Unified(0), "-description: old gamma\n+description: gamma skill for tests") {
		t.Fatalf("diff:\n%s", d.Files[0].Unified(0))
	}
	if _, err := s.UpstreamDiff("../etc"); err == nil {
		t.Fatal("unknown source must be refused")
	}
}

func TestSetRefStagesSourcesYML(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if err := s.SetRef("nope", "v2"); err == nil {
		t.Fatal("unknown source must be refused")
	}
	if err := s.SetRef("src-a", "v2"); err != nil {
		t.Fatal(err)
	}
	if src := s.Sources()[0]; src.Ref != "v1" || src.StagedRef != "v2" || src.Pin != "aaaa" {
		t.Fatalf("source view %+v", src)
	}
	if !slices.Equal(s.Dirty(), []string{"sources.yml"}) {
		t.Fatalf("dirty %v", s.Dirty())
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "sources.yml")); !strings.Contains(got, "ref: v2 # pinned on purpose") || !strings.HasPrefix(got, "# sources header\n") {
		t.Fatalf("sources.yml:\n%s", got)
	}
	// setting the saved ref again is no edit
	if err := s.SetRef("src-a", "v2"); err != nil || len(s.Dirty()) != 0 {
		t.Fatalf("dirty %v, err %v", s.Dirty(), err)
	}
}

func TestLoadFailsWhileAFetchHoldsTheRepoLock(t *testing.T) {
	repo, home := fixture(t)
	release, err := flock.Acquire(core.RepoLockPath(home, repo))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := Load(repo, home); !errors.Is(err, ErrLocked) {
		t.Fatalf("err = %v, want ErrLocked", err)
	}
}

// The session holds no lock between calls, so another dotcrate can write
// while the facade is idle.
func TestIdleSessionHoldsNoLock(t *testing.T) {
	repo, home := fixture(t)
	_ = load(t, repo, home)
	release, err := flock.Acquire(core.RepoLockPath(home, repo))
	if err != nil {
		t.Fatalf("idle session holds the repo lock: %v", err)
	}
	release()
}

// Toggling a name on in a literal list kept in a hand-chosen (plan)
// order appends it instead of binary-searching an unsorted list.
func TestToggleOnUnsortedListAppends(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.SetList("codex", Skills, []string{"gamma", "beta"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Toggle("codex", Skills, "alpha", true); err != nil {
		t.Fatal(err)
	}
	for _, rt := range s.Runtimes() {
		if rt.Name == "codex" {
			if got := rt.Lists[Skills].Names; !slices.Equal(got, []string{"gamma", "beta", "alpha"}) {
				t.Fatalf("codex skills %v, want the order kept and alpha appended", got)
			}
		}
	}
}

// staleOverride writes an install.yml whose override names a component
// no longer discovered (a fetch dropped it), so the draft cannot
// resolve; own/alpha is renamed to bar and listed under that name.
func staleOverride(t *testing.T, repo string) {
	t.Helper()
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [bar, beta]\noverrides:\n  own/alpha: bar\n  src-a/old: x\n")
}

// A stale override matches no discovered component, yet the facade must
// be able to remove it: it is exactly what makes the config fail.
func TestStaleOverrideCanBeRemoved(t *testing.T) {
	repo, home := fixture(t)
	staleOverride(t, repo)
	s := load(t, repo, home)
	if s.PlanError() == "" {
		t.Fatal("stale override composed")
	}
	if _, err := s.SetOverride("src-a/old", ""); err != nil {
		t.Fatalf("removing the stale override: %v", err)
	}
	if s.PlanError() != "" || len(s.Overrides()) != 1 {
		t.Fatalf("plan error %q, overrides %v; want it composing with own/alpha only", s.PlanError(), s.Overrides())
	}
	if _, err := s.SetOverride("src-a/nope", ""); err == nil {
		t.Fatal("removing an override that is not staged must be refused")
	}
}

// SetOverride follows the component's current installed name from the
// draft's overrides, not the shipped-name fallback a failed resolve
// leaves behind.
func TestSetOverrideRenamesFromDraftOverrides(t *testing.T) {
	repo, home := fixture(t)
	staleOverride(t, repo)
	s := load(t, repo, home)
	if _, err := s.SetOverride("own/alpha", "baz"); err != nil {
		t.Fatal(err)
	}
	if got := runtime(t, s, "claude").Lists[Skills].Names; !slices.Equal(got, []string{"baz", "beta"}) {
		t.Fatalf("claude skills %v, want [baz beta]", got)
	}
}

// When another component of the type already uses the old installed
// name, a reference to it is ambiguous and is left alone.
func TestSetOverrideLeavesSharedNameReferences(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha]\noverrides:\n  src-a/gamma: alpha\n")
	s := load(t, repo, home)
	if _, err := s.SetOverride("own/alpha", "alpha2"); err != nil {
		t.Fatal(err)
	}
	if got := runtime(t, s, "claude").Lists[Skills].Names; !slices.Equal(got, []string{"alpha"}) {
		t.Fatalf("claude skills %v, want [alpha] (now src-a/gamma)", got)
	}
}

// The skill index renders from the staged overrides, as every other
// record does, so its diff shows what install writes after Save.
func TestSkillIndexDiffFollowsStagedOverride(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.SetOverride("src-a/gamma", "gamma-v"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Diff(filepath.Join(core.StateDir(home), "skill-index.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Unified(3); !strings.Contains(got, "+gamma-v src-a/gamma") {
		t.Fatalf("skill index diff ignores the staged override:\n%s", got)
	}
}

// Save writes through a symlinked manifest and keeps the file's mode.
func TestSaveKeepsSymlinkAndMode(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	repo, home := fixture(t)
	target := filepath.Join(home, "dotfiles", "install.yml")
	write(t, target, installYML)
	if err := os.Chmod(target, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(repo, "install.yml")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("install.yml is no longer a symlink (%v)", err)
	}
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("target mode %v, want 0600", fi.Mode().Perm())
	}
	if !strings.Contains(read(t, target), "exclude: [beta]") {
		t.Fatalf("target lacks the edit:\n%s", read(t, target))
	}
}

// Content gates read component files, which only change on disk: an
// edit reuses their findings, and Refresh re-reads them.
func TestEditsReuseContentFindingsUntilRefresh(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "no frontmatter\n")
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	if len(s.Findings()) != 0 {
		t.Fatalf("an edit re-ran the content gates: %v", s.Findings())
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(s.Findings(), func(f FindingView) bool { return strings.Contains(f.Path, "alpha") }) {
		t.Fatalf("refresh missed the broken skill: %v", s.Findings())
	}
}

// A saved selection of a type the runtime cannot place fails the plan;
// clearing it is the repair, so SetList allows a list that selects
// nothing while still refusing any that selects something.
func TestUnsupportedSelectionCanBeCleared(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "install.yml"), installYML+"  pi:\n    skills: all\n    agents: all\n")
	s := load(t, repo, home)
	if s.PlanError() == "" {
		t.Fatal("pi agents: all composed")
	}
	if _, err := s.SetList("pi", Agents, []string{"helper"}); err == nil {
		t.Fatal("selecting an unsupported type must be refused")
	}
	if _, err := s.SetExclude("pi", Agents, nil); err == nil {
		t.Fatal("selecting all of an unsupported type must be refused")
	}
	if _, err := s.SetList("pi", Agents, nil); err != nil {
		t.Fatalf("clearing the unsupported selection: %v", err)
	}
	if s.PlanError() != "" {
		t.Fatalf("still fails: %s", s.PlanError())
	}
}

func TestRevertAfterPartialSaveKeepsSavedInstall(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRef("src-a", "v2"); err != nil {
		t.Fatal(err)
	}

	orig := atomicWrite
	t.Cleanup(func() { atomicWrite = orig })
	atomicWrite = func(path string, data []byte) error {
		if filepath.Base(path) == "sources.yml" {
			return errors.New("injected sources.yml write failure")
		}
		return orig(path, data)
	}

	if err := s.Save(); err == nil {
		t.Fatal("Save succeeded despite injected sources.yml error")
	}
	s.Revert()

	if len(s.Dirty()) != 0 {
		t.Fatalf("dirty after Revert = %v, want empty", s.Dirty())
	}
	for _, c := range s.Components() {
		if c.Name == "beta" && c.Runtimes["codex"] != Excluded {
			t.Fatalf("beta on codex = %q after Revert, want %q (saved install.yml)", c.Runtimes["codex"], Excluded)
		}
	}
	if srcs := s.Sources(); srcs[0].Ref != "v1" || srcs[0].StagedRef != "" {
		t.Fatalf("sources after Revert = %+v, want ref v1 with no staged ref", srcs[0])
	}

	// Restoring writes and saving a subsequent edit must preserve the already-saved install.yml.
	atomicWrite = orig
	if err := s.SetRef("src-a", "v3"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatalf("follow-up Save failed: %v", err)
	}
	if got := read(t, filepath.Join(repo, "install.yml")); !strings.Contains(got, "exclude: [beta]") {
		t.Fatalf("follow-up Save overwrote saved install.yml with stale state:\n%s", got)
	}
}

// Diagnose returns the plan's error and not its text, in which nothing tells a
// path from the rest.
func TestDiagnoseReturnsThePlanError(t *testing.T) {
	want := &fs.PathError{Op: "open", Path: "/c/a\nb", Err: fs.ErrPermission}
	if _, err := (&Session{planErr: want}).Diagnose(); !errors.Is(err, want) {
		t.Errorf("got %v", err)
	}
}

// An error can quote the name of a component or a path in it. A line break in
// that name does not start a line of its own.
func TestErrorsKeepAComponentNameOnOneLine(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs a line break in a file name")
	}
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "skills", "a\nb", "SKILL.md"), "---\nname: \"a\\nb\"\ndescription: d\n---\n")
	s := load(t, repo, home)
	b := BrowseView{Candidates: []CandidateView{{Type: Skills, Name: "a\nb", Path: "skills/a\nb", Vendored: "src"}}}
	_, override := s.SetOverride("own/a\nb", "x y")
	_, own := s.Vet("own/a\nb")
	_, unknown := s.Vet("src-a/a\nb")
	_, vendored := s.PlanAdd(b, "new", []string{"skills/a\nb"})
	_, noCandidate := s.PlanAdd(b, "new", []string{"agents/a\nb"})
	_, dir := s.File("skills/a\nb")
	if err := os.Symlink(home, filepath.Join(repo, "skills", "a\nb", "out")); err != nil {
		t.Fatal(err)
	}
	_, outside := s.File("skills/a\nb/out")
	for name, err := range map[string]error{
		"override": override, "own": own, "unknown": unknown, "vendored": vendored, "no candidate": noCandidate,
		"a directory": dir, "outside": outside,
	} {
		if err == nil || !strings.Contains(err.Error(), `/a\nb`) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
