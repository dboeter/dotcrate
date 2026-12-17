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

	"github.com/dboeter/dotcrate/internal/plan"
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
