package fetch

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitRepo makes a local repository on branch trunk holding files and
// returns its file:// URL and head commit.
func gitRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	putFiles(t, dir, files)
	for _, args := range [][]string{
		{"init", "-q", "-b", "trunk"},
		{"add", "-A"},
		{"-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "init"},
		{"tag", "v1"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(dir)}
	if !strings.HasPrefix(u.Path, "/") { // C:/x on Windows
		u.Path = "/" + u.Path
	}
	return u.String(), strings.TrimSpace(string(out))
}

// repoDir is the directory of a file:// URL that gitRepo returned.
func repoDir(u string) string {
	dir := filepath.FromSlash(strings.TrimPrefix(u, "file://"))
	if drive := strings.TrimPrefix(dir, `\`); filepath.VolumeName(drive) != "" {
		return drive // /C:/x on Windows
	}
	return dir
}

func TestPreviewChecksOutTheDefaultBranch(t *testing.T) {
	u, head := gitRepo(t, map[string]string{"skills/a/SKILL.md": "a"})
	tree, err := Preview(context.Background(), u, "")
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Ref != "trunk" || tree.Commit != head {
		t.Fatalf("ref %q commit %q, want trunk %s", tree.Ref, tree.Commit, head)
	}
	if data, err := os.ReadFile(filepath.Join(tree.Dir, "skills", "a", "SKILL.md")); err != nil || string(data) != "a" {
		t.Fatalf("checkout: %q, %v", data, err)
	}
	dir := tree.Dir
	tree.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("Close left %s: %v", dir, err)
	}
}

func TestPreviewOfANamedRef(t *testing.T) {
	u, head := gitRepo(t, map[string]string{"x.md": "x"})
	tree, err := Preview(context.Background(), u, "v1")
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Ref != "v1" || tree.Commit != head {
		t.Fatalf("ref %q commit %q", tree.Ref, tree.Commit)
	}
}

func TestPreviewRefusesFlagShapedArgumentsAndBadRefs(t *testing.T) {
	u, _ := gitRepo(t, map[string]string{"x.md": "x"})
	for _, tc := range [][2]string{{"--upload-pack=touch /tmp/x", ""}, {u, "--output=x"}, {"", ""}, {u, "no-such-ref"}} {
		if tree, err := Preview(context.Background(), tc[0], tc[1]); err == nil {
			tree.Close()
			t.Errorf("Preview(%q, %q) succeeded", tc[0], tc[1])
		}
	}
}

// A protocol v0 server refuses a want for a commit no ref points at
// (uploadpack.allowReachableSHA1InWant is off by default); a source's
// pin is often such a commit once its branch moved on.
func TestPreviewOfAPinnedCommitBehindItsBranchOverProtocolV0(t *testing.T) {
	u, old := gitRepo(t, map[string]string{"skills/a/SKILL.md": "a"})
	dir := repoDir(u)
	putFiles(t, dir, map[string]string{"skills/b/SKILL.md": "b"})
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "two"}, {"tag", "-d", "v1"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.version")
	t.Setenv("GIT_CONFIG_VALUE_0", "0")
	tree, err := Preview(context.Background(), u, old)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Commit != old {
		t.Fatalf("commit %s, want %s", tree.Commit, old)
	}
	if _, err := os.Stat(filepath.Join(tree.Dir, "skills", "b")); !os.IsNotExist(err) {
		t.Fatal("checked out the branch tip, not the pinned commit")
	}
}

// A dotcrate started from a git hook inherits GIT_DIR. Preview's git must
// work in its own temp dir, not in that repository.
func TestPreviewIgnoresAnInheritedRepository(t *testing.T) {
	u, head := gitRepo(t, map[string]string{"skills/a/SKILL.md": "a"})
	inherited := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "--bare", inherited).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Setenv("GIT_DIR", inherited)
	tree, err := Preview(context.Background(), u, "")
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Commit != head {
		t.Fatalf("commit %q, want %s", tree.Commit, head)
	}
	if _, err := os.Stat(filepath.Join(inherited, "FETCH_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("Preview fetched into the inherited repository: %v", err)
	}
}
