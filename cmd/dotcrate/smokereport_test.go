package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The report of the runtime smoke tests (smoke_test.go). It has no build
// tag, so go test ./... covers how a missing runtime and a missing login
// are told apart from a pass and from a failure.

// What a smoke check ended in. Only smokeVerified says the runtime did
// what the check expects.
const (
	smokeVerified  = "verified"
	smokeFailed    = "failed"
	smokeNoRuntime = "runtime unavailable" // its program is not on PATH
	smokeNoLogin   = "login unavailable"   // the runtime does not get that far without a login
	smokeNotRun    = "not run"             // another reason, such as the platform
)

// smokeResult is one check of one runtime. Observed is what the runtime
// did, where a check records more than its outcome.
type smokeResult struct {
	Program  string `json:"program"`
	Version  string `json:"version"`
	Check    string `json:"check"`
	Outcome  string `json:"outcome"`
	Observed string `json:"observed,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func (r smokeResult) String() string {
	line := strings.Join([]string{r.Program, r.Version, r.Check, r.Outcome}, " | ")
	for _, more := range []string{r.Observed, r.Reason} {
		if more != "" {
			line += " | " + more
		}
	}
	return line
}

// smokeReport collects the results. Its checks run one at a time.
type smokeReport struct {
	results []smokeResult
	current *smokeResult
}

// run runs fn as the subtest check and records how it ended, whatever way
// it ends. version asks the runtime for its version; a program that is
// not on PATH ends the check before fn.
func (s *smokeReport) run(t *testing.T, check, program string, version func(*testing.T) string, fn func(*testing.T)) {
	t.Helper()
	t.Run(check, func(t *testing.T) {
		outer := s.current
		res := &smokeResult{Program: program, Version: "unknown", Check: check}
		s.current = res
		defer func() {
			switch {
			case t.Failed():
				res.Outcome = smokeFailed // also after a skip
			case t.Skipped() && res.Outcome == "":
				res.Outcome = smokeNotRun
			case !t.Skipped():
				res.Outcome = smokeVerified
			}
			s.results = append(s.results, *res)
			s.current = outer
		}()
		if _, err := exec.LookPath(program); err != nil {
			s.skip(t, smokeNoRuntime, program+" is not on PATH")
		}
		if v := version(t); v != "" {
			res.Version = v
		}
		fn(t)
	})
}

// skip ends the running check with an outcome that is not a pass.
func (s *smokeReport) skip(t *testing.T, outcome, reason string) {
	t.Helper()
	s.current.Outcome, s.current.Reason = outcome, reason
	t.Skip(outcome + ": " + reason)
}

// observe records what the runtime did in the running check.
func (s *smokeReport) observe(what string) { s.current.Observed = what }

// summary is every result, then how many are not verified.
func (s *smokeReport) summary() string {
	var b strings.Builder
	open := 0
	for _, r := range s.results {
		fmt.Fprintln(&b, r)
		if r.Outcome != smokeVerified {
			open++
		}
	}
	fmt.Fprintf(&b, "%d checks, %d not verified", len(s.results), open)
	return b.String()
}

// save writes the results as JSON, for a comparison between versions.
func (s *smokeReport) save(path string) error {
	data, err := json.MarshalIndent(s.results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// codexNeedsLogin reports whether output is Codex refusing to start a run
// without a login, which it does before any hook since 0.177.4.
func codexNeedsLogin(output string) bool {
	return strings.Contains(output, "Not logged in. Run `codex login`")
}

// smokeSharedCache is the one file under the real HOME whose change is
// logged and not failed: Codex's list of models, a cache that any running
// Codex (an editor's, an app server) refreshes at its own time. A smoke
// test cannot tell who wrote it. It holds no configuration.
var smokeSharedCache = filepath.Join(".codex", "models_cache.json")

// smokeIsolated refuses an environment that could lead a runtime to the
// real HOME: HOME must be the test's own, and every other variable that
// holds an absolute path, such as CODEX_HOME, must lie inside it. PATH is
// the exception.
func smokeIsolated(env []string, home, real string) error {
	if filepath.Clean(home) == filepath.Clean(real) {
		return fmt.Errorf("HOME is the real one, %s", real)
	}
	set := false
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if name == "HOME" {
			set = true
			if value != home {
				return fmt.Errorf("HOME is %s, not the test's %s", value, home)
			}
		}
		if name == "PATH" || !filepath.IsAbs(value) {
			continue
		}
		if rel, err := filepath.Rel(home, value); err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("%s points outside the test's HOME: %s", name, value)
		}
	}
	if !set {
		return fmt.Errorf("HOME is not set")
	}
	return nil
}

func TestSmokeIsolatedRefusesTheRealHome(t *testing.T) {
	home, real := t.TempDir(), t.TempDir()
	path, codex := "PATH="+real, "CODEX_HOME="+filepath.Join(home, ".codex")
	if err := smokeIsolated([]string{path, "HOME=" + home, codex}, home, real); err != nil {
		t.Errorf("an isolated environment is refused: %v", err)
	}
	for what, env := range map[string][]string{
		"no HOME":             {path, codex},
		"the real HOME":       {path, "HOME=" + real},
		"HOME set twice":      {path, "HOME=" + home, "HOME=" + real},
		"the real CODEX_HOME": {path, "HOME=" + home, "CODEX_HOME=" + filepath.Join(real, ".codex")},
	} {
		if smokeIsolated(env, home, real) == nil {
			t.Errorf("%s is accepted", what)
		}
	}
	if smokeIsolated([]string{"HOME=" + real}, real, real) == nil {
		t.Error("the real HOME as the test's home is accepted")
	}
}

// onPath leaves nothing on PATH but programs with these names, which do nothing.
func onPath(t *testing.T, programs ...string) {
	t.Helper()
	bin := t.TempDir()
	for _, name := range programs {
		write(t, filepath.Join(bin, name), "#!/bin/sh\n")
		write(t, filepath.Join(bin, name+".exe"), "") // what Windows looks for
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("PATHEXT", ".exe")
}

func TestSmokeReportTellsOutcomesApart(t *testing.T) {
	onPath(t, "present")
	var s smokeReport
	version := func(*testing.T) string { return "1.2.3" }
	s.run(t, "loads", "present", version, func(*testing.T) { s.observe("the file") })
	s.run(t, "hooks", "present", version, func(t *testing.T) {
		if codexNeedsLogin("Reading additional input from stdin...\nError: Not logged in. Run `codex login` or set CODEX_API_KEY.\n") {
			s.skip(t, smokeNoLogin, "needs a login")
		}
	})
	s.run(t, "absent", "missing", version, func(t *testing.T) { t.Fatal("ran a check without its program") })

	want := `present | 1.2.3 | loads | verified | the file
present | 1.2.3 | hooks | login unavailable | needs a login
missing | unknown | absent | runtime unavailable | missing is not on PATH
3 checks, 2 not verified`
	if got := s.summary(); got != want {
		t.Fatalf("summary:\n%s\nwant:\n%s", got, want)
	}
}

// Another failure to reach the model is not taken for a missing login.
func TestCodexNeedsLoginTakesOnlyTheLoginRefusal(t *testing.T) {
	for _, out := range []string{"", "401 Unauthorized", "hook: UserPromptSubmit Blocked"} {
		if codexNeedsLogin(out) {
			t.Errorf("%q read as a missing login", out)
		}
	}
}
