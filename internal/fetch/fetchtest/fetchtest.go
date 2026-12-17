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

	shellEnv  = "DOTCRATE_TEST_VENDIR_SHELL"
	scriptEnv = "DOTCRATE_TEST_VENDIR_SCRIPT"
)

// What the stand-in does to the file once the real vendir succeeded.
const (
	Append     = "append"     // adds a line that nobody reviewed
	Leak       = "leak"       // prints it and fails, as vendir prints its configuration before an error
	Unwritable = "unwritable" // puts a directory in its place, which no write survives
)

// shell is looked up before a test empties PATH.
var shell, _ = exec.LookPath("sh")

// Main is called first in TestMain. In a process that stands in for
// vendir it acts as vendir and exits; otherwise it returns.
func Main() {
	// not os.Args[0]: the caller says "vendir" there, without .exe
	self, err := os.Executable()
	if err != nil || filepath.Base(self) != vendirName() {
		return
	}
	if sh := os.Getenv(shellEnv); sh != "" {
		run(sh, append([]string{"-c", os.Getenv(scriptEnv), "vendir"}, os.Args[1:]...))
		os.Exit(0)
	}
	real := os.Getenv(realEnv)
	if real == "" {
		fail(errors.New("no test asked for it")) // never the tests again
	}
	run(real, os.Args[1:])
	if err := change(os.Getenv(opEnv), os.Getenv(fileEnv)); err != nil {
		fail(err)
	}
	os.Exit(0)
}

// run returns when the program succeeds, and exits as it did otherwise.
func run(name string, args []string) {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		fail(err)
	}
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
	t.Setenv(realEnv, real)
	t.Setenv(opEnv, op)
	t.Setenv(fileEnv, file)
	standIn(t)
}

// Script puts a vendir first on PATH that runs body, a POSIX shell script,
// in the config directory. Windows starts no scripts: there the test
// binary gives it to the shell that Git for Windows brings, and the
// package's TestMain must call Main first.
func Script(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "vendir"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		prependPath(t, bin)
		return
	}
	if shell == "" {
		t.Skip("sh not on PATH")
	}
	if os.Getenv(shellEnv) == "" {
		t.Setenv(shellEnv, shell)
		standIn(t)
	}
	t.Setenv(scriptEnv, body)
}

// standIn puts this test binary first on PATH as vendir.
func standIn(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := copyExecutable(self, filepath.Join(bin, vendirName())); err != nil {
		t.Fatal(err)
	}
	prependPath(t, bin)
}

func prependPath(t *testing.T, dir string) {
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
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
