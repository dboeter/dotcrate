package fetch

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/x/term"
)

// RepoEnv names the variables through which git inherits a repository
// from its parent: git exports them to hooks and to rebase --exec. Git
// run with them set works in that repository, whatever its directory.
// The list is `git rev-parse --local-env-vars` minus GIT_CONFIG*, which
// carry the user's settings and must survive.
var RepoEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_COMMON_DIR",
	"GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE", "GIT_PREFIX",
}

// withoutRepo returns env minus RepoEnv, for git and vendir children
// that work in directories of their own.
func withoutRepo(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(RepoEnv, k)
	})
}

var noPrompts atomic.Bool

// NoPrompts keeps every later fetch from asking for a login. An interface
// calls it: a question in the terminal it was started from, or under its
// own screen, is one that nobody sees and the fetch waits for.
func NoPrompts() { noPrompts.Store(true) }

// childEnv is the environment of vendir. Its git may ask for a login only
// when a person at a terminal ran the command.
func childEnv(ctx context.Context) []string {
	env := withoutRepo(os.Environ())
	if noPrompts.Load() || !term.IsTerminal(os.Stdin.Fd()) {
		env = withoutPrompts(ctx, env)
	}
	return env
}

// withoutPrompts makes git and ssh fail where they would ask. ssh asks
// for passphrases and host keys on the terminal, not through git; a
// command the user chose for it stays. An askpass program goes, also from
// GIT_ASKPASS: an editor's terminal sets that for every script started in
// it, and the program opens a window. A credential helper still works.
func withoutPrompts(ctx context.Context, env []string) []string {
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "GIT_ASKPASS=") })
	// empty, not unset: git would try SSH_ASKPASS next
	env = addGitConfig(env, [2]string{"core.askPass", ""})
	if os.Getenv("GIT_SSH_COMMAND") != "" || os.Getenv("GIT_SSH") != "" {
		return env
	}
	own := exec.CommandContext(ctx, "git", "config", "--get", "core.sshCommand")
	own.Dir, own.Env = os.TempDir(), env
	if out, err := own.Output(); err == nil && len(strings.TrimSpace(string(out))) > 0 {
		return env
	}
	return append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
}

// withGitConfig returns env with git settings, which ride GIT_CONFIG_*
// after any the user already set. Files always come out with the line
// ends of the repository: Git for Windows writes CRLF by default, and
// the same commit would then need another approval on each system.
func withGitConfig(env []string, settings ...[2]string) []string {
	return addGitConfig(env, append(settings, [2]string{"core.autocrlf", "false"}, [2]string{"core.eol", "lf"})...)
}

func addGitConfig(env []string, settings ...[2]string) []string {
	n := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GIT_CONFIG_COUNT="); ok {
			n, _ = strconv.Atoi(v)
		}
	}
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "GIT_CONFIG_COUNT=") })
	for i, kv := range settings {
		out = append(out,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n+i, kv[0]),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n+i, kv[1]))
	}
	return append(out, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+len(settings)))
}
