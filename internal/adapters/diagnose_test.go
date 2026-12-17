package adapters

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func onPath(string) bool  { return true }
func offPath(string) bool { return false }

// codexOverrideHome is a home with the managed AGENTS.md in place, and
// the records that put it there.
func codexOverrideHome(t *testing.T) (home, override string, records []plan.Record) {
	t.Helper()
	t.Setenv("CODEX_HOME", "")
	cfg, home := fixture(t, "runtimes:\n  codex:\n    instructions: instructions/AGENTS.md\n")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), "# managed\n")
	records, err := CodexPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".codex", "AGENTS.md"), "# managed\n")
	return home, filepath.Join(home, ".codex", "AGENTS.override.md"), records
}

// The one diagnostic for a codex plan that holds only instructions.
func codexDiagnostic(t *testing.T, home string, records []plan.Record, onPath func(string) bool) Diagnostic {
	t.Helper()
	got := Diagnose(home, records, onPath)
	if len(got) != 1 || got[0].Runtime != "codex" {
		t.Fatalf("diagnostics = %+v, want one for codex", got)
	}
	return got[0]
}

func TestDiagnoseCodexOverride(t *testing.T) {
	for name, tc := range map[string]struct {
		place func(t *testing.T, override string)
		state string
	}{
		"absent":     {func(*testing.T, string) {}, DiagRead},
		"empty":      {func(t *testing.T, p string) { write(t, p, "") }, DiagRead},
		"only space": {func(t *testing.T, p string) { write(t, p, " \r\n\t\n") }, DiagRead},
		"effective":  {func(t *testing.T, p string) { write(t, p, "# override\n") }, DiagIgnored},
		"a directory": {func(t *testing.T, p string) {
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}, DiagRead},
		"unreadable": {func(t *testing.T, p string) {
			write(t, p, "# override\n")
			if err := os.Chmod(p, 0); err != nil {
				t.Fatal(err)
			}
		}, DiagFailed},
	} {
		t.Run(name, func(t *testing.T) {
			home, override, records := codexOverrideHome(t)
			tc.place(t, override)
			if _, err := os.ReadFile(override); name == "unreadable" && err == nil {
				// Windows and root read it whatever its mode: then the text counts
				tc.state = DiagIgnored
			}
			d := codexDiagnostic(t, home, records, onPath)
			if d.State != tc.state || d.Path != filepath.Join(home, ".codex", "AGENTS.md") {
				t.Fatalf("got %+v, want %s about AGENTS.md", d, tc.state)
			}
			if tc.state == DiagRead {
				return
			}
			if !strings.Contains(d.Evidence, override) || !strings.Contains(d.Next, override) {
				t.Errorf("evidence and next step must name %s: %+v", override, d)
			}
			// a problem found in the files stands without the program
			if off := codexDiagnostic(t, home, records, offPath); off != d {
				t.Errorf("without codex on PATH: %+v, want %+v", off, d)
			}
		})
	}
}

// CODEX_HOME makes Codex read another directory, so nothing installed
// counts there. The same directory under another name changes nothing.
func TestDiagnoseCodexHomeElsewhere(t *testing.T) {
	home, _, records := codexOverrideHome(t)
	for name, tc := range map[string]struct{ value, state string }{
		"another directory": {t.TempDir(), DiagIgnored},
		"a missing one":     {filepath.Join(home, "gone"), DiagIgnored},
		"the same one":      {filepath.Join(home, "x", "..", ".codex") + string(filepath.Separator), DiagRead},
	} {
		t.Setenv("CODEX_HOME", tc.value)
		d := codexDiagnostic(t, home, records, onPath)
		if d.State != tc.state {
			t.Errorf("%s: got %+v, want %s", name, d, tc.state)
		}
		if tc.state == DiagIgnored && !strings.Contains(d.Evidence, tc.value) {
			t.Errorf("%s: the evidence does not name the directory: %+v", name, d)
		}
	}
}

// An override of any size is judged without holding it in memory.
// Codex passes on what it can decode of AGENTS.md, so "read" would hide
// that the instructions are damaged.
func TestDiagnoseCodexEncoding(t *testing.T) {
	for name, tc := range map[string]struct{ text, state string }{
		"UTF-8":               {"# h\u00e9llo \ufffd\n", DiagRead},
		"UTF-8 with a mark":   {"\ufeff# managed\n", DiagRead},
		"UTF-16":              {"\xff\xfe#\x00 \x00m\x00", DiagFailed},
		"UTF-16 without mark": {"#\x00 \x00m\x00", DiagFailed},
		"a late wrong byte":   {"# managed\n" + strings.Repeat("x", 1<<16) + "\xe9\n", DiagFailed},
	} {
		t.Run(name, func(t *testing.T) {
			home, _, records := codexOverrideHome(t)
			agents := filepath.Join(home, ".codex", "AGENTS.md")
			write(t, agents, tc.text)
			d := codexDiagnostic(t, home, records, onPath)
			if d.State != tc.state {
				t.Fatalf("got %+v, want %s", d, tc.state)
			}
			if tc.state == DiagFailed && (!strings.Contains(d.Evidence, agents) || !strings.Contains(d.Evidence, "UTF-8") || !strings.Contains(d.Next, "UTF-8")) {
				t.Errorf("evidence and next step must name the file and UTF-8: %+v", d)
			}
		})
	}
}

func TestDiagnoseCodexLargeOverride(t *testing.T) {
	home, override, records := codexOverrideHome(t)
	write(t, override, "text")
	if err := os.Truncate(override, 64<<20); err != nil {
		t.Fatal(err)
	}
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	d := codexDiagnostic(t, home, records, onPath)
	goruntime.ReadMemStats(&after)
	if d.State != DiagIgnored {
		t.Errorf("got %+v, want ignored", d)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
		t.Errorf("allocated %d MiB", n>>20)
	}
}

// Without the program a prediction that it reads the file is withheld.
func TestDiagnoseUnavailableRuntime(t *testing.T) {
	home, _, records := codexOverrideHome(t)
	if d := codexDiagnostic(t, home, records, offPath); d.State != DiagUnavailable {
		t.Fatalf("got %+v, want unavailable", d)
	}
}

func TestDiagnoseCodexWithNothingInstalled(t *testing.T) {
	home, _, records := codexOverrideHome(t)
	if err := os.Remove(filepath.Join(home, ".codex", "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if d := codexDiagnostic(t, home, records, onPath); d.State != DiagUntested {
		t.Fatalf("got %+v, want untested: there is no file to read", d)
	}
}

// What no check covers is named as untested, never left out or called read.
func TestDiagnoseNamesWhatItDoesNotCover(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	cfg, home := fixture(t, "runtimes:\n  codex:\n    skills: [my-deploy]\n    instructions: instructions/AGENTS.md\n  pi:\n    skills: [my-deploy]\n")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), "# managed\n")
	write(t, filepath.Join(home, ".codex", "AGENTS.md"), "# managed\n")
	records, err := plan.Compose(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range Diagnose(home, records, onPath) {
		got = append(got, d.Runtime+" "+d.State)
		if d.State == DiagUntested && !strings.Contains(d.Evidence, "skills") {
			t.Errorf("%+v does not name the skills", d)
		}
	}
	if want := "codex read, codex untested, pi untested"; strings.Join(got, ", ") != want {
		t.Fatalf("got %v, want %s", got, want)
	}
}
