package main

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/tui"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

func TestParseAdd(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want addArgs
		ok   bool
	}{
		{[]string{"https://x/a"}, addArgs{url: "https://x/a"}, true},
		{[]string{"https://x/a", "-v"}, addArgs{url: "https://x/a", verbose: true}, true},
		{[]string{"https://x/a", "--ref", "v1", "--pick", "skills/a, b"}, addArgs{url: "https://x/a", ref: "v1", picks: []string{"skills/a", "b"}}, true},
		{[]string{"--name", "acme", "https://x/a"}, addArgs{url: "https://x/a", name: "acme"}, true},
		{[]string{}, addArgs{}, true},
		{[]string{"--pick", "a"}, addArgs{}, false},
		{[]string{"a", "b"}, addArgs{}, false},
		{[]string{"https://x/a", "--bogus"}, addArgs{}, false},
	} {
		got, err := readAddArgs(tc.args)
		if (err == nil) != tc.ok || (tc.ok && !reflect.DeepEqual(got, tc.want)) {
			t.Errorf("readAddArgs(%q) = %+v, %v; want %+v ok=%v", tc.args, got, err, tc.want, tc.ok)
		}
	}
	for args, want := range map[string]string{
		"add a b":     "✗ dotcrate add takes one git address or source\n→ dotcrate add --help\n",
		"add --bogus": "✗ --bogus is not a flag of dotcrate add\n→ dotcrate add --help\n",
		"add a --ref": "✗ --ref needs a value\n→ dotcrate add --help\n",
		"add --ref=":  "", // as when a script has nothing to pass
	} {
		if want == "" {
			if _, err := route(strings.Fields(args), false); err != nil {
				t.Errorf("%s: %v", args, err)
			}
			continue
		}
		if out, err := do(plan.Config{}, "", strings.Fields(args)...); err == nil || out != want {
			t.Errorf("%s: %v\n%s", args, err, out)
		}
	}
}

func TestAddListsThenVendorsPicks(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home := t.TempDir()
	repo := filepath.Join(home, "cfg")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}") // a runtime for init to target
	if err := initRepo(repo, home); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	write(t, filepath.Join(src, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: reads PDFs\n---\n")
	write(t, filepath.Join(src, "skills", "tdd", "SKILL.md"), "---\nname: tdd\ndescription: tests first\n---\n")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(src)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	cfg := plan.Config{RepoRoot: repo}
	scaffold := read(t, filepath.Join(repo, "sources.yml"))

	commit, name := regexp.MustCompile(`@ [0-9a-f]{7}\b`), repository(u.String())
	says := func(what, want string, args ...string) {
		t.Helper()
		mustSay(t, what, commit.ReplaceAllString(mustDo(t, cfg, home, append([]string{"add"}, args...)...), "@ COMMIT"), want)
	}
	says("the repository", "2 components in "+name+`   main @ COMMIT

    skills/pdf   reads PDFs
    skills/tdd   tests first

→ dotcrate add `+u.String()+` --pick pdf
`, u.String())
	if read(t, filepath.Join(repo, "sources.yml")) != scaffold {
		t.Fatal("listing wrote sources.yml")
	}

	says("an add", "✓ Added 1 component from "+name+`   main @ COMMIT

  + skills/pdf   acme

→ dotcrate review
`, u.String(), "--name", "acme", "--pick", "pdf")
	if !exists(filepath.Join(repo, "upstream", "acme", "skills", "pdf", "SKILL.md")) || exists(filepath.Join(repo, "upstream", "acme", "skills", "tdd")) {
		t.Fatal("upstream/ does not hold exactly the pick")
	}
	if _, err := do(cfg, home, "check"); err != nil {
		t.Fatalf("check after add: %v", err)
	}

	// the source is listed, browsed again by name, and extended in place
	says("the source list", `1 source, 1 component

  acme   1   main @ COMMIT

→ dotcrate add <source or git-url>   see what it holds
`)
	says("a source", "2 components in "+name+`   main @ COMMIT

    skills/tdd   tests first

  1 more that you have already, -v lists it

→ dotcrate add acme --pick tdd
→ dotcrate update acme   gets what is new there
`, "acme")
	says("a source -v", "2 components in "+name+`   main @ COMMIT

  ✓ skills/pdf   you have it, from acme
    skills/tdd   tests first

→ dotcrate add acme --pick tdd
→ dotcrate update acme   gets what is new there
`, "acme", "-v")
	if out, err := do(cfg, home, "add", "acme", "--pick", "pdf"); err == nil || out != "✗ You have skills/pdf already, from acme\n→ dotcrate update acme   gets what is new there\n" {
		t.Fatalf("adding pdf twice: %v\n%s", err, out)
	}
	if out, err := do(cfg, home, "add", "acme", "--ref", "v2"); err == nil || out != "✗ dotcrate add does not move a source that you have\n→ dotcrate update acme --ref v2   does\n" {
		t.Fatalf("a ref for a source: %v\n%s", err, out)
	}
	says("more of a source", "✓ Added 1 component from "+name+`   main @ COMMIT

  + skills/tdd   acme

→ dotcrate review
`, "acme", "--pick", "tdd")
	says("a source without more", "✓ You have all 2 components of "+name+`   main @ COMMIT
→ dotcrate update acme   gets what is new there
`, "acme")
	if !exists(filepath.Join(repo, "upstream", "acme", "skills", "tdd", "SKILL.md")) {
		t.Fatal("tdd not vendored into acme")
	}

	// a newer version of one of the two
	write(t, filepath.Join(src, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: reads PDFs\n---\nAlso the long ones.\n")
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.email=", "-c", "user.name=t", "commit", "-qm", "next"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	sha := regexp.MustCompile(`\b[0-9a-f]{7}\b`)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"update", "--note", "longer files"}, "✓ Updated 1 source\n\n  acme   SHA → SHA\n  ~ skills/pdf\n\n→ dotcrate review\n"},
		{[]string{"update"}, "✓ Your source is up to date\n→ dotcrate review\n"},
		{[]string{"update", "acme", "--note", "again"}, "✓ acme is up to date\n\n  ! No source changed, so your reason is not kept\n\n→ dotcrate review\n"},
	} {
		mustSay(t, strings.Join(c.args, " "), sha.ReplaceAllString(mustDo(t, cfg, home, c.args...), "SHA"), c.want)
	}
	mustHave(t, "history", mustDo(t, cfg, home, "history", "acme"), "3 changes to acme\n", "   acme           ", "   \"longer files\"\n")
}

// An add names the files of each component with -v, and says when no runtime
// selects what it brought: then neither review nor install would name it.
func TestAddedScreen(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/acme/skills", Ref: "main", Commit: "0123456789", Candidates: []app.CandidateView{
		{Type: app.Skills, Name: "tdd", Path: "skills/tdd"}, {Type: app.Skills, Name: "tdd-extra", Path: "skills/tdd-extra"}, {Type: app.Agents, Name: "tdd", Path: "agents/tdd.md"},
	}}
	lines := []app.AddLine{{Path: "skills/tdd", Source: "acme"}, {Path: "skills/tdd-extra", Source: "acme"}, {Path: "agents/tdd.md", Source: "acme"}}
	var rep app.Report
	for _, p := range []string{"agents/tdd.md", "skills/tdd-extra/SKILL.md", "skills/tdd/SKILL.md", "skills/tdd/ref/a.md"} {
		rep.Changes = append(rep.Changes, app.ChangeView{Kind: "added", Path: "upstream/acme/" + p})
	}
	comps := func(selected ...string) []app.ComponentView {
		var out []app.ComponentView
		for _, id := range []string{"skills/tdd", "skills/tdd-extra", "agents/tdd"} {
			typ, name, _ := strings.Cut(id, "/")
			out = append(out, app.ComponentView{Type: app.ComponentType(typ), Name: name, Installed: name, Origin: "acme", Vendored: true, Selected: slices.Contains(selected, id)})
		}
		return out
	}
	screen := func(verbose bool, selected ...string) (string, []hint) {
		s := addedScreen(finder{}, comps(selected...), b, lines, rep, nil, verbose)
		return seen(s), s.next
	}
	out, next := screen(true, "skills/tdd", "skills/tdd-extra", "agents/tdd")
	mustSay(t, "an add -v", out, `✓ Added 3 components from acme/skills   main @ 0123456

  + skills/tdd         acme
      + upstream/acme/skills/tdd/SKILL.md
      + upstream/acme/skills/tdd/ref/a.md
  + skills/tdd-extra   acme
      + upstream/acme/skills/tdd-extra/SKILL.md
  + agents/tdd         acme
      + upstream/acme/agents/tdd.md
`)
	if next != nil {
		t.Errorf("next = %v, want what the config needs", next)
	}
	out, next = screen(false, "skills/tdd")
	mustHave(t, "an add of which one is selected", out, "\n\n  ! No runtime selects skills/tdd-extra and agents/tdd yet, name them in install.yml\n")
	if next != nil {
		t.Errorf("next = %v, want what the config needs", next)
	}
	out, next = screen(false)
	mustHave(t, "an add that nothing selects", out, "\n\n  ! No runtime selects them yet, name them in install.yml\n")
	if next == nil || len(next) > 0 {
		t.Errorf("next = %v, want none", next)
	}
}

// An add in the terminal interface ends with what it brought, and what is
// next, as an add by --pick does.
func TestAddByThePickerSaysWhatItBrought(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha, gamma]\n")
	picker := func(pick func()) {
		runAdd = func(tui.Facade, tui.Options, string, string, string) error { pick(); return nil }
		t.Cleanup(func() { runAdd = tui.RunAdd })
	}
	add := func(what, want string, flags ...string) {
		t.Helper()
		inv, err := route(append([]string{"add", "https://example.com/acme/skills"}, flags...), true)
		if err != nil {
			t.Fatal(err)
		}
		s, err := inv.on(cfg, home)
		if err != nil {
			t.Fatal(err)
		}
		mustSay(t, what, seen(s), want)
	}
	picker(func() {})
	add("without a pick", "Nothing added\n→ dotcrate review\n")
	picker(func() {
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "delta", "SKILL.md"), skillText("delta"))
	})
	add("a pick", `✓ Added 1 component

  + skills/delta   src-a

  ! No runtime selects it yet, name it in install.yml
`)
	picker(func() {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "eps", "SKILL.md"), "no front matter\n")
	})
	add("a pick with an error", `✓ Added 1 component

  + skills/eps   src-a

  ✗ skills/eps   SKILL.md   frontmatter: missing opening delimiter

  1 error to fix before dotcrate install
`)
	picker(func() {
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "zeta", "SKILL.md"), skillText("zeta"))
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", "zeta", "ref", "more.md"), "more\n")
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "agents", "aide.md"), "---\nname: aide\ndescription: d\n---\n")
	})
	add("a pick with -v", `✓ Added 2 components

  + skills/zeta   src-a
      + upstream/src-a/skills/zeta/SKILL.md
      + upstream/src-a/skills/zeta/ref/more.md
  + agents/aide   src-a
      + upstream/src-a/agents/aide.md

  ! No runtime selects agents/aide yet, name it in install.yml

  ✗ skills/eps   SKILL.md   frontmatter: missing opening delimiter
      ~/repo/upstream/src-a/skills/eps/SKILL.md

  1 error to fix before dotcrate install
`, "-v")
}

// An error in a component that no runtime selects stops no install, but the add
// fails for it. So it says which error that is, the next time as well.
func TestAddNamesAnErrorInWhatNoRuntimeSelects(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home, src := t.TempDir(), t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	if err := initRepo(cfg.RepoRoot, home); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "mine", "SKILL.md"), skillText("mine"))
	for _, name := range []string{"broken", "good"} {
		write(t, filepath.Join(src, "skills", name, "SKILL.md"), skillText(name))
	}
	write(t, filepath.Join(src, "skills", "broken", "node_modules", "a.js"), "x\n")
	url := gitSource(t, src)
	const broken = "\n  ✗ skills/broken   node_modules   node_modules directory\n\n  1 error to fix before a runtime selects it\n"
	for _, c := range []struct{ selected, pick, want string }{
		{"mine", "broken", "\n  ! No runtime selects it yet, name it in install.yml\n" + broken},
		{"mine, good", "good", "\n  + skills/good   acme\n" + broken + "\n→ dotcrate review\n"},
	} {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: ["+c.selected+"]\n")
		out, err := do(cfg, home, "add", url, "--name", "acme", "--pick", c.pick)
		if !errors.Is(err, errReported) {
			t.Errorf("add --pick %s = %v", c.pick, err)
		}
		if !strings.HasSuffix(out, c.want) {
			t.Errorf("add --pick %s says\n%s\nwant at the end\n%s", c.pick, out, c.want)
		}
	}
}

// A component that the checks would refuse says why, and is not the example.
func TestAddSaysWhyAComponentIsBroken(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/acme/skills", Ref: "main", Commit: "0123456789", Candidates: []app.CandidateView{
		{Type: app.Skills, Name: "a", Path: "skills/a", Problem: "frontmatter lacks name; dotcrate check would reject it"},
		{Type: app.Skills, Name: "b", Path: "skills/b", Description: "works"},
	}}
	mustSay(t, "the list", seen(candidatesScreen(b, addArgs{}, nil)), `2 components in acme/skills   main @ 0123456

  ✗ skills/a   frontmatter lacks name
    skills/b   works

→ dotcrate add https://example.com/acme/skills --pick b
`)
	// without the ref the next command would take another version
	mustHave(t, "the list of a ref", seen(candidatesScreen(b, addArgs{ref: "v1"}, nil)), "\n→ dotcrate add https://example.com/acme/skills --ref v1 --pick b\n")
	mustHave(t, "the list of an unsafe ref", seen(candidatesScreen(b, addArgs{ref: "v1;touch x"}, nil)), "\n→ dotcrate add https://example.com/acme/skills --ref <ref> --pick b\n")
	// without the name it would become another source
	mustHave(t, "the list for a name", seen(candidatesScreen(b, addArgs{name: "mine"}, nil)), "\n→ dotcrate add https://example.com/acme/skills --name mine --pick b\n")
	mustHave(t, "the list for an unsafe name", seen(candidatesScreen(b, addArgs{ref: "v1", name: "a b"}, nil)), " --ref v1 --name <name> --pick b\n")
	if _, err := pickPaths(b, addArgs{ref: "v1", name: "mine", picks: []string{"nope"}}, nil); err == nil || seen(explain("", err)) != "✗ acme/skills has no \"nope\"\n→ dotcrate add https://example.com/acme/skills --ref v1 --name mine   lists what it has\n" {
		t.Errorf("a wrong pick = %v\n%s", err, seen(explain("", err)))
	}
	b.Source, b.Candidates = "acme", b.Candidates[1:]
	b.Candidates[0].Vendored = "acme"
	mustSay(t, "the list of a source without more", seen(candidatesScreen(b, addArgs{name: "mine"}, nil)), `✓ You have the only component of acme/skills   main @ 0123456
→ dotcrate update acme   gets what is new there
`)
}

// The most likely mistake is one in the address. The answer says that, and
// git's own words follow.
func TestAddOfARepositoryThatGitCannotRead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	cfg, home := minimalRepo(t)
	nowhere := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(home, "acme", "nope")), "/")}
	for ref, at := range map[string]string{"": "", "v9": " at v9"} {
		args := []string{"add", nowhere.String()}
		if ref != "" {
			args = append(args, "--ref", ref)
		}
		out, err := do(cfg, home, args...)
		if err == nil || !strings.HasPrefix(out, "✗ Cannot read acme/nope"+at+"\n\n  | fatal: ") || strings.Contains(out, "exit status") {
			t.Errorf("%v = %v\n%s", args, err, out)
		}
	}
	mustSay(t, "a name that is no source", outputOf(cfg, home, "add", "nosuch"), "✗ Your config has no source nosuch\n→ dotcrate add   lists your sources\n")
	mustHave(t, "a name that is no source, with -v", outputOf(cfg, home, "add", "nosuch", "-v"), "✗ Your config has no source nosuch\n\n  | fatal: ", "\n\n→ dotcrate add   lists your sources\n")
	// what git says about a repository that is private or not there
	err := unreadable("https://github.com/acme/nope", "", errors.New("git ls-remote: exit status 128\n  | fatal: could not read Username for 'https://github.com': terminal prompts disabled"), false)
	mustSay(t, "a private repository", seen(explain("", err)), `✗ Cannot read acme/nope

  | fatal: could not read Username for 'https://github.com': terminal prompts disabled

  It is not there, or it is private and git cannot sign in
`)
	// a pin is tried twice, and the user name in an address can be a token
	asks := "git fetch: exit status 128\n  | fatal: could not read Password for 'https://" + "T0KEN" + "@example.com': terminal prompts disabled"
	const asked = "fatal: could not read Password for 'https://example.com': terminal prompts disabled\n"
	err = errors.New(asks + "\n" + asks)
	mustSay(t, "a token", seen(explain("", unreadable("one", "", err, false))), "✗ Cannot read one\n\n  | "+asked+"\n  It is not there, or it is private and git cannot sign in\n")
	if all := seen(explain("", unreadable("one", "", err, true))); strings.Count(all, asked) != 2 || strings.Contains(all, "T0KEN") {
		t.Errorf("a token, with -v\n%s", all)
	}
	err = unreadable("git@example.com:acme/nope", "v1", errors.New("git fetch: exit status 128\n  | git@example.com: Permission denied (publickey).\n  | fatal: Could not read from remote repository.\n  | \n  | Please make sure you have the correct access rights\n  | and the repository exists."), false)
	mustSay(t, "no key", seen(explain("", err)), "✗ Cannot read acme/nope at v1\n\n  | git@example.com: Permission denied (publickey).\n\n  -v shows all that git printed\n")
	if err := errors.New("lock held"); unreadable("https://github.com/acme/nope", "", err, false) != err {
		t.Error("another error than git's lost its words")
	}
}

// dotcrate add lists hook components, vendors a picked one with the library
// it requires, and check passes over them.
func TestAddVendorsHookComponents(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home := t.TempDir()
	repo := filepath.Join(home, "cfg")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}")
	if err := initRepo(repo, home); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	write(t, filepath.Join(src, "hooks", "guard", "HOOK.md"), "---\ndescription: blocks rm -rf\nrequires: [hook-lib]\nclaude:\n  PreToolUse:\n    - matcher: Bash\n      hooks:\n        - type: command\n          command: bash \"{dir}/guard.sh\"\n---\n")
	write(t, filepath.Join(src, "hooks", "guard", "guard.sh"), "#!/bin/sh\nexit 0\n")
	write(t, filepath.Join(src, "hooks", "hook-lib", "HOOK.md"), "---\ndescription: shared helpers\n---\n")
	write(t, filepath.Join(src, "hooks", "hook-lib", "lib.sh"), "true\n")
	u := gitSource(t, src)
	cfg := plan.Config{RepoRoot: repo}
	mustHave(t, "the repository", mustDo(t, cfg, home, "add", u), "    hooks/guard      blocks rm -rf\n", "    hooks/hook-lib   shared helpers\n")
	out := mustDo(t, cfg, home, "add", u, "--name", "acme", "--pick", "guard,hook-lib")
	for _, f := range []string{"guard/HOOK.md", "guard/guard.sh", "hook-lib/lib.sh"} {
		if !exists(filepath.Join(repo, "upstream", "acme", "hooks", filepath.FromSlash(f))) {
			t.Fatalf("upstream/acme/hooks/%s not vendored:\n%s", f, out)
		}
	}
	if _, err := do(cfg, home, "check"); err != nil {
		t.Fatalf("check after add: %v", err)
	}
}

// What add, update and install print about a repository that nobody
// approved yet is escaped, so a description or a file name cannot hide a
// part of the list.
func TestBorrowedNamesPrintEscaped(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home, src := t.TempDir(), t.TempDir()
	repo := filepath.Join(home, "cfg")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}") // a runtime for init to target
	if err := initRepo(repo, home); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	// Windows takes no control character in a file name, but it takes this
	// one, which shows what follows it in reverse.
	commit := func(name string) {
		t.Helper()
		write(t, filepath.Join(src, "skills", "pdf", name), "text\n")
		git("add", "-A")
		git("-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "next")
	}
	git("init", "-q", "-b", "main")
	write(t, filepath.Join(src, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: \"reads\\e[8m PDFs\"\n---\n")
	commit("a\u202eb.md")
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(src), "/")}
	cfg := plan.Config{RepoRoot: repo}

	prints := func(want string, args ...string) string {
		t.Helper()
		out, err := do(cfg, home, args...)
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q (error %v):\n%s", want, err, out)
		}
		if textfmt.Escape(out) != out {
			t.Errorf("the output holds a raw character: %q", out)
		}
		return out
	}
	prints(`reads\x1b[8m PDFs`, "add", u.String())
	prints(`+ upstream/acme/skills/pdf/a\u202eb.md`, "add", u.String(), "--name", "acme", "--pick", "pdf", "-v")
	commit("c\u202ed.md")
	prints(`+ upstream/acme/skills/pdf/c\u202ed.md`, "update", "-v")
	if err := os.RemoveAll(filepath.Join(repo, "upstream")); err != nil {
		t.Fatal(err)
	}
	refused := prints(`+ upstream/acme/skills/pdf/a\u202eb.md`, "install", "-v") // after it fetched
	if want := "✗ Nothing installed, skills/pdf is not approved\n\n  Fetched acme first, as dotcrate.lock has it\n"; !strings.HasPrefix(refused, want) || !strings.HasSuffix(refused, "\n\n→ dotcrate review\n") {
		t.Errorf("an install that fetches and then refuses says\n%s", refused)
	}
}

// An error can take several lines, so a line break in a borrowed name shows as
// text. Else the name could add a line of its own to the output.
func TestPickErrorsKeepANameOnOneLine(t *testing.T) {
	b := app.BrowseView{Candidates: []app.CandidateView{
		{Name: "pdf", Path: "skills/pdf"},
		{Name: "pdf", Path: "skills/x\nadded 1 component(s)/pdf"},
		{Name: "old", Path: "skills/x\nadded 1 component(s)/old", Vendored: "acme"},
	}}
	for _, pick := range []string{"pdf", "old"} {
		_, err := pickPaths(b, addArgs{picks: []string{pick}}, nil)
		if err == nil {
			t.Fatalf("pick %s was accepted", pick)
		}
		if out := seen(explain("", err)); !strings.Contains(out, `skills/x\nadded`) || strings.Contains(out, "\nadded") {
			t.Errorf("pick %s:\n%s", pick, out)
		}
	}
}

// A repository can have dropped several of the skills that a command names,
// so the refusal names them all: the user corrects the command once.
func TestPickNamesEveryMissingCandidate(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/a.git", Candidates: []app.CandidateView{{Name: "here", Path: "skills/here"}}}
	_, err := pickPaths(b, addArgs{picks: []string{"skills/one", "skills/here", "skills/two"}}, nil)
	if err == nil {
		t.Fatal("two names that the repository does not have were accepted")
	}
	mustSay(t, "the refusal", seen(explain("", err)), "✗ example.com/a has no \"skills/one\" or \"skills/two\"\n→ dotcrate add https://example.com/a.git   lists what it has\n")
}

// --pick takes a component as the list names it.
func TestAPickTakesTheNameInTheList(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/acme/skills", Candidates: []app.CandidateView{
		{Name: "planner", Path: "agents/planner.md", Type: app.Agents}, {Name: "planner", Path: "skills/planner", Type: app.Skills},
		{Name: "deep", Path: "more/skills/deep", Type: app.Skills}, {Name: "deep", Path: "agents/deep.md", Type: app.Agents},
		{Name: "dup", Path: "x/dup", Type: app.Skills}, {Name: "dup", Path: "y/dup", Type: app.Skills}, {Name: "dup", Path: "agents/dup.md", Type: app.Agents},
	}}
	for pick, want := range map[string]string{"agents/planner": "agents/planner.md", "skills/planner": "skills/planner", "skills/deep": "more/skills/deep", "agents/dup": "agents/dup.md"} {
		if got, err := pickPaths(b, addArgs{picks: []string{pick}}, nil); err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("--pick %s takes %q, %v", pick, got, err)
		}
	}
	if _, err := pickPaths(b, addArgs{picks: []string{"skills/dup"}}, nil); err == nil || !strings.Contains(seen(explain("", err)), "\"skills/dup\" can be x/dup or y/dup, pick one by its path\n") {
		t.Errorf("--pick skills/dup: %v", err)
	}
}

// Two components of one type and name clash, which stops every install. So no
// command that add shows picks one whose name the config has already.
func TestNoShownPickClashes(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/acme/skills", Ref: "main", Commit: "0123456789", Candidates: []app.CandidateView{
		{Name: "tdd", Path: "skills/tdd", Type: app.Skills}, {Name: "dup", Path: "x/dup", Type: app.Skills}, {Name: "dup", Path: "agents/dup.md", Type: app.Agents},
	}}
	tdd, dup, both := app.ComponentView{Type: app.Skills, Name: "mine", Installed: "tdd"}, app.ComponentView{Type: app.Skills, Name: "dup", Installed: "dup"}, app.ComponentView{Type: app.Agents, Name: "dup", Installed: "dup"}
	for _, c := range []struct {
		have       []app.ComponentView
		list, pick string
	}{
		{nil, "tdd", "x/dup"},
		{[]app.ComponentView{tdd}, "x/dup", "x/dup"},
		{[]app.ComponentView{tdd, dup}, "agents/dup.md", "agents/dup.md"},
		{[]app.ComponentView{tdd, dup, both}, "<name>", "<path>"},
	} {
		if out := seen(candidatesScreen(b, addArgs{}, c.have)); !strings.HasSuffix(out, " --pick "+c.list+"\n") {
			t.Errorf("with %+v there, the list says\n%s", c.have, out)
		}
		if _, err := pickPaths(b, addArgs{picks: []string{"dup"}}, c.have); err == nil || !strings.HasSuffix(seen(explain("", err)), " --pick "+c.pick+"\n") {
			t.Errorf("with %+v there, the refusal says\n%s", c.have, seen(explain("", err)))
		}
	}
}

// A name that two components have needs a path. The other picks stay in the
// command that says so.
func TestAnAmbiguousPickKeepsTheOthers(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/acme/skills", Candidates: []app.CandidateView{
		{Name: "dup", Path: "x/dup", Type: app.Skills}, {Name: "dup", Path: "y/dup", Type: app.Skills}, {Name: "tdd", Path: "skills/tdd", Type: app.Skills},
	}}
	_, err := pickPaths(b, addArgs{picks: []string{"skills/tdd", "dup"}}, nil)
	if err == nil {
		t.Fatal("a name that two components have was accepted")
	}
	mustSay(t, "the refusal", seen(explain("", err)), "✗ \"dup\" can be x/dup or y/dup, pick one by its path\n→ dotcrate add https://example.com/acme/skills --pick skills/tdd,x/dup\n")

	// an add takes none that is broken
	b.Candidates[0].Problem = "no front matter"
	if _, err := pickPaths(b, addArgs{picks: []string{"dup"}}, nil); err == nil || !strings.HasSuffix(seen(explain("", err)), " --pick y/dup\n") {
		t.Errorf("with a broken one, the refusal says\n%s", seen(explain("", err)))
	}
}

// Two components of one type can share a name. The list then shows the path of
// each, since that is what tells them apart and what --pick takes.
func TestTwoOfOneNameAreToldApart(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/acme/skills", Ref: "main", Commit: "0123456789", Candidates: []app.CandidateView{
		{Name: "dup", Path: "x/dup", Type: app.Skills, Description: "one"}, {Name: "dup", Path: "y/dup", Type: app.Skills, Description: "two"},
		{Name: "lone", Path: "skills/lone", Type: app.Skills, Description: "three"}, {Name: "lone", Path: "agents/lone.md", Type: app.Agents, Description: "four"},
	}}
	mustSay(t, "the list", seen(candidatesScreen(b, addArgs{}, nil)), `4 components in acme/skills   main @ 0123456

    skills/dup    x/dup
    skills/dup    y/dup
    skills/lone   three
    agents/lone   four

→ dotcrate add https://example.com/acme/skills --pick x/dup
`)
	// the other one would clash with the one that is there
	b.Candidates[0].Vendored = "acme"
	if out := seen(candidatesScreen(b, addArgs{}, []app.ComponentView{{Type: app.Skills, Installed: "dup"}})); !strings.HasSuffix(out, " --pick skills/lone\n") {
		t.Errorf("with one of the two there already, the list says\n%s", out)
	}
	b.Candidates[0].Vendored = ""
	mustHave(t, "the list -v", seen(candidatesScreen(b, addArgs{verbose: true}, nil)), "\n    skills/dup    one\n      x/dup\n    skills/dup    two\n      y/dup\n")
}

// gitSource commits what dir holds and returns the address of that repository.
func gitSource(t *testing.T, dir string) string {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(dir), "/")}
	return u.String()
}

// A git pull can bring the name of another component of a source, at the same
// pin. Only install fetches it, so until then nothing says that all is well.
func TestASourceThatIsOutOfSyncIsNamed(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home, src := t.TempDir(), t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	selects := func(which string) {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: "+which+"\n")
	}
	if err := initRepo(cfg.RepoRoot, home); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		write(t, filepath.Join(src, "skills", name, "SKILL.md"), skillText(name))
	}
	selects("all")
	mustDo(t, cfg, home, "add", gitSource(t, src), "--name", "acme", "--pick", "one")
	vettest.Approve(cfg.RepoRoot)
	mustDo(t, cfg, home, "install")

	sources := filepath.Join(cfg.RepoRoot, "sources.yml")
	was := read(t, sources)
	i := strings.Index(was, "skills/one")
	line := was[strings.LastIndex(was[:i], "\n")+1 : i+strings.Index(was[i:], "\n")+1]
	write(t, sources, strings.Replace(was, line, line+strings.Replace(line, "one", "two", 1), 1))
	const status = "✓ 1 component installed\n\n  claude   1 skill\n\n→ dotcrate install   fetches acme first\n"
	mustSay(t, "status", mustDo(t, cfg, home, "status"), status)
	mustSay(t, "status --strict", mustDo(t, cfg, home, "status", "--strict"), status) // it is no drift
	mustSay(t, "history", mustDo(t, cfg, home, "history")[:9], "1 change ")

	mustDo(t, cfg, home, "uninstall")
	selects("[]")
	mustSay(t, "status with nothing installed", mustDo(t, cfg, home, "status"), "! 1 source needs attention\n\n  ! acme   changed since the last fetch\n\n→ dotcrate install   fetches acme first\n")

	selects("[one, two]")
	const next = "→ dotcrate install   fetches acme first\n"
	mustSay(t, "status of a name that is not there", outputOf(cfg, home, "status"), "! 1 source needs attention\n\n  ! acme   changed since the last fetch\n\n"+next)
	mustSay(t, "check of it", outputOf(cfg, home, "check"), "✗ 1 error\n\n  ✗ install.yml   claude   skills: include list names unknown skill \"two\"\n\n"+next)
	mustSay(t, "uninstall with it", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, acme must be fetched first\n"+next)
	mustSay(t, "review of it", outputOf(cfg, home, "review"), "! Nothing to review yet\n"+next)
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, skills/two is not approved\n\n  Fetched acme first, as dotcrate.lock has it\n\n→ dotcrate review\n")
}

// While nothing is installed, an install is the next step, since it fetches
// what is new in sources.yml. It fetches nothing for an entry without a pin.
func TestNothingInstalledAndAnEntryWithoutAPin(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home, src := t.TempDir(), t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(src, "skills", "one", "SKILL.md"), skillText("one"))
	at := gitSource(t, src)
	entry := func(path string) string {
		return "      - path: acme/" + path + "\n        git:\n          url: " + at + "\n          ref: main\n"
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: []\n")
	sources := filepath.Join(cfg.RepoRoot, "sources.yml")
	write(t, sources, "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n"+entry("x"))
	mustDo(t, cfg, home, "update")
	mustDo(t, cfg, home, "install")
	write(t, sources, read(t, sources)+entry("y"))
	const want = "✗ Install would stop, acme/y has no pin yet\n→ dotcrate update\n"
	for _, args := range []string{"status", "status --runtimes", "install --dry-run"} {
		mustSay(t, args, outputOf(cfg, home, strings.Fields(args)...), want)
	}
}
