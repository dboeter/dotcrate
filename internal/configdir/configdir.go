// Package configdir picks the config directory a dotcrate binary runs
// against, so that dotcrate and dotcrate-ui find the same one
// (docs/architecture/README.md, Pipeline).
package configdir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Name names the default config directory under UserDir; Env is the
// variable that overrides it.
const (
	Name = "dotcrate"
	Env  = "DOTCRATE_CONFIG"
)

// ErrNone: no config is in any of the places where one can be.
var ErrNone = errors.New("no config")

// Resolve picks the config directory of every verb but init: the one the
// environment names, else cwd when it holds a manifest, else the default
// directory. It fails when none of those is a config.
func Resolve(getenv func(string) string, cwd, userConfigDir string) (string, error) {
	if env := absFrom(cwd, getenv(Env)); env != "" {
		if !HasManifest(env) {
			return "", fmt.Errorf("%s=%s holds no install.yml or sources.yml", Env, env)
		}
		return env, nil
	}
	if HasManifest(cwd) {
		return cwd, nil
	}
	def := filepath.Join(userConfigDir, Name)
	if HasManifest(def) {
		return def, nil
	}
	return "", fmt.Errorf("%w in %s or %s: run `dotcrate init`, or set %s", ErrNone, cwd, def, Env)
}

// ForInit picks the directory dotcrate init writes to: arg, else the one
// the environment names, else the default directory. It never picks the
// current directory implicitly, and the directory need not exist.
func ForInit(arg string, getenv func(string) string, cwd, userConfigDir string) string {
	if arg != "" {
		return absFrom(cwd, arg)
	}
	if env := absFrom(cwd, getenv(Env)); env != "" {
		return env
	}
	return filepath.Join(userConfigDir, Name)
}

// UserDir returns the directory that holds the default config directory:
// %AppData% on Windows, elsewhere $XDG_CONFIG_HOME or else .config in home.
// os.UserConfigDir has another answer for a Mac (ADR 0025).
func UserDir(home string) (string, error) {
	if runtime.GOOS == "windows" {
		return os.UserConfigDir()
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		return filepath.Join(home, ".config"), nil
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("path in $XDG_CONFIG_HOME is relative")
	}
	return dir, nil
}

// absFrom resolves p against cwd: plan validation needs absolute paths.
func absFrom(cwd, p string) string {
	switch {
	case p == "":
		return ""
	case filepath.IsAbs(p):
		return filepath.Clean(p)
	}
	return filepath.Join(cwd, p)
}

// HasManifest reports whether dir is a config to the verbs.
func HasManifest(dir string) bool {
	for _, f := range []string{"install.yml", "sources.yml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		} else if !errors.Is(err, os.ErrNotExist) {
			return true // unreadable but present: let the verb report it
		}
	}
	return false
}
