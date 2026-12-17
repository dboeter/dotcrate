package flock

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSecondAcquireFailsNamingHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	release, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Acquire(path)
	if err == nil {
		t.Fatal("second acquire succeeded while the lock was held")
	}
	if !strings.Contains(err.Error(), "PID "+strconv.Itoa(os.Getpid())) {
		t.Fatalf("error %q does not name the holder", err)
	}
	release()
	release2, err := Acquire(path)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	release2()
}

// matrix: proceed
func TestLockLeftByDeadProcessIsTakenOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	child := exec.Command(os.Args[0], "-test.run=^TestHolderProcess$")
	child.Env = append(os.Environ(), "FLOCK_TEST_HOLD="+path)
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if line, _ := bufio.NewReader(stdout).ReadString('\n'); line != "held\n" {
		_ = child.Process.Kill()
		t.Fatalf("holder process said %q, want held", line)
	}
	if _, err := Acquire(path); !errors.Is(err, ErrHeld) {
		t.Fatalf("acquire beside a live holder: err = %v, want ErrHeld", err)
	}
	// kill, not exit: the holder never runs its release
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	// Windows frees a dead process's locks asynchronously, so allow a moment.
	deadline := time.Now().Add(5 * time.Second)
	for {
		release, err := Acquire(path)
		if err == nil {
			release()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("lock of a killed holder not taken over: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestHolderProcess is the child half of the test above: it takes the
// lock, reports it, and blocks until killed.
func TestHolderProcess(t *testing.T) {
	path := os.Getenv("FLOCK_TEST_HOLD")
	if path == "" {
		t.Skip("helper process only")
	}
	if _, err := Acquire(path); err != nil {
		t.Fatal(err)
	}
	fmt.Println("held")
	_, _ = io.ReadAll(os.Stdin)
}

func TestSharedHoldersCoexistAndBlockExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	r1, err := AcquireShared(path)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := AcquireShared(path)
	if err != nil {
		t.Fatalf("second shared acquire: %v", err)
	}
	_, err = Acquire(path)
	if !errors.Is(err, ErrHeld) {
		t.Fatalf("exclusive acquire under readers: err = %v, want ErrHeld", err)
	}
	// readers write no PID, so the error must not name a stale one
	if strings.Contains(err.Error(), "PID") {
		t.Fatalf("error %q names a PID although only readers hold the lock", err)
	}
	r1()
	r2()
	release, err := Acquire(path)
	if err != nil {
		t.Fatalf("exclusive acquire after readers left: %v", err)
	}
	release()
}

func TestExclusiveHolderBlocksSharedNamingHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	release, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = AcquireShared(path)
	if !errors.Is(err, ErrHeld) || !strings.Contains(err.Error(), "PID "+strconv.Itoa(os.Getpid())) {
		t.Fatalf("shared acquire under a writer: err = %v, want ErrHeld naming the PID", err)
	}
	release()
	// release clears the PID, so a later reader-only conflict names none
	if data, _ := os.ReadFile(path); len(data) != 0 {
		t.Fatalf("lock file holds %q after release, want empty", data)
	}
}
