// Package fetchtest lets a test binary stand in for vendir: it runs the
// real one and then changes a file behind it, as a fetch that brings in
// other bytes than the reviewed ones would. It is no shell script, so it
// runs on every platform. Only tests import it.
package fetchtest

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

const (
	realEnv = "DOTCRATE_TEST_REAL_VENDIR"
	opEnv   = "DOTCRATE_TEST_VENDIR_OP"
	fileEnv = "DOTCRATE_TEST_VENDIR_FILE"
)

// What the stand-in does to the file once the real vendir succeeded.
const (
	Append     = "append"     // adds a line that nobody reviewed
	Leak       = "leak"       // prints it and fails, as vendir prints its configuration before an error
	Unwritable = "unwritable" // puts a directory in its place, which no write survives
)

// Main is called first in TestMain. In a process that After's vendir
// started it acts as vendir and exits; otherwise it returns.
func Main() {
	real := os.Getenv(realEnv)
	if real == "" || filepath.Base(os.Args[0]) != vendirName() {
		return
	}
	cmd := exec.Command(real, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		fail(err)
	}
	if err := change(os.Getenv(opEnv), os.Getenv(fileEnv)); err != nil {
		fail(err)
	}
	os.Exit(0)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "stand-in vendir:", err)
	os.Exit(1)
}

func change(op, file string) error {
	switch op {
	case Append:
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteString("substituted\n")
		return errors.Join(err, f.Close())
	case Leak:
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		fmt.Printf("%s\nvendir: Error: after\n%s", data, data)
		return errors.New("the remote hung up")
	case Unwritable:
		return errors.Join(os.Remove(file), os.Mkdir(file, 0o755))
	}
	return fmt.Errorf("unknown change %q", op)
}

func vendirName() string {
	if runtime.GOOS == "windows" {
		return "vendir.exe"
	}
	return "vendir"
}

// After puts the test binary first on PATH as vendir. Each later fetch
// runs the real vendir and then does op to file, a path relative to the
// config directory. The package's TestMain must call Main first.
func After(t *testing.T, op, file string) {
	t.Helper()
	if os.Getenv(realEnv) != "" {
		// it would take itself for the real vendir and start itself forever
		t.Fatal("fetchtest.After works once per test")
	}
	real, err := exec.LookPath("vendir")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := copyExecutable(self, filepath.Join(bin, vendirName())); err != nil {
		t.Fatal(err)
	}
	t.Setenv(realEnv, real)
	t.Setenv(opEnv, op)
	t.Setenv(fileEnv, file)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func copyExecutable(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
