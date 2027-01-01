//go:build unix

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/plan"
)

// inTime fails instead of hanging when fn waits for a writer.
func inTime(t *testing.T, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("it waits for a writer")
	}
}

func fifo(t *testing.T, p string) {
	t.Helper()
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A named pipe at a destination never makes a command wait.
func TestNamedPipeAtADestination(t *testing.T) {
	cfg, home := testEnv(t)
	inTime(t, func() { refusedUnread(t, cfg, home, func(dest string) { fifo(t, dest) }) })

	// in the place of a file an install placed and the plan dropped, it stays
	cfg, home = testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rec.Destination); err != nil {
		t.Fatal(err)
	}
	fifo(t, rec.Destination)
	inTime(t, func() {
		lines, err := ApplyInstall(cfg, home, nil)
		if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "a special file dotcrate did not place") {
			t.Errorf("prune = %q, %v", lines, err)
		}
	})
	if fi, err := os.Lstat(rec.Destination); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("the pipe is gone: %v", err)
	}
}

// Nobody knows the temp file that a write goes through, so an error names the
// file that install could not write.
func TestAFailedWriteNamesItsDestination(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in every directory")
	}
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")
	dir := filepath.Dir(rec.Destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	_, err := ApplyInstall(cfg, home, []plan.Record{rec})
	if err == nil || !strings.HasSuffix(err.Error(), ": write "+rec.Destination+": permission denied") || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("err = %v", err)
	}
}

// A dropped file without read access stops install before it writes. Root
// reads every file, so for root there is nothing to refuse.
func TestInstallChecksADroppedFileItCannotRead(t *testing.T) {
	cfg, home := testEnv(t)
	old, rec := renderRec(cfg, home, "old.md"), renderRec(cfg, home, "a.md")
	write(t, old.Source, "old")
	write(t, rec.Source, "a")
	if _, err := ApplyInstall(cfg, home, []plan.Record{old}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(old.Destination, 0); err != nil {
		t.Fatal(err)
	}
	_, err := ApplyInstall(cfg, home, []plan.Record{rec})
	_, serr := os.Lstat(rec.Destination)
	if refused, root := err != nil, os.Geteuid() == 0; refused == root || (serr == nil) != root {
		t.Errorf("install: %v; wrote the other file: %v", err, serr == nil)
	}
}
