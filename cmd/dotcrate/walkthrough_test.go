package main

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestWalkthrough runs the dotcrate commands of docs/walkthrough.md in
// order, from its ```sh blocks, which are the same on every platform. A
// local repository stands in for the public example: git reads it at the
// address the document names, so nothing needs the network. The shell and
// PowerShell blocks (downloads, the isolated home) do not run here. Then it
// updates what it borrowed, with new revisions of the same repository.
func TestWalkthrough(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	doc := strings.ReplaceAll(read(t, filepath.Join("..", "..", "docs", "walkthrough.md")), "\r\n", "\n")
	var commands [][]string
	for _, block := range fences(doc, "sh") {
		for _, line := range strings.Split(strings.TrimSpace(block), "\n") {
			commands = append(commands, strings.Fields(line))
		}
	}

	example := t.TempDir()
	write(t, filepath.Join(example, "LICENSE"), "a licence\n")
	for _, name := range []string{"commit-message", "other"} {
		write(t, filepath.Join(example, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: stands in for the example's skill\n---\n\nDo it.\n")
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = example
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func() {
		t.Helper()
		git("add", "-A")
		git("-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "next")
	}
	git("init", "-q", "-b", "main")
	commit()
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(example), "/")}

	// the isolated home of step 2
	home := t.TempDir()
	config := filepath.Join(home, ".config")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("APPDATA", config)
	t.Setenv("DOTCRATE_CONFIG", "")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+u.String()+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/dboeter/dotcrate-example")
	t.Chdir(home)
	notes := []string{filepath.Join(home, ".claude", "note.txt"), filepath.Join(home, ".codex", "note.txt")}
	for _, n := range notes {
		write(t, n, "my own file\n")
	}

	// answers `y` to review
	answer := filepath.Join(t.TempDir(), "answer")
	write(t, answer, "y\n")
	stdin, err := os.Open(answer)
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = orig; _ = stdin.Close() })

	var ran []string
	var before map[string]string // the home as it was before install
	for _, args := range commands {
		line := strings.Join(args, " ")
		if line == "dotcrate install" {
			before = homeFiles(t, home)
		}
		run, verb, arg, err := route(args, true)
		if run == nil {
			t.Fatalf("%s: not a dotcrate command: %v", line, err)
		}
		out, err := stdoutOf(t, func() error { _, err := runResolved(run, verb, arg); return err })
		if err != nil {
			t.Fatalf("%s: %v\n%s", line, err, out)
		}
		ran = append(ran, strings.Join(args[:min(len(args), 2)], " "))
		switch line {
		case "dotcrate install --dry-run":
			got := filepath.ToSlash(strings.ReplaceAll(out, home, "~"))
			if want := fences(doc, "text"); len(want) != 1 || got != want[0] {
				t.Errorf("the preview prints\n%s\nthe document shows\n%s", got, strings.Join(want, "\n"))
			}
		case "dotcrate install", "dotcrate status --strict":
			if out != "" {
				t.Errorf("%s printed %q, the document says it prints nothing", line, out)
			}
		}
		for _, rt := range []string{".claude", ".codex"} {
			skill := filepath.Join(home, rt, "skills", "commit-message", "SKILL.md")
			installed := line == "dotcrate install" || line == "dotcrate status --strict"
			if exists(skill) != installed {
				t.Errorf("after %s: skill in %s = %v, want %v", line, rt, !installed, installed)
			}
		}
	}
	want := "dotcrate init,dotcrate add,dotcrate review,dotcrate install,dotcrate install,dotcrate status,dotcrate uninstall"
	if got := strings.Join(ran, ","); got != want {
		t.Fatalf("the document runs %s, want %s", got, want)
	}

	// uninstall left the home as install found it, but for its own records
	after := homeFiles(t, home)
	delete(after, ".dotcrate/state.json")
	for p := range before {
		if after[p] != before[p] {
			t.Errorf("%s changed or went", p)
		}
		delete(after, p)
	}
	for p := range after {
		t.Errorf("uninstall left %s", p)
	}

	// What the guide says next: the example changes, and install refuses the
	// new text until a review approves it. The skill from a nested directory
	// makes a content path with a separator, acme/skills.
	const source, address = "dboeter-dotcrate-example", "https://github.com/dboeter/dotcrate-example"
	dotcrate := func(args ...string) (string, error) {
		t.Helper()
		if _, err := stdin.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		run, verb, arg, err := route(append([]string{"dotcrate"}, args...), true)
		if run == nil {
			t.Fatalf("dotcrate %v: %v", args, err)
		}
		return stdoutOf(t, func() error { _, err := runResolved(run, verb, arg); return err })
	}
	must := func(args ...string) {
		t.Helper()
		if out, err := dotcrate(args...); err != nil {
			t.Fatalf("dotcrate %v: %v\n%s", args, err, out)
		}
	}
	revise := func(dir, name, text string) {
		t.Helper()
		write(t, filepath.Join(example, filepath.FromSlash(dir), name, "SKILL.md"), "---\nname: "+name+"\ndescription: stands in for the example's skill\n---\n\n"+text+"\n")
		commit()
	}
	update := func(skill string, args ...string) {
		t.Helper()
		installed := filepath.Join(home, ".claude", "skills", skill, "SKILL.md")
		old := read(t, installed)
		must(append([]string{"update"}, args...)...)
		if out, err := dotcrate("install"); err == nil || !strings.Contains(err.Error(), "install refused") {
			t.Fatalf("install of an update nobody reviewed: %v\n%s", err, out)
		}
		if read(t, installed) != old {
			t.Fatalf("a refused install changed %s", skill)
		}
		must("review")
		must("install")
		if got := read(t, installed); got == old || strings.Contains(got, "\r") {
			t.Fatalf("%s after the update: %q", skill, got)
		}
		must("status", "--strict")
	}
	must("install")
	revise("skills", "commit-message", "Do it better.")
	update("commit-message", source)

	revise("plugins/more/skills", "nested", "Do this too.")
	must("add", address, "--name", "nested", "--pick", "plugins/more/skills/nested")
	must("review")
	must("install")
	revise("plugins/more/skills", "nested", "Do this too, but better.")
	update("nested")
	revise("plugins/more/skills", "nested", "Nobody updated to this.")
	revise("skills", "commit-message", "Do it differently.")
	update("commit-message", source, "--ref", "main")
	if !strings.Contains(read(t, filepath.Join(home, ".claude", "skills", "nested", "SKILL.md")), "but better") {
		t.Error("an update of one source moved another")
	}
	userConfig, err := os.UserConfigDir() // macOS ignores XDG_CONFIG_HOME
	if err != nil {
		t.Fatal(err)
	}
	if lock := read(t, filepath.Join(userConfig, "dotcrate", "dotcrate.lock")); strings.Contains(lock, `\`) || !strings.Contains(lock, "path: nested/skills\n") {
		t.Errorf("the lock does not work on every platform:\n%s", lock)
	}
}

// fences returns the body of each fenced block of doc in language lang.
func fences(doc, lang string) []string {
	var out []string
	for _, m := range regexp.MustCompile("(?ms)^```"+lang+"\n(.*?)^```$").FindAllStringSubmatch(doc, -1) {
		out = append(out, m[1])
	}
	return out
}
