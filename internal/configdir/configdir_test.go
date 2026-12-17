package configdir

import (
	"os"
	"path/filepath"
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
				got, err = ForInit(c.arg, getenv, c.cwd, userConfig(c.def))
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

// An installation from rig: its default directory and its variable keep
// working, and two configs or two different variables are refused.
func TestLegacyConfigLocations(t *testing.T) {
	root := t.TempDir()
	mk := func(base, name string) string {
		dir := filepath.Join(root, base, name)
		write(t, filepath.Join(dir, "install.yml"), "runtimes: {}\n")
		return dir
	}
	legacy := mk("legacy", LegacyName)
	both := mk("both", Name)
	bothLegacy := mk("both", LegacyName)
	cwd := filepath.Join(root, "cwd")
	write(t, filepath.Join(cwd, "notes.txt"), "x\n")
	fresh := filepath.Join(root, "fresh")

	cases := []struct {
		name            string
		env, legacyEnv  string
		userConfig      string
		init            bool
		want, wantError string
	}{
		{name: "legacy default", userConfig: "legacy", want: legacy},
		{name: "both defaults", userConfig: "both", wantError: "two configs"},
		{name: "a variable settles two defaults", userConfig: "both", env: bothLegacy, want: bothLegacy},
		{name: "legacy variable", userConfig: "fresh", legacyEnv: both, want: both},
		{name: "legacy variable without a manifest", userConfig: "legacy", legacyEnv: cwd, wantError: LegacyEnv + "="},
		{name: "both variables, one directory", userConfig: "fresh", env: both, legacyEnv: both + string(filepath.Separator), want: both},
		{name: "both variables, two directories", userConfig: "fresh", env: both, legacyEnv: legacy, wantError: "different configs"},
		{name: "init beside a legacy config", init: true, userConfig: "legacy", wantError: "already holds a config"},
		{name: "init in a fresh home", init: true, userConfig: "fresh", want: filepath.Join(fresh, Name)},
		{name: "init with the legacy variable", init: true, userConfig: "legacy", legacyEnv: fresh, want: fresh},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(k string) string { return map[string]string{Env: c.env, LegacyEnv: c.legacyEnv}[k] }
			userConfig := filepath.Join(root, c.userConfig)
			got, err := Resolve(getenv, cwd, userConfig)
			if c.init {
				got, err = ForInit("", getenv, cwd, userConfig)
			}
			if c.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantError) {
					t.Fatalf("got %q, %v; want an error with %q", got, err, c.wantError)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}
