package ui

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func gitCommit(t *testing.T, dir string) {
	t.Helper()
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "next")
}

// stagedUpdateEnv serves a config whose one source vendors go-profiling,
// which four runtimes select, and format-on-write, which only claude
// selects, both approved. skill writes one upstream and commit commits.
func stagedUpdateEnv(t *testing.T) (h *harness, home, repo string, skill func(name, body string), commit func()) {
	t.Helper()
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home = t.TempDir()
	repo = filepath.Join(home, "repo")
	src := t.TempDir()
	skill = func(name, body string) {
		writeFile(t, filepath.Join(src, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+name+"\n---\n"+body+"\n")
	}
	skill("go-profiling", "v1")
	skill("format-on-write", "v1")
	gitRun(t, src, "init", "-q", "-b", "main")
	gitCommit(t, src)
	remote := (&url.URL{Scheme: "file", Path: filepath.ToSlash(src)}).String()
	writeFile(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n"+
		"  - path: upstream\n    contents:\n      - path: acme\n        git:\n          url: "+remote+"\n          ref: main\n"+
		"        includePaths:\n          - skills/**/*\n")
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n"+
		"  codex:\n    skills: [go-profiling]\n  opencode:\n    skills: [go-profiling]\n  pi:\n    skills: [go-profiling]\n")
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Run("update"); err != nil {
		t.Fatal(err)
	}
	vettest.Approve(repo)
	if err := session.Refresh(); err != nil {
		t.Fatal(err)
	}
	return startWith(t, session, Options{Approval: true}), home, repo, skill, func() { gitCommit(t, src) }
}

// TestEndToEndStagedUpdate drives the staged update through the API over
// a real session, real git and real vendir: four runtimes select
// go-profiling and only claude also format-on-write; an upstream commit
// changes both. Checking changes nothing on disk; one review cannot
// move the pin; after both, apply moves it and records both approvals;
// install then applies only the plan it previewed.
func TestEndToEndStagedUpdate(t *testing.T) {
	h, home, repo, skill, commit := stagedUpdateEnv(t)

	install := func(digest string) Finished {
		return h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "install", PlanDigest: digest}))
	}
	st := wantOK[StateResponse](t, h.get("/api/state")).State
	if fin := install(st.PlanDigest); fin.Error != nil {
		t.Fatalf("first install: %+v", fin.Error)
	}

	skill("go-profiling", "v2")
	skill("format-on-write", "v2")
	commit()
	lock, _ := os.ReadFile(filepath.Join(repo, "dotcrate.lock"))
	ledger, _ := os.ReadFile(filepath.Join(repo, "dotcrate.vetted"))

	fin := h.finished(h.startJob("/api/jobs/check-updates", CheckUpdatesRequest{Revision: h.rev()}))
	if fin.Error != nil || len(fin.Updates.Updates) != 1 {
		t.Fatalf("check: %+v", fin)
	}
	u := fin.Updates.Updates[0]
	if u.Result != "available" || u.Ready || len(u.Components) != 2 || len(u.Blockers) != 2 {
		t.Fatalf("update %+v", u)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "dotcrate.lock")); string(got) != string(lock) {
		t.Fatal("check rewrote dotcrate.lock")
	}
	st = wantOK[StateResponse](t, h.get("/api/state")).State
	pending := 0
	for _, c := range st.Components {
		if c.Selected && (c.Approval == "needs-review" || c.Approval == "refused") {
			pending++
		}
		if c.Origin == "acme" && c.Update != "available" {
			t.Errorf("%s update %q, want available", c.Name, c.Update)
		}
	}
	if pending != 0 {
		t.Fatalf("a candidate counts as %d reviews", pending)
	}

	wantError(t, h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: h.rev(), Update: u.ID}), http.StatusConflict, CodeUpdateBlocked)
	mark := func(c UpdateComponent) {
		r := wantOK[UpdateReviewResponse](t, h.post("/api/updates/"+u.ID+"/review", UpdateReviewRequest{Revision: h.rev(), Key: c.Key.Ref, Type: c.Type}))
		if r.Review.BaseLabel != "current files (approved)" || len(r.Review.Files) != 1 {
			t.Fatalf("review %+v", r.Review)
		}
		// an update review cannot approve the current config
		wantError(t, h.post("/api/reviews/"+r.Review.ID+"/approve", RevisionRequest{Revision: h.rev()}), http.StatusNotFound, CodeUnknownID)
		wantOK[StateResponse](t, h.post("/api/reviews/"+r.Review.ID+"/mark-reviewed", RevisionRequest{Revision: h.rev()}))
	}
	mark(u.Components[0])
	wantError(t, h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: h.rev(), Update: u.ID}), http.StatusConflict, CodeUpdateBlocked)
	mark(u.Components[1])
	st = wantOK[StateResponse](t, h.get("/api/state")).State
	if !st.Updates[0].Ready {
		t.Fatalf("update not ready after both reviews: %+v", st.Updates[0])
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "dotcrate.vetted")); string(got) != string(ledger) {
		t.Fatal("marking wrote the ledger")
	}
	runtimeFile := filepath.Join(home, ".claude/skills/go-profiling/SKILL.md")
	before, _ := os.ReadFile(runtimeFile)

	fin = h.finished(h.startJob("/api/jobs/apply-update", ApplyUpdateRequest{Revision: h.rev(), Update: u.ID}))
	if fin.Error != nil || fin.Report.Verb != VerbApplyUpdate {
		t.Fatalf("apply: %+v %+v", fin.Error, fin.Report)
	}
	pins, _ := manifest.LoadLockPins(repo)
	if pins["upstream/acme"] != u.ProposedPins[0].SHA {
		t.Fatalf("pin %s, want %s", pins["upstream/acme"], u.ProposedPins[0].SHA)
	}
	if after, _ := os.ReadFile(runtimeFile); string(after) != string(before) {
		t.Fatal("apply changed a runtime file")
	}
	st = wantOK[StateResponse](t, h.get("/api/state")).State
	for _, c := range st.Components {
		if c.Origin == "acme" && (c.Approval != "approved" || c.Update != "") {
			t.Errorf("%s after apply: approval %q update %q", c.Name, c.Approval, c.Update)
		}
	}
	if len(st.Updates) != 0 {
		t.Errorf("apply kept the update: %+v", st.Updates)
	}

	// install applies only the plan it previewed
	stale := st.PlanDigest
	// a new own skill after the preview changes the plan
	writeFile(t, filepath.Join(repo, "skills/own/SKILL.md"), "---\nname: own\ndescription: own\n---\n")
	if fin := install(stale); fin.Error == nil || fin.Error.Code != CodePlanChanged {
		t.Fatalf("install of a stale preview: %+v", fin)
	}
	if after, _ := os.ReadFile(runtimeFile); string(after) != string(before) {
		t.Fatal("a refused install changed a runtime file")
	}
	st = wantOK[StateResponse](t, h.get("/api/state")).State
	if fin := install(st.PlanDigest); fin.Error != nil {
		t.Fatalf("install: %+v", fin.Error)
	}
	if after, _ := os.ReadFile(runtimeFile); !strings.Contains(string(after), "v2") {
		t.Fatalf("installed %q, want v2", after)
	}
}

// TestEndToEndApplyRefusesWhatWasNotReviewed applies an update whose two
// reviews are both given, after something changed behind them. An edit in
// the config or in the staged files stops it before any write and expires
// the update. Other bytes in the fetch, or a ledger that cannot be
// written, leave the moved pin with the approvals outstanding. Install
// then refuses, and no case changes a runtime.
func TestEndToEndApplyRefusesWhatWasNotReviewed(t *testing.T) {
	const file = "upstream/acme/skills/go-profiling/SKILL.md"
	for _, tc := range []struct {
		name    string
		change  func(t *testing.T, repo, staged string)
		code    string
		moved   bool
		pending int // components left for review
	}{
		{"source edited", func(t *testing.T, repo, _ string) {
			writeFile(t, filepath.Join(repo, file), "---\nname: go-profiling\ndescription: edited\n---\n")
		}, CodeStaleUpdate, false, 1},
		{"staged file edited", func(t *testing.T, _, staged string) {
			writeFile(t, filepath.Join(staged, file), "---\nname: go-profiling\ndescription: unseen\n---\n")
		}, CodeStaleUpdate, false, 0},
		{"fetch substitutes bytes", func(t *testing.T, _, _ string) {
			fetchtest.After(t, fetchtest.Append, file)
		}, CodeRefused, true, 1},
		{"ledger not writable", func(t *testing.T, _, _ string) {
			fetchtest.After(t, fetchtest.Unwritable, "dotcrate.vetted")
		}, CodeRefused, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, home, repo, skill, commit := stagedUpdateEnv(t)
			state := func() State { return wantOK[StateResponse](t, h.get("/api/state")).State }
			install := func() Finished {
				return h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "install", PlanDigest: state().PlanDigest}))
			}
			if fin := install(); fin.Error != nil {
				t.Fatalf("first install: %+v", fin.Error)
			}
			runtimeFile := filepath.Join(home, ".claude/skills/go-profiling/SKILL.md")
			installed, err := os.ReadFile(runtimeFile)
			if err != nil {
				t.Fatal(err)
			}
			skill("go-profiling", "v2")
			skill("format-on-write", "v2")
			commit()
			tmp := t.TempDir()
			for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(k, tmp)
			}
			u := h.finished(h.startJob("/api/jobs/check-updates", CheckUpdatesRequest{Revision: h.rev()})).Updates.Updates[0]
			staged, err := filepath.Glob(filepath.Join(tmp, "dotcrate-update-*"))
			if err != nil || len(staged) != 1 {
				t.Fatalf("staging directories %v, %v", staged, err)
			}
			for _, c := range u.Components {
				r := wantOK[UpdateReviewResponse](t, h.post("/api/updates/"+u.ID+"/review", UpdateReviewRequest{Revision: h.rev(), Key: c.Key.Ref, Type: c.Type}))
				wantOK[StateResponse](t, h.post("/api/reviews/"+r.Review.ID+"/mark-reviewed", RevisionRequest{Revision: h.rev()}))
			}
			if !state().Updates[0].Ready {
				t.Fatalf("not ready after both reviews: %+v", state().Updates[0])
			}
			tc.change(t, repo, staged[0])

			fin := h.finished(h.startJob("/api/jobs/apply-update", ApplyUpdateRequest{Revision: h.rev(), Update: u.ID}))
			if fin.Error == nil || fin.Error.Code != tc.code || fin.Report == nil || !fin.Report.Failed {
				t.Fatalf("apply finished with %+v %+v, want %s", fin.Error, fin.Report, tc.code)
			}
			pins, err := manifest.LoadLockPins(repo)
			if err != nil {
				t.Fatal(err)
			}
			if moved := pins["upstream/acme"] == u.ProposedPins[0].SHA; moved != tc.moved {
				t.Fatalf("pin moved = %v, want %v", moved, tc.moved)
			}
			st := state()
			again := h.post("/api/jobs/apply-update", ApplyUpdateRequest{Revision: h.rev(), Update: u.ID})
			if tc.moved {
				// the files are in the config now, so nothing is left to apply
				if len(st.Updates) != 0 {
					t.Fatalf("updates after the pin moved %+v, want none", st.Updates)
				}
				wantError(t, again, http.StatusNotFound, CodeUnknownID)
			} else {
				if len(st.Updates) != 1 || !st.Updates[0].Stale {
					t.Fatalf("updates after the refusal %+v, want one stale", st.Updates)
				}
				wantError(t, again, http.StatusConflict, CodeStaleUpdate)
			}
			pending := 0
			for _, c := range st.Components {
				if c.Selected && c.Approval == "needs-review" {
					pending++
				}
			}
			if pending != tc.pending {
				t.Fatalf("%d components need review, want %d", pending, tc.pending)
			}
			if tc.moved {
				if fin := install(); fin.Error == nil {
					t.Fatal("install accepted content nobody approved")
				}
			}
			if after, err := os.ReadFile(runtimeFile); err != nil || string(after) != string(installed) {
				t.Fatalf("a runtime file changed: %q, %v", after, err)
			}
		})
	}
}
