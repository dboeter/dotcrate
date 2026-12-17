package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A prototype of a report to read before upgrading a runtime. It compares
// two recordings of the smoke tests (DOTCRATE_SMOKE_RECORD), one per
// version. It is test code on purpose: dotcrate does not ship it, for the
// reasons in docs/research/runtime-compatibility.md.

// compareObservations says, per check in either recording, what an
// upgrade changes: "verified" when both versions did the same and passed,
// "changed" when both gave a clear answer and the answers differ, and
// "unknown" for everything else. A version nobody ran a check on is
// unknown; nothing is inferred from a neighbouring version.
func compareObservations(from, to []smokeResult) []string {
	find := func(rs []smokeResult, like smokeResult) smokeResult {
		for _, r := range rs {
			if r.Program == like.Program && r.Check == like.Check {
				return r
			}
		}
		return smokeResult{Outcome: "not recorded"}
	}
	all := append([]smokeResult{}, from...)
	for _, r := range to {
		if find(from, r).Check == "" {
			all = append(all, r)
		}
	}
	clear := func(r smokeResult) bool { return r.Outcome == smokeVerified || r.Outcome == smokeFailed }
	var out []string
	for _, r := range all {
		a, b := find(from, r), find(to, r)
		state := "unknown"
		switch {
		case !clear(a) || !clear(b):
		case a.Outcome != b.Outcome || a.Observed != b.Observed:
			state = "changed"
		case a.Outcome == smokeVerified:
			state = "verified"
		}
		line := r.Check + ": " + state
		if state != "verified" {
			line += " (" + describe(a) + " -> " + describe(b) + ")"
		}
		out = append(out, line)
	}
	return out
}

func describe(r smokeResult) string {
	if r.Observed != "" {
		return r.Outcome + ", " + r.Observed
	}
	return r.Outcome
}

// The recordings are real runs of 2026-12-17, not written by hand.
func TestCompareObservations(t *testing.T) {
	load := func(version string) []smokeResult {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "runtime-observations", "codex-"+version+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var rs []smokeResult
		if err := json.Unmarshal(data, &rs); err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			if r.Version != "codex-cli "+version {
				t.Fatalf("recording of %s holds a result of %s", version, r.Version)
			}
		}
		return rs
	}
	overrides := []string{"CodexOverrideAbsent: verified", "CodexOverrideEmpty: verified", "CodexOverrideEffective: verified", "CodexOverrideUnreadable: verified"}
	for _, tc := range []struct {
		name     string
		from, to []smokeResult
		want     []string
	}{
		{"verified, changed and unknown", load("0.130.0"), load("0.177.4"), append([]string{
			"Codex: changed (failed, shows instructions, skill, settings -> verified, shows instructions, skill, agent definition, settings)",
			"CodexHooks: unknown (not run -> login unavailable)",
		}, overrides...)},
		{"a small upgrade", load("0.175.0"), load("0.178.0"), append([]string{
			"Codex: verified",
			"CodexHooks: unknown (verified -> login unavailable)",
		}, overrides...)},
		// failing in both versions is the same answer, but nothing that
		// verifies the configuration
		{"no better after the upgrade", load("0.130.0")[:1], load("0.130.0")[:1], []string{
			"Codex: unknown (failed, shows instructions, skill, settings -> failed, shows instructions, skill, settings)",
		}},
		{"a version nobody ran", load("0.177.4")[:1], nil, []string{
			"Codex: unknown (verified, shows instructions, skill, agent definition, settings -> not recorded)",
		}},
	} {
		if got := compareObservations(tc.from, tc.to); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\n%s\nwant:\n%s", tc.name, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
	}
}
