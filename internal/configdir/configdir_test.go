package configdir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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

// One table for both functions, as when they were one: the verb "init"
// goes to ForInit, every other verb to Resolve.
func TestResolveAndForInit(t *testing.T) {
	root := t.TempDir()
	withManifest := filepath.Join(root, "with")
	write(t, filepath.Join(withManifest, "install.yml"), "runtimes: {}\n")
	empty := filepath.Join(root, "empty")
	write(t, filepath.Join(empty, "notes.txt"), "x\n")
	def := filepath.Join(root, "userconfig", Name)
	defWith := filepath.Join(root, "userconfig-with", Name)
	write(t, filepath.Join(defWith, "sources.yml"), "directories: []\n")
	userConfig := func(dir string) string { return filepath.Dir(dir) }

	cases := []struct {
		name           string
		verb, arg, env string
		cwd, def       string
		want, wantErr  string
	}{
		{name: "init defaults to the user config dir", verb: "init", cwd: withManifest, def: def, want: def},
		{name: "init takes a dir", verb: "init", arg: "sub/cfg", cwd: root, def: def, want: filepath.Join(root, "sub", "cfg")},
		{name: "init honours the env var", verb: "init", env: empty, cwd: root, def: def, want: empty},
		{name: "env wins over cwd", verb: "up", env: defWith, cwd: withManifest, def: def, want: defWith},
		{name: "env without a manifest fails", verb: "up", env: empty, cwd: withManifest, def: def, wantErr: "no install.yml or sources.yml"},
		{name: "cwd with a manifest", verb: "up", cwd: withManifest, def: defWith, want: withManifest},
		{name: "default when cwd has none", verb: "status", cwd: empty, def: defWith, want: defWith},
		{name: "nothing found", verb: "up", cwd: empty, def: def, wantErr: "dotcrate init"},
		{name: "relative env resolves against cwd", verb: "up", env: "with", cwd: root, def: def, want: withManifest},
		{name: "init with relative env", verb: "init", env: "new", cwd: root, def: def, want: filepath.Join(root, "new")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(k string) string {
				if k == Env {
					return c.env
				}
				return ""
			}
			var got string
			var err error
			if c.verb == "init" {
				got = ForInit(c.arg, getenv, c.cwd, userConfig(c.def))
			} else {
				got, err = Resolve(getenv, c.cwd, userConfig(c.def))
			}
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, c.wantErr)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// A Mac follows the rule that Go has for Linux (ADR 0025), so on Linux
// UserDir must agree with Go, also on what it refuses.
func TestUserDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Go decides there: %AppData%")
	}
	home, elsewhere := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	for _, c := range []struct{ xdg, want string }{
		{"", filepath.Join(home, ".config")},
		{elsewhere, elsewhere},
		{"relative", ""}, // refused
	} {
		t.Setenv("XDG_CONFIG_HOME", c.xdg)
		got, err := UserDir(home)
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("XDG_CONFIG_HOME=%q: got %q, %v; want %q", c.xdg, got, err, c.want)
		}
		if std, stdErr := os.UserConfigDir(); runtime.GOOS == "linux" && (got != std || (err == nil) != (stdErr == nil)) {
			t.Errorf("XDG_CONFIG_HOME=%q: got %q, %v; Go says %q, %v", c.xdg, got, err, std, stdErr)
		}
	}
}
