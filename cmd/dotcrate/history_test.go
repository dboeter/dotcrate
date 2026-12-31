package main

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/plan"
)

// dotcrate update records its outcome with the reason, and dotcrate
// history shows it. A failed update changes no other file.
func TestCLIUpdateIsRecorded(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "cfg")
	run := asUser(t, home) // no vendir on PATH: the sync fails
	t.Setenv("DOTCRATE_CONFIG", repo)
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: acme\n        git: {url: \"https://example.com/acme.git\", ref: main}\n")
	write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: acme\n        git: {sha: "+strings.Repeat("a", 40)+"}\n")
	before := homeFiles(t, home)
	if _, err := run("update", "--note", "newer\nskills"); err == nil {
		t.Fatal("update without vendir succeeded")
	}
	after := homeFiles(t, home)
	added := 0
	for rel := range after {
		if strings.HasPrefix(rel, ".dotcrate/source-history/") {
			added++
			delete(after, rel)
		}
	}
	if added != 1 || !maps.Equal(before, after) {
		t.Errorf("%d history files; the other files are unchanged: %v", added, maps.Equal(before, after))
	}
	out, err := run("history", "-v")
	if err != nil {
		t.Fatal(err)
	}
	mustHave(t, "history -v", out, "No changes to your sources, 1 run failed\n\n", "   acme   failed, stays at "+strings.Repeat("a", 40)+"\n", `"newer\nskills"`, "vendir")
	if out, _ := run("history"); strings.Contains(out, "vendir") || !strings.Contains(out, "   acme   failed, stays at aaaaaaa\n") {
		t.Errorf("history says\n%s", out)
	}
	if _, err := run("history", "nosuch"); err == nil {
		t.Error("history of an undeclared source")
	}
}

func TestParseUpdate(t *testing.T) {
	if a, err := readUpdateArgs([]string{"acme", "--ref", "v2", "--note", "why not"}); err != nil || a != (updateArgs{source: "acme", ref: "v2", note: "why not"}) {
		t.Error(a, err)
	}
	if _, err := readUpdateArgs([]string{"--ref", "v2"}); err == nil {
		t.Error("--ref without a source")
	}
	if a, err := readUpdateArgs([]string{"--note", "all of them", "-v"}); err != nil || a != (updateArgs{note: "all of them", verbose: true}) {
		t.Error(a, err)
	}
	if a, err := readUpdateArgs([]string{"acme", "--note", ""}); err != nil || a != (updateArgs{source: "acme"}) {
		t.Error("an empty note, as from a script without a reason", a, err)
	}
	if inv, err := route([]string{"history", "a", "b"}, false); inv.run != nil || err == nil {
		t.Error("history of two sources", err)
	}
}

func TestHistoryShowsPinsComponentsAndWarnings(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	one := func(sha string) []app.PinView { return []app.PinView{{Path: "acme", SHA: sha}} }
	views := []app.HistoryView{{
		Source: "acme", Untracked: true, Unreadable: 2,
		Entries: []app.HistoryEntry{
			{At: time.Date(2026, 12, 17, 10, 4, 0, 0, time.Local), Kind: "update", Outcome: "partial", From: one("aaaaaaaaaa"), To: one("bbbbbbbbbb"),
				Components: []app.HistoryComponent{{ID: "skills/acme/x\x1b[2J", Change: "changed", Approved: true}, {ID: "agents/acme/y", Change: "removed"}}, Note: "why", Error: "line one\nline two"},
			{At: time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local), Kind: "postpone", From: one("bbbbbbbbbb"), Proposed: one("eeeeeeeeee")},
			{At: time.Date(2025, 12, 15, 9, 0, 0, 0, time.Local), Kind: "add", Outcome: "applied", To: []app.PinView{{Path: "acme/skills", SHA: "cccccccccc"}, {Path: "acme/agents", SHA: "dddddddddd"}}},
		},
	}}
	const warnings = `
  ! 2 lines of the history cannot be read and are left out
  ! acme is not where its last change left it, something else moved it, such as a git pull
`
	mustSay(t, "history", seen(historyScreen("", views, now, false)), `2 changes to your sources, 1 put off

  17 Dec 10:04   acme                aaaaaaa → bbbbbbb, stopped halfway
                 ~ skills/x\x1b[2J   "why"
                 - agents/y
  16 Dec 09:00   acme                put off: bbbbbbb → eeeeeee
  15 Dec 2025    acme                added at ccccccc, ddddddd
`+warnings)
	mustHave(t, "history -v", seen(historyScreen("acme", views, now, true)), "2 changes to acme, 1 put off\n", " aaaaaaaaaa → bbbbbbbbbb, stopped halfway\n",
		"\n                 line one\n                 line two\n", "added at acme/skills@cccccccccc, acme/agents@dddddddddd\n")
	mustSay(t, "an empty history", seen(historyScreen("", nil, now, false)), "✓ No changes recorded yet\n")

	// a run that failed changed nothing
	failed := app.HistoryEntry{At: now, Kind: "update", Outcome: "failed", From: one("aaaaaaaaaa"), To: one("aaaaaaaaaa")}
	only := []app.HistoryView{{Source: "acme", Entries: []app.HistoryEntry{failed, failed}}}
	mustHave(t, "failed runs", seen(historyScreen("", only, now, false)), "No changes to your sources, 2 runs failed\n")
	// not "no changes": nobody knows
	mustSay(t, "a history of damaged lines", seen(historyScreen("", []app.HistoryView{{Source: "acme", Unreadable: 2}}, now, false)), "! 2 lines of the history cannot be read, and it has no others\n")
	mustSay(t, "a history that nobody can read", seen(historyScreen("", []app.HistoryView{{Source: "acme", Problem: "bad\nfile"}}, now, false)), "! The history cannot be read\n\n  bad\\nfile\n")
}

// The whole way, against a server that refuses: what dotcrate update
// keeps of a failure holds no credential. The secrets are made up.
func TestRefusedUpdateKeepsNoCredential(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	const refused = "the server refused access (HTTP 403)"
	for _, tc := range []struct {
		url     string
		secrets []string
		cause   string
	}{
		{"http://bob:S3CRET1@" + host + "/x.git", []string{"S3CRET1"}, refused},
		{"http://S3CRET1@" + host + "/x.git", []string{"S3CRET1"}, refused},
		{srv.URL + "/x.git?private_token=S3CRET1", []string{"S3CRET1"}, refused},
		// decodes to bytes that are no UTF-8
		{"http://bob:caf%E9pw@" + host + "/x.git", []string{"caf", "E9pw"}, refused},
		{srv.URL + "/x.git?t=%FFabcde", []string{"abcde", "FFabc"}, refused},
		// not a URL git accepts: the password runs into the path
		{"http://bob:S3C/RET1@" + host + "/x.git", []string{"S3C", "RET1"}, "the URL is not valid"},
		// common words and short values
		{srv.URL + "/x.git?ref=main&depth=1", []string{"depth", "?ref"}, refused},
		{"http://vendir:fetch@" + host + "/x.git", []string{"vendir:fetch", host}, refused},
	} {
		home := t.TempDir()
		repo := filepath.Join(home, "cfg")
		t.Setenv("HOME", home)
		// vendir prints every directory of the file, and only upstream is DotCrate's
		write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: elsewhere\n    contents:\n      - path: other\n        git: {url: \"http://eve:0THERS3CRET@"+host+"/y.git\", ref: main}\n"+
			"  - path: upstream\n    contents:\n      - path: acme\n        git: {url: \""+tc.url+"\", ref: main}\n")
		write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: acme\n        git: {sha: "+strings.Repeat("a", 40)+"}\n")
		if _, err := do(plan.Config{RepoRoot: repo}, home, "update", "acme"); err == nil {
			t.Fatal("updated from a server that refuses")
		}
		log, err := history.Load(core.HistoryPath(home, repo))
		if err != nil || len(log.Records) != 1 {
			t.Fatalf("%s: %v, records %+v", tc.url, err, log.Records)
		}
		if got := log.Records[0].Error; !strings.HasPrefix(got, "the fetch failed: exit status ") || !strings.HasSuffix(got, ": "+tc.cause) {
			t.Errorf("%s: recorded %q, want the cause %q", tc.url, got, tc.cause)
		}
		for rel, data := range homeFiles(t, home) {
			if strings.HasPrefix(rel, "cfg/sources.yml") {
				continue
			}
			// the record's ID is random hex, which can spell a secret such as "caf"
			data = strings.ReplaceAll(data, log.Records[0].ID, "")
			for _, secret := range append(tc.secrets, "0THERS3CRET", "://") {
				if strings.Contains(data, secret) {
					t.Errorf("%s: %s holds %q:\n%s", tc.url, rel, secret, data)
				}
			}
		}
	}
}
