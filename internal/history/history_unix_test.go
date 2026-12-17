//go:build unix

package history

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFOInPlaceOfTheHistoryDoesNotHang(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan [2]error, 1)
	go func() {
		_, err := Load(path)
		done <- [2]error{err, Append(path, rec("acme", Applied, ""))}
	}()
	select {
	case errs := <-done:
		if errs[0] == nil || errs[1] == nil {
			t.Errorf("load %v, append %v", errs[0], errs[1])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waits for a writer")
	}
}
