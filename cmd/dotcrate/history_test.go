package main

import (
	"bytes"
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
	out, err := run("history")
	if err != nil || !strings.Contains(out, "update failed") || !strings.Contains(out, `reason: newer\nskills`) || !strings.Contains(out, "pin unchanged") || !strings.Contains(out, "vendir") {
		t.Errorf("history = %v\n%s", err, out)
	}
	if _, err := run("history", "nosuch"); err == nil {
		t.Error("history of an undeclared source")
	}
}

func TestParseUpdate(t *testing.T) {
	source, ref, note, err := parseUpdate([]string{"acme", "--ref", "v2", "--note", "why not"})
	if source != "acme" || ref != "v2" || note != "why not" || err != nil {
		t.Error(source, ref, note, err)
	}
	if _, _, _, err := parseUpdate([]string{"--ref", "v2"}); err == nil {
		t.Error("--ref without a source")
	}
	if _, _, note, err := parseUpdate([]string{"--note", "all of them"}); note != "all of them" || err != nil {
		t.Error(note, err)
	}
	if run, _, _, err := route([]string{"dotcrate", "history", "a", "b"}, false); run != nil {
		t.Error("history of two sources", err)
	}
}

func TestPrintHistoryShowsPinsComponentsAndWarnings(t *testing.T) {
	one := func(sha string) []app.PinView { return []app.PinView{{Path: "acme", SHA: sha}} }
	var out, warn bytes.Buffer
	err := printHistory(&out, &warn, []app.HistoryView{{
		Source: "acme", Untracked: true, Unreadable: 2,
		Entries: []app.HistoryEntry{
			{At: time.Date(2026, 12, 17, 10, 4, 0, 0, time.UTC), Kind: "update", Outcome: "partial", From: one("aaaa"), To: one("bbbb"),
				Components: []app.HistoryComponent{{ID: "skills/acme/x\x1b[2J", Change: "changed", Approved: true}}, Note: "why", Error: "line one\nline two"},
			{Kind: "postpone", From: one("bbbb"), Proposed: one("eeee")},
			{Kind: "add", Outcome: "applied", To: []app.PinView{{Path: "acme/skills", SHA: "cccc"}, {Path: "acme/agents", SHA: "dddd"}}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"2026-12-17 10:04Z  acme  update partial  aaaa -> bbbb\n", `  changed skills/acme/x\x1b[2J (approved)` + "\n",
		"  postponed, not applied  bbbb -> eeee\n", "  reason: why\n", "  error: line one\n    line two\n", "add applied  unpinned -> acme/skills@cccc,acme/agents@dddd\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if !strings.Contains(warn.String(), "2 lines") || !strings.Contains(warn.String(), "outside this history") {
		t.Errorf("warnings %s", warn.String())
	}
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
		if err := updateCommand("acme", "", "")(plan.Config{RepoRoot: repo}, home); err == nil {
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
