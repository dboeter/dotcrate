package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// portableLock is the lock on every platform, byte for byte.
const portableLock = `apiVersion: vendir.k14s.io/v1alpha1
directories:
- contents:
  - git:
      commitTitle: init
      sha: SHA
      tags:
      - v1
    path: acme/skills
  - git:
      commitTitle: init
      sha: SHA
      tags:
      - v1
    path: flat
  path: upstream
kind: LockConfig
`

// nestedSource is a config with a content path below its source and one
// that is its source.
func nestedSource(t *testing.T) (repo, url, head string) {
	t.Helper()
	needVendir(t)
	url, head = gitRepo(t, map[string]string{"plugins/x/skills/a/SKILL.md": "a1\n", "f.md": "f1\n"})
	repo = t.TempDir()
	git := "        git:\n          url: " + url + "\n          ref: trunk\n"
	putFiles(t, repo, map[string]string{"sources.yml": "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
		"      - path: acme/skills\n" + git + "        newRootPath: plugins/x/skills\n        includePaths: [\"plugins/x/skills/{a,b}/**\"]\n" +
		"      - path: flat\n" + git + "        includePaths: [f.md]\n"})
	return repo, url, head
}

// Every sync takes a lock from either system, and from v0.1.0 on Windows,
// and leaves the same bytes on both.
func TestLockWorksOnEveryPlatform(t *testing.T) {
	repo, url, head := nestedSource(t)
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(repo, "dotcrate.lock")
	want := strings.ReplaceAll(portableLock, "SHA", head)
	if got := readFile(t, lock); got != want {
		t.Fatalf("update wrote\n%s\nwant\n%s", got, want)
	}
	snaps := t.TempDir()
	windows, err := manifest.NativeLock([]byte(want), '\\')
	if err != nil || string(windows) == want {
		t.Fatalf("no windows form: %v", err)
	}
	sources := []byte(readFile(t, filepath.Join(repo, "sources.yml")))
	skill := filepath.Join(repo, "upstream/acme/skills/a/SKILL.md")
	for _, form := range []string{want, string(windows)} {
		for name, sync := range map[string]func() error{
			"fetch":         func() error { _, err := Fetch(repo, snaps); return err },
			"update":        func() error { _, err := Update(repo, snaps); return err },
			"update source": func() error { _, err := UpdateSource(context.Background(), repo, snaps, "acme", ""); return err },
			"install": func() error {
				if err := os.RemoveAll(filepath.Join(repo, "upstream", "acme")); err != nil {
					return err
				}
				_, _, err := ForInstall(context.Background(), repo, snaps, nil)
				return err
			},
			"apply": func() error {
				_, err := ApplyPins(context.Background(), repo, snaps, "acme", map[string]string{"acme/skills": head})
				return err
			},
		} {
			putFiles(t, repo, map[string]string{"dotcrate.lock": form})
			if err := sync(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got := readFile(t, lock); got != want {
				t.Errorf("%s of\n%s\nleft\n%s", name, form, got)
			}
			if got := readFile(t, skill); got != "a1\n" {
				t.Errorf("%s: skill %q", name, got)
			}
		}
	}

	// staging takes the old form too, and a failed sync changes no byte
	next := commit(t, url, map[string]string{"plugins/x/skills/a/SKILL.md": "a2\n"}, "")
	putFiles(t, repo, map[string]string{"dotcrate.lock": string(windows)})
	st, err := Stage(context.Background(), repo, sources, windows, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.Pins["acme/skills"] != next || st.Current["acme/skills"] != head {
		t.Errorf("staged %v from %v", st.Pins, st.Current)
	}
	if _, err := ApplyPins(context.Background(), repo, snaps, "acme", map[string]string{"acme/skills": strings.Repeat("d", 40)}); err == nil {
		t.Error("applied a commit that does not exist")
	}
	if _, err := UpdateSource(context.Background(), repo, snaps, "acme", "no-such-ref"); err == nil {
		t.Error("updated to a ref that does not exist")
	}
	if got := readFile(t, lock); got != string(windows) {
		t.Errorf("failed syncs left\n%s", got)
	}
}

// The bytes of a commit decide its approval, so they are the same on
// every system, whatever line ends git is set to write.
func TestFetchKeepsTheLineEndsOfTheRepository(t *testing.T) {
	repo, url, _ := nestedSource(t)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.autocrlf")
	t.Setenv("GIT_CONFIG_VALUE_0", "true") // as Git for Windows sets it
	if _, err := Update(repo, ""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(repo, "upstream/acme/skills/a/SKILL.md")); got != "a1\n" {
		t.Errorf("vendored %q", got)
	}
	tree, err := Preview(context.Background(), url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if got := readFile(t, filepath.Join(tree.Dir, "f.md")); got != "f1\n" {
		t.Errorf("previewed %q", got)
	}
}

// A server that wants a login fails the fetch: nothing may wait for an
// answer in a window or terminal that nobody sees.
func TestFetchNeverWaitsForALogin(t *testing.T) {
	needVendir(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	// Like a script, the test has no terminal. The askpass program waits, as a
	// window does that nobody answers.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	asked := filepath.Join(t.TempDir(), "asked")
	t.Setenv("DOTCRATE_TEST_ASKPASS", asked)
	t.Setenv("DOTCRATE_TEST_ASKPASS_WAITS", "1")
	t.Setenv("GIT_ASKPASS", self)
	t.Setenv("SSH_ASKPASS", self)
	repo := t.TempDir()
	putFiles(t, repo, map[string]string{"sources.yml": "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
		"      - path: acme\n        git:\n          url: " + srv.URL + "/x.git\n          ref: main\n"})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err = UpdateContext(ctx, repo, "")
	if _, serr := os.Stat(asked); serr == nil {
		t.Error("the askpass program ran")
	}
	if err == nil || ctx.Err() != nil || !strings.Contains(err.Error(), "terminal prompts disabled") {
		t.Fatalf("update from a server that wants a login: %v", err)
	}
}

// No askpass program runs, wherever git would find it. Without
// withoutPrompts git starts each, which proves that the test can tell.
func TestWithoutPromptsAndAskpass(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, c := range []struct {
		name, git, ssh, config string
	}{
		{name: "GIT_ASKPASS", git: self},
		{name: "core.askPass", config: self},
		{name: "SSH_ASKPASS", ssh: self},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked, global := filepath.Join(t.TempDir(), "asked"), filepath.Join(t.TempDir(), "gitconfig")
			if c.config != "" {
				putFiles(t, filepath.Dir(global), map[string]string{"gitconfig": "[core]\n\taskPass = " + filepath.ToSlash(c.config) + "\n"})
			}
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			t.Setenv("DOTCRATE_TEST_ASKPASS", asked)
			t.Setenv("GIT_ASKPASS", c.git)
			if c.git == "" {
				_ = os.Unsetenv("GIT_ASKPASS") // t.Setenv puts it back; empty would stop git from asking
			}
			t.Setenv("SSH_ASKPASS", c.ssh)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			ran := func(env []string) bool {
				_ = os.Remove(asked)
				cmd := exec.CommandContext(ctx, "git", "credential", "fill")
				cmd.Dir, cmd.Env, cmd.WaitDelay = filepath.Dir(global), env, time.Second
				cmd.Stdin = strings.NewReader("protocol=https\nhost=example.invalid\n\n")
				_ = cmd.Run()
				_, err := os.Stat(asked)
				return err == nil
			}
			plain := withoutRepo(os.Environ())
			if !ran(append(slices.Clone(plain), "GIT_TERMINAL_PROMPT=0")) {
				t.Error("git starts no askpass program by itself, so this shows nothing")
			}
			if ran(withGitConfig(withoutPrompts(ctx, plain))) {
				t.Error("the askpass program ran")
			}
		})
	}
}

// An ssh command the user chose stays; without one, ssh may not ask.
func TestWithoutPromptsKeepsTheUsersSSH(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "none"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	batch := func() bool {
		return strings.Contains(strings.Join(withoutPrompts(context.Background(), os.Environ()), "\n"), "BatchMode=yes")
	}
	if !batch() {
		t.Error("ssh may ask")
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.sshCommand")
	t.Setenv("GIT_CONFIG_VALUE_0", "my-ssh")
	if batch() {
		t.Error("core.sshCommand is overridden")
	}
}
