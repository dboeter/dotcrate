package manifest

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// windowsLock is what vendir v0.47.0 writes on Windows, for a config with
// a nested source. DotCrate v0.1.0 kept it like this.
const windowsLock = `apiVersion: vendir.k14s.io/v1alpha1
directories:
- contents:
  - git:
      commitTitle: 'fix: C:\temp\x…'
      sha: 1111111111111111111111111111111111111111
      tags:
      - v1\2
    path: acme\skills
  - git:
      commitTitle: init
      sha: 2222222222222222222222222222222222222222
    path: flat
  path: upstream
kind: LockConfig
`

var unixLock = strings.Replace(windowsLock, `acme\skills`, "acme/skills", 1)

func TestLockPathsConvertByteForByte(t *testing.T) {
	for name, in := range map[string]string{"windows": windowsLock, "unix": unixLock} {
		if got, err := PortableLock([]byte(in)); err != nil || string(got) != unixLock {
			t.Errorf("portable from %s: %v\n%s", name, err, got)
		}
		if got, err := NativeLock([]byte(in), '\\'); err != nil || string(got) != windowsLock {
			t.Errorf("windows from %s: %v\n%s", name, err, got)
		}
	}
	if got, err := PortableLock(nil); err != nil || len(got) != 0 {
		t.Errorf("empty lock: %q %v", got, err)
	}
	if _, err := PortableLock([]byte("a: [")); err == nil {
		t.Error("converted a lock that does not parse")
	}
}

// A lock that a person or another tool wrote in another YAML style.
func TestLockPathsConvertInEveryStyle(t *testing.T) {
	const head = "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\r\n"
	for _, entry := range []string{
		`- {path: upstream, contents: [{git: {sha: "é"}, path: acme/skills}]}`,
		`- {path: upstream, contents: [{git: {sha: "é"}, path: 'acme/skills'}]}`,
		`- {path: upstream, contents: [{git: {sha: "é"}, path: "acme/skills"}]}`,
	} {
		native, err := NativeLock([]byte(head+entry), '\\')
		if err != nil {
			t.Fatal(err)
		}
		pins := map[string]string{}
		if err := parseLockPins(native, pins); err != nil || pins["upstream/acme/skills"] != "é" || !strings.Contains(string(native), `\`) {
			t.Errorf("%s became %s: %v %v", entry, native, pins, err)
		}
		if back, err := PortableLock(native); err != nil || strings.Contains(string(back), `\`) {
			t.Errorf("%s came back as %s, %v", entry, back, err)
		}
	}
}

func TestAWindowsLockReadsAsAnyOther(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "dotcrate.lock"), []byte(windowsLock), 0o644); err != nil {
		t.Fatal(err)
	}
	one, two := strings.Repeat("1", 40), strings.Repeat("2", 40)
	pins, err := LoadLockPins(repo)
	if want := map[string]string{"upstream/acme/skills": one, "upstream/flat": two}; err != nil || !maps.Equal(pins, want) {
		t.Errorf("pins %v, %v", pins, err)
	}
	if names, err := LoadLockNames(repo); err != nil || !slices.Equal(names, []string{"acme", "flat"}) {
		t.Errorf("names %v, %v", names, err)
	}
	if next, err := SetLockPins([]byte(windowsLock), map[string]string{"acme/skills": two}); err != nil || strings.Contains(string(next), one) {
		t.Errorf("moved pin: %v\n%s", err, next)
	}
	if _, err := AddLockPins([]byte(windowsLock), map[string]string{"acme/skills": two}); err == nil {
		t.Error("pinned a path twice")
	}
}
