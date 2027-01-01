package vet

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/plan"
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

// TestDigestFormat pins sha256-v1 against bytes built here: paths sorted
// by their bytes, each file as path NUL length NUL content.
func TestDigestFormat(t *testing.T) {
	files := map[string][]byte{
		"b.md":      []byte("bee\n"),
		"SKILL.md":  []byte("---\nname: x\n---\n"),
		"sub/a.txt": []byte(""),
		"sub-a.txt": []byte("dash"),
	}
	h := sha256.New()
	// "SKILL.md" < "b.md" < "sub-a.txt" < "sub/a.txt" by bytes ('-' 0x2d < '/' 0x2f)
	for _, p := range []string{"SKILL.md", "b.md", "sub-a.txt", "sub/a.txt"} {
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write([]byte(itoa(len(files[p]))))
		h.Write([]byte{0})
		h.Write(files[p])
	}
	want := "sha256-v1:" + hex.EncodeToString(h.Sum(nil))
	if got := DigestFiles(files); got != want {
		t.Fatalf("DigestFiles = %s, want %s", got, want)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// fixture is a config with one own skill and one vendored skill, both
// selected for claude.
func fixture(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	write(t, filepath.Join(repo, "skills", "mine", "SKILL.md"), "---\nname: mine\ndescription: d\n---\n")
	write(t, filepath.Join(repo, "upstream", "src", "skills", "theirs", "SKILL.md"), "---\nname: theirs\ndescription: d\n---\n")
	write(t, filepath.Join(repo, "upstream", "src", "skills", "theirs", "ref", "x.md"), "x\n")
	write(t, filepath.Join(repo, "upstream", "src", "skills", "other", "SKILL.md"), "---\nname: other\ndescription: d\n---\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [mine, theirs]\n")
	return repo
}

func TestGateRefusesUnapprovedVendoredOnly(t *testing.T) {
	repo := fixture(t)
	cfg := plan.Config{RepoRoot: repo}
	err := Gate(cfg)
	if err == nil {
		t.Fatal("Gate passed with an unapproved vendored component")
	}
	if !strings.Contains(err.Error(), "src/theirs") || strings.Contains(err.Error(), "own/mine") || strings.Contains(err.Error(), "src/other") {
		t.Fatalf("Gate error names the wrong components: %v", err)
	}
	if !errors.Is(err, ErrUnapproved) || !strings.HasPrefix(err.Error(), "install refused: 1 selected vendored component(s) not approved;") {
		t.Fatalf("Gate refusal = %v; want ErrUnapproved with the same message", err)
	}
	pending, err := Pending(cfg)
	if err != nil || len(pending) != 1 {
		t.Fatalf("Pending = %v, %v; want one", pending, err)
	}
	if err := Append(repo, pending[0].Entry("2026-11-15")); err != nil {
		t.Fatal(err)
	}
	if err := Gate(cfg); err != nil {
		t.Fatalf("Gate after approval: %v", err)
	}
	// an edit under upstream/ needs a new approval
	write(t, filepath.Join(repo, "upstream", "src", "skills", "theirs", "ref", "x.md"), "changed\n")
	if err := Gate(cfg); err == nil {
		t.Fatal("Gate passed after the approved files changed")
	}
}

func TestLedgerToleratesOrderAndDuplicates(t *testing.T) {
	repo := t.TempDir()
	d := "sha256-v1:" + strings.Repeat("a", 64)
	e := "sha256-v1:" + strings.Repeat("b", 64)
	write(t, LedgerPath(repo), "# comment\n\n"+e+" src/y abc123 2026-11-15\n"+d+" src/x - 2026-11-14\n"+e+" src/y abc123 2026-11-15\n")
	l, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !l.Approved(d) || !l.Approved(e) || l.Approved("sha256-v1:"+strings.Repeat("c", 64)) {
		t.Fatalf("Approved wrong: %v", l)
	}
}

func TestLedgerMissingIsEmpty(t *testing.T) {
	l, err := Load(t.TempDir())
	if err != nil || l.Approved("x") {
		t.Fatalf("Load missing = %v, %v", l, err)
	}
}

// matrix: block
func TestLedgerMalformedLineFails(t *testing.T) {
	for _, line := range []string{
		"sha256-v1:short src/x - 2026-11-15",
		"md5:" + strings.Repeat("a", 64) + " src/x - 2026-11-15",
		"sha256-v1:" + strings.Repeat("a", 64) + " noslash - 2026-11-15",
		"sha256-v1:" + strings.Repeat("a", 64) + " src/x -",
		"sha256-v1:" + strings.Repeat("a", 64) + " src/x - 15-11-2026",
	} {
		repo := t.TempDir()
		write(t, LedgerPath(repo), line+"\n")
		if _, err := Load(repo); err == nil {
			t.Errorf("Load accepted %q", line)
		}
		if err := Gate(plan.Config{RepoRoot: repo}); err == nil {
			t.Errorf("Gate accepted a ledger with %q", line)
		} else if errors.Is(err, ErrUnapproved) {
			t.Errorf("Gate error for a bad ledger matches ErrUnapproved: %v", err)
		}
	}
}

func TestAppendKeepsExistingLines(t *testing.T) {
	repo := t.TempDir()
	d := "sha256-v1:" + strings.Repeat("a", 64)
	write(t, LedgerPath(repo), d+" src/x - 2026-11-14") // no trailing newline
	e := Entry{Digest: "sha256-v1:" + strings.Repeat("b", 64), Key: "src/y", Pin: "abc", Date: "2026-11-15"}
	if err := Append(repo, e); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(LedgerPath(repo))
	want := d + " src/x - 2026-11-14\n" + e.Digest + " src/y abc 2026-11-15\n"
	if string(data) != want {
		t.Fatalf("ledger = %q, want %q", data, want)
	}
}

// A name with whitespace still writes a line Load reads back: an
// unreadable line would make every later install refuse.
func TestAppendRoundTripsANameWithSpaces(t *testing.T) {
	repo := t.TempDir()
	e := Entry{Digest: "sha256-v1:" + strings.Repeat("c", 64), Key: "my src/odd name", Pin: "", Date: "2026-11-15"}
	if err := Append(repo, e); err != nil {
		t.Fatal(err)
	}
	l, err := Load(repo)
	if err != nil || !l.Approved(e.Digest) {
		t.Fatalf("Load after Append = %v, %v", l, err)
	}
	if err := Append(repo, Entry{Digest: e.Digest, Key: "no-slash", Pin: "-", Date: "2026-11-15"}); err == nil {
		t.Fatal("Append wrote a line Load rejects")
	}
}

func TestOwnDirLinkedIntoUpstreamIsVendored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	repo := t.TempDir()
	write(t, filepath.Join(repo, "upstream", "src", "skills", "theirs", "SKILL.md"), "---\nname: theirs\ndescription: d\n---\n")
	// discovery skips a linked skill directory, but follows a linked skills/
	if err := os.Symlink(filepath.Join(repo, "upstream", "src", "skills"), filepath.Join(repo, "skills")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [theirs]\n")
	err := Gate(plan.Config{RepoRoot: repo})
	if err == nil || !strings.Contains(err.Error(), "own/theirs") {
		t.Fatalf("Gate = %v; want own/theirs refused as vendored", err)
	}
}

// matrix: block
func TestVendoredWithSymlinkIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	repo := fixture(t)
	dir := filepath.Join(repo, "upstream", "src", "skills", "theirs")
	if err := os.Symlink("ref/x.md", filepath.Join(dir, "a\nlink.md")); err != nil {
		t.Fatal(err)
	}
	c := components.Component{Type: components.Skill, Name: "theirs", Origin: "src", Path: dir}
	// a refusal takes one line, whatever a file is called
	if _, err := Digest(repo, c); err == nil || !strings.Contains(err.Error(), `a\nlink.md`) {
		t.Fatalf("Digest = %v; want a refusal naming link.md", err)
	}
	if err := Gate(plan.Config{RepoRoot: repo}); err == nil || !strings.Contains(err.Error(), `a\nlink.md`) {
		t.Fatalf("Gate = %v; want a refusal naming link.md", err)
	}

	// a source that ships its skills/ as a link out of upstream/
	outside := t.TempDir()
	write(t, filepath.Join(outside, "far", "SKILL.md"), "---\nname: far\ndescription: d\n---\n")
	if err := os.MkdirAll(filepath.Join(repo, "upstream", "src2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "upstream", "src2", "skills")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [far]\n")
	if err := Gate(plan.Config{RepoRoot: repo}); err == nil || !strings.Contains(err.Error(), "resolves outside upstream/") {
		t.Fatalf("Gate = %v; want src2/far refused as resolving outside upstream/", err)
	}
}

// The config directory can be a link. A refusal names the file by the path that
// the caller has, as everything else that is said of the component does.
func TestARefusalNamesTheFileBelowThePathOfItsComponent(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink(fixture(t), repo); err != nil {
		t.Skip(err)
	}
	dir := filepath.Join(repo, "upstream", "src", "skills", "theirs")
	link := filepath.Join(dir, "ref", "l.md")
	if err := os.Symlink("x.md", link); err != nil {
		t.Fatal(err)
	}
	_, err := Digest(repo, components.Component{Type: components.Skill, Name: "theirs", Origin: "src", Path: dir})
	if err == nil || !strings.Contains(err.Error(), link+" is not a regular file") {
		t.Fatalf("Digest = %v; want a refusal of %s", err, link)
	}
}

func TestOwnFileLinkedIntoUpstreamIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	repo := fixture(t)
	if err := os.Symlink(filepath.Join(repo, "upstream", "src", "skills", "theirs", "ref", "x.md"), filepath.Join(repo, "skills", "mine", "x.md")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [mine]\n")
	if err := Gate(plan.Config{RepoRoot: repo}); err == nil || !strings.Contains(err.Error(), "own/mine") {
		t.Fatalf("Gate = %v; want own/mine refused", err)
	}
}

func TestAgentDigestUsesFileName(t *testing.T) {
	repo := t.TempDir()
	p := filepath.Join(repo, "upstream", "src", "agents", "rev.md")
	write(t, p, "---\nname: rev\ndescription: d\n---\n")
	c := components.Component{Type: components.Agent, Name: "rev", Origin: "src", Path: p}
	got, err := Digest(repo, c)
	if err != nil {
		t.Fatal(err)
	}
	if want := DigestFiles(map[string][]byte{"rev.md": []byte("---\nname: rev\ndescription: d\n---\n")}); got != want {
		t.Fatalf("Digest = %s, want %s", got, want)
	}
}
