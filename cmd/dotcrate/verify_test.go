package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

// testunstable plans one render whose renderer returns different bytes
// on every call, so the bytes apply writes never match what status
// expects. It plans only when the fixture ships its marker source.
func init() {
	calls := 0
	core.RegisterRenderer("testunstable", func(plan.Config, string, string) ([]byte, error) {
		calls++
		return fmt.Appendf(nil, "call %d\n", calls), nil
	})
	plan.RegisterPlanner("testunstable", func(cfg plan.Config, home string) ([]plan.Record, error) {
		src := filepath.Join(cfg.RepoRoot, "unstable", "src.txt")
		if _, err := os.Stat(src); err != nil {
			return nil, nil
		}
		return []plan.Record{{
			Kind:        "render",
			Owner:       "testunstable",
			Source:      src,
			Destination: filepath.Join(home, ".testrt", "unstable.txt"),
			Argument:    core.PolicyManaged,
			Renderer:    "testunstable",
		}}, nil
	})
}

func minimalRepo(t *testing.T) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
	return plan.Config{RepoRoot: repo}, home
}

// matrix: block
func TestInstallFailsWhenInstalledStateDisagreesWithPlan(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "unstable", "src.txt"), "x\n")
	err := runInstall(cfg, home)
	if err == nil {
		t.Fatal("install exited zero although status reports a non-OK verdict")
	}
	want := "DRIFTED|testunstable|" + filepath.Join(home, ".testrt", "unstable.txt")
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name the verdict %q", err, want)
	}
}

func TestCleanInstallPassesVerificationSilently(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha\n---\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	out := captureStdout(t, func() {
		if err := runInstall(cfg, home); err != nil {
			t.Fatal(err)
		}
	})
	if out != "" {
		t.Fatalf("clean install printed %q, want nothing", out)
	}
	if !exists(filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")) {
		t.Fatal("install placed nothing")
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	return capture(t, &os.Stdout, fn)
}

// capture returns what fn writes to f, which is os.Stdout or os.Stderr. It
// reads while fn runs, because a full pipe blocks fn, and on Windows a pipe
// holds only about 4 KB.
func capture(t *testing.T, f **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := *f
	*f = w
	defer func() { *f = orig }()
	out := make(chan string)
	go func() {
		data, err := io.ReadAll(r)
		if err != nil {
			t.Error(err)
		}
		out <- string(data)
	}()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return <-out
}
