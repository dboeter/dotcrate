package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/tui"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// These tests change sources.yml by hand, as a person can. Wherever that leads,
// the next command has to lead out of it.

// lender is a git repository to borrow from. alpha has the skills alpha-a and
// alpha-b.
type lender struct{ dir, url string }

// borrowed is a config with the first skill of each of names installed. Each is
// a source of its own.
func borrowed(t *testing.T, names ...string) (cfg plan.Config, home string, from map[string]lender) {
	t.Helper()
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home, from = t.TempDir(), map[string]lender{}
	cfg = plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	if err := initRepo(cfg.RepoRoot, home); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	for _, name := range names {
		from[name] = lend(t, name)
		mustDo(t, cfg, home, "add", from[name].url, "--name", name, "--pick", name+"-a")
	}
	vettest.Approve(cfg.RepoRoot)
	mustDo(t, cfg, home, "install")
	return cfg, home, from
}

func lend(t *testing.T, name string) lender {
	t.Helper()
	dir := t.TempDir()
	for _, end := range []string{"-a", "-b"} {
		write(t, filepath.Join(dir, "skills", name+end, "SKILL.md"), skillText(name+end))
	}
	return lender{dir, gitSource(t, dir)}
}

// entry is where sources.yml has source name, and how far that is indented.
func entry(t *testing.T, doc, name string) (at int, indent string) {
	t.Helper()
	i := strings.Index(doc, "- path: "+name)
	if i < 0 {
		t.Fatalf("sources.yml has no %s:\n%s", name, doc)
	}
	at = strings.LastIndex(doc[:i], "\n") + 1
	return at, doc[at:i]
}

var commitID = regexp.MustCompile(`\b[0-9a-f]{7}\b`)

func TestUpdateNamesASourceThatItRemoves(t *testing.T) {
	cfg, home, _ := borrowed(t, "alpha", "beta")
	write(t, filepath.Join(cfg.RepoRoot, "upstream", ".DS_Store"), "x") // no source
	mustSay(t, "update with nothing to do", mustDo(t, cfg, home, "update"), "✓ All 2 sources are up to date\n")
	sources := filepath.Join(cfg.RepoRoot, "sources.yml")
	drop := func(name string) { // the last one
		doc := read(t, sources)
		at, _ := entry(t, doc, name)
		write(t, sources, doc[:at])
	}
	drop("beta")
	heads := map[string]string{"status": "! 1 error needs attention", "check": "✗ 1 error", "install": "✗ Nothing installed, 1 error to fix first", "install --dry-run": "✗ Install would stop, 1 error to fix first"}
	for args, head := range heads {
		mustSay(t, args, outputOf(cfg, home, strings.Fields(args)...), head+"\n\n  ✗ beta   named in upstream/ and dotcrate.lock but missing from sources.yml\n\n→ dotcrate update   removes beta, and updates the rest\n")
	}
	mustSay(t, "update", commitID.ReplaceAllString(mustDo(t, cfg, home, "update", "--note", "too long"), "COMMIT"), `✓ Removed beta

  beta   no longer in sources.yml, was at COMMIT
  - skills/beta-a

  ! The history has no entry for that, so your reason is not kept

→ dotcrate install
`)
	mustDo(t, cfg, home, "install")
	if out := mustDo(t, cfg, home, "history", "beta"); !strings.HasSuffix(out, "\n  ! beta is no longer in sources.yml\n") || strings.Contains(out, "git pull") {
		t.Errorf("history beta says\n%s", out)
	}

	// an update cannot remove the last one: vendir takes no config without a source
	drop("alpha")
	for args, head := range heads {
		mustSay(t, args+" without a source", outputOf(cfg, home, strings.Fields(args)...), head+"\n\n  ✗ sources.yml   names no source, but alpha is left; add it there again, or delete upstream/ and dotcrate.lock\n")
	}
	mustSay(t, "update without a source", mustDo(t, cfg, home, "update"), "✓ No sources to update yet\n→ dotcrate check   says what stops the install\n")
	mustSay(t, "history without a source", mustDo(t, cfg, home, "history"), "Your config has no sources\n→ dotcrate check   says what stops the install\n")
}

// An add syncs every source, so it takes one out as well.
func TestAddNamesASourceThatItRemoves(t *testing.T) {
	const want = `, removed beta   main @ COMMIT

  + skills/alpha-b   alpha

  beta   no longer in sources.yml, was at COMMIT
  - skills/beta-a

→ dotcrate review
`
	drop := func(cfg plan.Config) {
		sources := filepath.Join(cfg.RepoRoot, "sources.yml")
		doc := read(t, sources)
		at, _ := entry(t, doc, "beta")
		write(t, sources, doc[:at])
	}
	cfg, home, from := borrowed(t, "alpha", "beta")
	drop(cfg)
	out := commitID.ReplaceAllString(mustDo(t, cfg, home, "add", from["alpha"].url, "--pick", "alpha-b"), "COMMIT")
	if head := "✓ Added 1 component from "; !strings.HasPrefix(out, head) || !strings.HasSuffix(out, want) {
		t.Errorf("add says\n%s", out)
	}

	cfg, home, from = borrowed(t, "alpha", "beta")
	drop(cfg)
	t.Cleanup(func() { runAdd = tui.RunAdd })
	runAdd = func(f tui.Facade, _ tui.Options, url, ref, name string) error { // the picker
		b, err := f.Browse(t.Context(), url, ref)
		if err == nil {
			_, err = f.Add(t.Context(), b, name, []string{"skills/alpha-b"})
		}
		return err
	}
	inv, err := route([]string{"add", from["alpha"].url, "-v"}, true)
	if err != nil {
		t.Fatal(err)
	}
	s, err := inv.on(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	whole := regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	mustSay(t, "add by the picker", whole.ReplaceAllString(seen(s), "COMMIT"), `✓ Added 1 component, removed beta

  + skills/alpha-b   alpha
      + upstream/alpha/skills/alpha-b/SKILL.md

  beta   no longer in sources.yml, was at COMMIT
  - skills/beta-a
      - upstream/beta/skills/beta-a/SKILL.md

→ dotcrate review
`)
}

// One update can move a source and remove another. -v adds each file of both.
func TestUpdateNamesWhatMovesAndWhatGoes(t *testing.T) {
	cfg, home, from := borrowed(t, "alpha", "beta")
	sources := filepath.Join(cfg.RepoRoot, "sources.yml")
	doc := read(t, sources)
	at, _ := entry(t, doc, "beta")
	write(t, sources, doc[:at])
	write(t, filepath.Join(from["alpha"].dir, "skills", "alpha-a", "SKILL.md"), skillText("alpha-a")+"More.\n")
	gitSource(t, from["alpha"].dir)
	whole := regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	mustSay(t, "update -v", whole.ReplaceAllString(mustDo(t, cfg, home, "update", "-v"), "COMMIT"), `✓ Updated 1 source, removed beta

  alpha   COMMIT → COMMIT
  ~ skills/alpha-a
      ~ upstream/alpha/skills/alpha-a/SKILL.md

  beta    no longer in sources.yml, was at COMMIT
  - skills/beta-a
      - upstream/beta/skills/beta-a/SKILL.md

→ dotcrate review
`)
}

// A long list is counted. The history names each component that moved, but it has
// no entry for a source that went.
func TestUpdateCountsWhatGoesWithASource(t *testing.T) {
	cfg := plan.Config{RepoRoot: t.TempDir()}
	const doc = "directories:\n  - path: upstream\n    contents:\n      - path: "
	write(t, filepath.Join(cfg.RepoRoot, "sources.yml"), doc+"alpha\n")
	write(t, manifest.LockPath(cfg.RepoRoot), doc+"beta\n        git: {sha: 0123456789}\n")
	for i := range foldAbove + 1 {
		name := fmt.Sprintf("s%02d", i)
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "beta", "skills", name, "SKILL.md"), skillText(name))
	}
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "tmp", "x"), "x") // which never was a source
	mustSay(t, "update", seen(updated("", []string{"alpha"}, undeclared(cfg, false), &history.Recorder{}, nil, false)),
		"✓ Removed beta and tmp\n\n  beta   no longer in sources.yml, was at 0123456\n  - 16 skills\n\n  tmp    not in sources.yml\n")
	if out := seen(updated("", []string{"alpha"}, undeclared(cfg, true), &history.Recorder{}, nil, true)); strings.Count(out, "\n  - skills/s") != foldAbove+1 {
		t.Errorf("update -v says\n%s", out)
	}
}

// What is no git repository has no commit, but the lock needs an entry for it
// as well. An update writes that, also when no commit moved.
func TestASourceThatIsNoRepositoryNeedsOneUpdate(t *testing.T) {
	cfg, home, _ := borrowed(t, "alpha")
	sources, lock := filepath.Join(cfg.RepoRoot, "sources.yml"), filepath.Join(cfg.RepoRoot, "dotcrate.lock")
	doc, locked := read(t, sources), read(t, lock)
	_, indent := entry(t, doc, "alpha")
	var kit string
	for _, l := range strings.Split("- path: kit\n  inline:\n    paths:\n      skills/k/SKILL.md: |\n        "+strings.ReplaceAll(strings.TrimSpace(skillText("k")), "\n", "\n        "), "\n") {
		kit += indent + l + "\n"
	}
	write(t, sources, doc+kit)
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, kit has no pin yet\n→ dotcrate update\n")
	mustSay(t, "update", mustDo(t, cfg, home, "update"), "✓ Updated 1 of 2 sources\n\n  kit   at no version\n  + skills/k\n\n→ dotcrate review\n")
	mustSay(t, "a second update", mustDo(t, cfg, home, "update"), "✓ All 2 sources are up to date\n→ dotcrate review\n")
	vettest.Approve(cfg.RepoRoot)
	mustSay(t, "install after it", mustDo(t, cfg, home, "install"), "✓ Installed, 1 component changed\n\n  + skills/k   claude\n")
	mustHave(t, "an add next to it", mustDo(t, cfg, home, "add", lend(t, "beta").url, "--name", "beta", "--pick", "beta-a"), "✓ Added 1 component from ")
	mustSay(t, "add kit", outputOf(cfg, home, "add", "kit"), "✗ source kit has no git URL\n")

	write(t, sources, doc)
	mustSay(t, "update without it", commitID.ReplaceAllString(mustDo(t, cfg, home, "update"), "COMMIT"), "✓ Removed beta and kit\n\n"+
		"  beta   no longer in sources.yml, was at COMMIT\n  - skills/beta-a\n\n  kit    no longer in sources.yml\n  - skills/k\n\n→ dotcrate install\n")
	if got := read(t, lock); strings.Contains(got, "kit") || strings.Count(got, "path: ") != strings.Count(locked, "path: ") {
		t.Errorf("the lock still has more than alpha:\n%s", got)
	}

	// on a second computer upstream/ has nothing of it
	write(t, sources, doc+kit)
	mustDo(t, cfg, home, "update")
	if err := os.Rename(filepath.Join(cfg.RepoRoot, "upstream", "kit"), filepath.Join(t.TempDir(), "kit")); err != nil {
		t.Fatal(err)
	}
	write(t, sources, doc)
	mustSay(t, "update without its files", mustDo(t, cfg, home, "update"), "✓ Removed kit\n\n  kit   no longer in sources.yml\n\n→ dotcrate install\n")
}

// vendir takes "alpha/" for "alpha" and "./upstream/" for "upstream", and so does
// every command.
func TestASlashAfterThePathOfASource(t *testing.T) {
	cfg, home, from := borrowed(t, "alpha")
	sources := filepath.Join(cfg.RepoRoot, "sources.yml")
	const dir, path = "- path: ./upstream/\n", "- path: alpha/\n"
	write(t, sources, strings.NewReplacer("- path: upstream\n", dir, "- path: alpha\n", path).Replace(read(t, sources)))
	mustSay(t, "status", mustDo(t, cfg, home, "status"), "✓ 1 component installed, nothing to do\n\n  claude   1 skill\n")
	mustSay(t, "update", mustDo(t, cfg, home, "update"), "✓ Your source is up to date\n")
	mustSay(t, "update alpha", mustDo(t, cfg, home, "update", "alpha"), "✓ alpha is up to date\n")
	mustHave(t, "add alpha", mustDo(t, cfg, home, "add", "alpha"), "\n    skills/alpha-b   ", "\n→ dotcrate add alpha --pick alpha-b\n")
	mustHave(t, "more of alpha", mustDo(t, cfg, home, "add", from["alpha"].url, "--pick", "alpha-b"), "✓ Added 1 component from ", "\n  + skills/alpha-b   alpha\n")
	write(t, filepath.Join(from["alpha"].dir, "skills", "alpha-a", "SKILL.md"), skillText("alpha-a")+"More.\n")
	gitSource(t, from["alpha"].dir)
	mustHave(t, "an update that moves it", commitID.ReplaceAllString(mustDo(t, cfg, home, "update"), "COMMIT"), "✓ Updated 1 source\n\n  alpha   COMMIT → COMMIT\n  ~ skills/alpha-a\n")
	if out := mustDo(t, cfg, home, "history"); !regexp.MustCompile(`alpha +[0-9a-f]{7} → [0-9a-f]{7}\n`).MatchString(out) {
		t.Errorf("history lacks the commits of the update:\n%s", out)
	}
	if got := read(t, sources); !strings.Contains(got, dir) || !strings.Contains(got, path) {
		t.Errorf("sources.yml lost its own spelling:\n%s", got)
	}
}
