// Package configdir picks the config directory a dotcrate binary runs
// against, so that dotcrate and dotcrate-ui find the same one
// (docs/architecture/README.md, Pipeline).
package configdir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Name names the default config directory under os.UserConfigDir; Env
// is the variable that overrides it. LegacyName and LegacyEnv are what
// the tool used as rig: an installation from then keeps working where it
// is (docs/plans/dotcrate-upgrade.md).
const (
	Name       = "dotcrate"
	Env        = "DOTCRATE_CONFIG"
	LegacyName = "rig"
	LegacyEnv  = "RIG_CONFIG"
)

// Resolve picks the config directory of every verb but init: the one the
// environment names, else cwd when it holds a manifest, else the default
// directory, under its name or its legacy name. It fails when none of
// those is a config, and when both default directories are.
func Resolve(getenv func(string) string, cwd, userConfigDir string) (string, error) {
	env, name, err := fromEnv(getenv, cwd)
	if err != nil {
		return "", err
	}
	if env != "" {
		if !hasManifest(env) {
			return "", fmt.Errorf("%s=%s holds no install.yml or sources.yml", name, env)
		}
		return env, nil
	}
	if hasManifest(cwd) {
		return cwd, nil
	}
	def, legacy := filepath.Join(userConfigDir, Name), filepath.Join(userConfigDir, LegacyName)
	switch inDef, inLegacy := hasManifest(def), hasManifest(legacy); {
	case inDef && inLegacy:
		return "", fmt.Errorf("two configs: %s and %s (from rig); set %s to the one to use, or move the other away", def, legacy, Env)
	case inDef:
		return def, nil
	case inLegacy:
		return legacy, nil
	}
	return "", fmt.Errorf("no config in %s or %s: run `dotcrate init`, or set %s", cwd, def, Env)
}

// ForInit picks the directory dotcrate init writes to: arg, else the one
// the environment names, else the default directory. It never picks the
// current directory implicitly, and the directory need not exist. It
// refuses the default while the legacy default holds a config: every
// later verb would find two.
func ForInit(arg string, getenv func(string) string, cwd, userConfigDir string) (string, error) {
	if arg != "" {
		return absFrom(cwd, arg), nil
	}
	env, _, err := fromEnv(getenv, cwd)
	if err != nil || env != "" {
		return env, err
	}
	if legacy := filepath.Join(userConfigDir, LegacyName); hasManifest(legacy) {
		return "", fmt.Errorf("init: %s already holds a config (from rig), and dotcrate uses it; to start another, name its directory: dotcrate init <dir>", legacy)
	}
	return filepath.Join(userConfigDir, Name), nil
}

// fromEnv returns the config directory the environment names and the
// variable that names it, or nothing. Both variables may be set only to
// the same directory: picking one could run against the wrong config.
func fromEnv(getenv func(string) string, cwd string) (dir, name string, err error) {
	dir, legacy := absFrom(cwd, getenv(Env)), absFrom(cwd, getenv(LegacyEnv))
	switch {
	case dir != "" && legacy != "" && !sameDir(dir, legacy):
		return "", "", fmt.Errorf("%s=%s and %s=%s name different configs; unset one", Env, dir, LegacyEnv, legacy)
	case dir != "":
		return dir, Env, nil
	case legacy != "":
		return legacy, LegacyEnv, nil
	}
	return "", "", nil
}

func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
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

func hasManifest(dir string) bool {
	for _, f := range []string{"install.yml", "sources.yml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		} else if !errors.Is(err, os.ErrNotExist) {
			return true // unreadable but present: let the verb report it
		}
	}
	return false
}
