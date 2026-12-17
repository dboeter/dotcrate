package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Tree is a read-only checkout of one commit of a remote repository,
// made to browse its components before anything is vendored. Close
// removes it.
type Tree struct {
	Dir    string // the checkout, outside the config directory
	Ref    string // the ref asked for, or the remote's default branch
	Commit string // the commit checked out
}

// Close removes the checkout. It is safe on a nil Tree.
func (t *Tree) Close() {
	if t != nil && t.Dir != "" {
		_ = os.RemoveAll(t.Dir)
	}
}

// Preview shallow-clones ref of the git repository at url into a temp
// directory: vendir stays the fetcher for what sources.yml pins, and a
// preview never touches upstream/. An empty ref takes the remote's
// default branch and reports its name. git's own prompts are off and
// ssh runs in batch mode unless the user set their own ssh command (a
// prompt would hang an interface); ctx ending kills git.
func Preview(ctx context.Context, url, ref string) (_ *Tree, err error) {
	switch {
	case url == "":
		return nil, errors.New("no repository URL")
	case strings.HasPrefix(url, "-"), strings.HasPrefix(ref, "-"):
		return nil, fmt.Errorf("refusing a URL or ref that starts with '-': %q %q", url, ref)
	case strings.ContainsAny(url+ref, "\n\x00"):
		return nil, errors.New("URL or ref holds a newline or NUL")
	}
	if ref == "" {
		if ref, err = defaultBranch(ctx, url); err != nil {
			return nil, err
		}
	}
	dir, err := os.MkdirTemp("", "dotcrate-preview-")
	if err != nil {
		return nil, err
	}
	t := &Tree{Dir: dir, Ref: ref}
	defer func() {
		if err != nil {
			t.Close()
		}
	}()
	if _, err := git(ctx, dir, "init", "-q"); err != nil {
		return nil, err
	}
	target := "FETCH_HEAD"
	if _, err := git(ctx, dir, "fetch", "-q", "--depth", "1", "--", url, ref); err != nil {
		// a protocol v0 server refuses a commit no ref points at (a pin
		// whose branch moved on); fetch every branch and tag without
		// file contents instead, then check the commit out
		if !isSHA(ref) {
			return nil, err
		}
		if _, ferr := git(ctx, dir, "fetch", "-q", "--filter=blob:none", "--", url,
			"+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*"); ferr != nil {
			return nil, errors.Join(err, ferr)
		}
		target = ref
	}
	if _, err := git(ctx, dir, "-c", "advice.detachedHead=false", "checkout", "-q", target); err != nil {
		return nil, err
	}
	out, err := git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	t.Commit = strings.TrimSpace(out)
	return t, nil
}

// isSHA reports whether ref is a full SHA-1 or SHA-256 commit id.
func isSHA(ref string) bool {
	if len(ref) != 40 && len(ref) != 64 {
		return false
	}
	return strings.Trim(ref, "0123456789abcdef") == ""
}

// defaultBranch asks the remote which branch its HEAD names.
func defaultBranch(ctx context.Context, url string) (string, error) {
	out, err := git(ctx, "", "ls-remote", "--symref", "--", url, "HEAD")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
			if branch, _, ok := strings.Cut(rest, "\tHEAD"); ok {
				return branch, nil
			}
		}
	}
	return "", fmt.Errorf("%s names no default branch; pass a ref", url)
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(withoutRepo(os.Environ()), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		// ssh asks for passphrases and host keys on the tty, not through git
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return "", fmt.Errorf("git %s: %w", args[0], cerr)
		}
		return "", fmt.Errorf("git %s: %w\n%s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
