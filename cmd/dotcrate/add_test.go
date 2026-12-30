package main

import (
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

func TestParseAdd(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want addArgs
		ok   bool
	}{
		{[]string{"https://x/a"}, addArgs{url: "https://x/a"}, true},
		{[]string{"https://x/a", "--ref", "v1", "--pick", "skills/a, b"}, addArgs{url: "https://x/a", ref: "v1", picks: []string{"skills/a", "b"}}, true},
		{[]string{"--name", "acme", "https://x/a"}, addArgs{url: "https://x/a", name: "acme"}, true},
		{[]string{}, addArgs{}, true},
		{[]string{"--pick", "a"}, addArgs{}, false},
		{[]string{"a", "b"}, addArgs{}, false},
		{[]string{"https://x/a", "--bogus"}, addArgs{}, false},
	} {
		got, err := parseAdd(tc.args)
		if (err == nil) != tc.ok || (tc.ok && !reflect.DeepEqual(got, tc.want)) {
			t.Errorf("parseAdd(%q) = %+v, %v; want %+v ok=%v", tc.args, got, err, tc.want, tc.ok)
		}
	}
	if run, verb, _, _ := route([]string{"dotcrate", "add", "https://x/a"}, false); run == nil || verb != "add" {
		t.Errorf("route dotcrate add = %q, %v", verb, run != nil)
	}
	if run, _, _, err := route([]string{"dotcrate", "add", "a", "b"}, false); run != nil || err == nil || !strings.Contains(err.Error(), "one repository URL or source name") {
		t.Errorf("dotcrate add a b: err %v", err)
	}
	if run, verb, _, _ := route([]string{"dotcrate", "add"}, false); run == nil || verb != "add" {
		t.Error("bare dotcrate add did not route to the source listing")
	}
}

// stdoutOf runs fn with stdout captured.
func stdoutOf(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	runErr := fn()
	os.Stdout = orig
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), runErr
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

	out, err := stdoutOf(t, func() error { return addCommand(addArgs{url: u.String()}, false)(cfg, home) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"skills  skills/pdf  reads PDFs", "skills  skills/tdd", "--pick"} {
		if !strings.Contains(out, want) {
			t.Fatalf("listing lacks %q:\n%s", want, out)
		}
	}
	if read(t, filepath.Join(repo, "sources.yml")) != scaffold {
		t.Fatal("listing wrote sources.yml")
	}

	out, err = stdoutOf(t, func() error {
		return addCommand(addArgs{url: u.String(), name: "acme", picks: []string{"pdf"}}, false)(cfg, home)
	})
	if err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added|upstream/acme/skills/pdf/SKILL.md") || !strings.Contains(out, "with dotcrate review, then run dotcrate install") {
		t.Fatalf("add output:\n%s", out)
	}
	if !exists(filepath.Join(repo, "upstream", "acme", "skills", "pdf", "SKILL.md")) || exists(filepath.Join(repo, "upstream", "acme", "skills", "tdd")) {
		t.Fatal("upstream/ does not hold exactly the pick")
	}
	if err := runCheck(cfg, home); err != nil {
		t.Fatalf("check after add: %v", err)
	}

	// the source is listed, browsed again by name, and extended in place
	out, err = stdoutOf(t, func() error { return addCommand(addArgs{}, false)(cfg, home) })
	if err != nil || !strings.Contains(out, "acme") || !strings.Contains(out, "1 component") {
		t.Fatalf("source listing: %v\n%s", err, out)
	}
	out, err = stdoutOf(t, func() error { return addCommand(addArgs{url: "acme"}, false)(cfg, home) })
	if err != nil || !strings.Contains(out, "skills/pdf  (vendored in acme)") || !strings.Contains(out, "dotcrate add acme --pick") {
		t.Fatalf("browsing acme again: %v\n%s", err, out)
	}
	if _, err := stdoutOf(t, func() error { return addCommand(addArgs{url: "acme", picks: []string{"pdf"}}, false)(cfg, home) }); err == nil {
		t.Fatal("re-vendoring pdf was accepted")
	}
	out, err = stdoutOf(t, func() error { return addCommand(addArgs{url: "acme", picks: []string{"tdd"}}, false)(cfg, home) })
	if err != nil || !strings.Contains(out, "skills/tdd: extends acme") {
		t.Fatalf("extending acme: %v\n%s", err, out)
	}
	if !exists(filepath.Join(repo, "upstream", "acme", "skills", "tdd", "SKILL.md")) {
		t.Fatal("tdd not vendored into acme")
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
	out, err := stdoutOf(t, func() error { return addCommand(addArgs{url: u.String()}, false)(cfg, home) })
	if err != nil || !strings.Contains(out, "hooks   hooks/guard  blocks rm -rf") || !strings.Contains(out, "hooks   hooks/hook-lib") {
		t.Fatalf("listing: %v\n%s", err, out)
	}
	out, err = stdoutOf(t, func() error {
		return addCommand(addArgs{url: u.String(), name: "acme", picks: []string{"guard", "hook-lib"}}, false)(cfg, home)
	})
	if err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	for _, f := range []string{"guard/HOOK.md", "guard/guard.sh", "hook-lib/lib.sh"} {
		if !exists(filepath.Join(repo, "upstream", "acme", "hooks", filepath.FromSlash(f))) {
			t.Fatalf("upstream/acme/hooks/%s not vendored:\n%s", f, out)
		}
	}
	if err := runCheck(cfg, home); err != nil {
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

	prints := func(want string, run command) {
		t.Helper()
		out, err := stdoutOf(t, func() error { return run(cfg, home) })
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q (error %v):\n%s", want, err, out)
		}
		if textfmt.Escape(out) != out {
			t.Errorf("the output holds a raw character: %q", out)
		}
	}
	prints(`reads\x1b[8m PDFs`, addCommand(addArgs{url: u.String()}, false))
	prints(`added|upstream/acme/skills/pdf/a\u202eb.md`, addCommand(addArgs{url: u.String(), name: "acme", picks: []string{"pdf"}}, false))
	commit("c\u202ed.md")
	prints(`added|upstream/acme/skills/pdf/c\u202ed.md`, updateCommand("", "", ""))
	if err := os.RemoveAll(filepath.Join(repo, "upstream")); err != nil {
		t.Fatal(err)
	}
	prints(`added|upstream/acme/skills/pdf/a\u202eb.md`, runInstall) // which refuses, after it fetched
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
		if _, err := pickPaths(b, []string{pick}); err == nil || !strings.Contains(err.Error(), `skills/x\nadded`) {
			t.Errorf("pick %s: %v", pick, err)
		}
	}
}

// A repository can have dropped several of the skills that a command names,
// so the refusal names them all: the user corrects the command once.
func TestPickNamesEveryMissingCandidate(t *testing.T) {
	b := app.BrowseView{URL: "https://example.com/a.git", Candidates: []app.CandidateView{{Name: "here", Path: "skills/here"}}}
	_, err := pickPaths(b, []string{"skills/one", "skills/here", "skills/two"})
	if want := `https://example.com/a.git has no candidate "skills/one", "skills/two"; dotcrate add https://example.com/a.git lists them`; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %s", err, want)
	}
}
