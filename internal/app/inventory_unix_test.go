//go:build unix

package app

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// No FIFO makes the inventory wait for a writer: not one in place of the
// install records, and not one anywhere a runtime keeps configuration.
func TestInventoryDoesNotWaitOnAFIFO(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	write(t, filepath.Join(dir, "skills", "x", "SKILL.md"), "a")
	for _, p := range []string{
		filepath.Join(home, ".dotcrate", "state.json"),
		filepath.Join(dir, "skills", "pipe"), filepath.Join(dir, "skills", "x", "pipe"), filepath.Join(dir, "skills", "y", "SKILL.md"),
		filepath.Join(dir, "agents", "p.md"), filepath.Join(dir, "settings.json"), filepath.Join(dir, "CLAUDE.md"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		v   InventoryView
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := Inventory(context.Background(), home)
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.v.RecordsError == "" {
			t.Fatalf("err = %v, RecordsError = %q", r.err, r.v.RecordsError)
		}
		rt := runtimeOf(t, r.v, "claude")
		skills := locationAt(t, rt, filepath.Join(dir, "skills"))
		want(t, itemNamed(t, skills, "x"), FoundIncomplete, OwnerUncertain)
		for _, n := range []string{"pipe", "y"} {
			want(t, itemNamed(t, skills, n), FoundUnsupported, OwnerUncertain)
		}
		want(t, itemNamed(t, locationAt(t, rt, filepath.Join(dir, "agents")), "p"), FoundUnsupported, OwnerUncertain)
		for _, p := range []string{"settings.json", "CLAUDE.md"} {
			if l := locationAt(t, rt, filepath.Join(dir, p)); l.State != FoundUnsupported {
				t.Errorf("%s = %+v", p, l)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the inventory hangs on a FIFO")
	}
}

// A file swapped for a FIFO between the look and the open is an error,
// not a wait.
func TestOpenSameDoesNotWaitOnAFIFO(t *testing.T) {
	s := &scanner{home: t.TempDir()}
	p := filepath.Join(s.home, "f")
	write(t, p, "x")
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := s.openSame(p, info)
		if err == nil {
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("the FIFO was taken for the file")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("openSame hangs on a FIFO")
	}
}
