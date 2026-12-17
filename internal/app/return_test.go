package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/vet"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// addZoo declares and pins a second source, zoo, that moved on since, so
// anything that resolves its ref again shows.
func addZoo(t *testing.T, repo, home string) {
	t.Helper()
	other := t.TempDir()
	write(t, filepath.Join(other, "skills/zeta/SKILL.md"), "---\nname: zeta\ndescription: z\n---\nv1\n")
	gitIn(t, other, "init", "-q", "-b", "main")
	commitAll(t, other)
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(other)}
	sources := filepath.Join(repo, "sources.yml")
	write(t, sources, read(t, sources)+"      - path: zoo\n        git:\n          url: "+u.String()+"\n          ref: main\n        includePaths:\n          - skills/**/*\n")
	if _, err := load(t, repo, home).Run("update"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(other, "skills/zeta/SKILL.md"), "---\nname: zeta\ndescription: z\n---\nv2\n")
	commitAll(t, other)
}

// revisionAt finds the recorded revision of acme at sha.
func revisionAt(t *testing.T, s *Session, sha string) RevisionView {
	t.Helper()
	for _, r := range historyOf(t, s, "acme").Revisions {
		if r.Pins[0].SHA == sha {
			return r
		}
	}
	t.Fatalf("no revision at %s", sha)
	return RevisionView{}
}

func stageRevision(t *testing.T, s *Session, id string) UpdateView {
	t.Helper()
	u, err := s.StageRevision(context.Background(), "acme", id, nil)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Returning to an approved revision stages the exact old commit, shows
// what changes and where, moves only that source once applied, and leaves
// the runtimes for install. The ref stays and offers the newer one again.
func TestReturnToAnApprovedRevision(t *testing.T) {
	repo, home, src := updEnv(t)
	addZoo(t, repo, home)
	old := readPins(t, repo)["upstream/acme"]
	bump(t, src, "v2")
	s := load(t, repo, home)
	if _, err := s.UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	vettest.Approve(repo)
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	newer := readPins(t, repo)
	before := snapshotFiles(t, home)
	runtimes := runtimeFiles(t, home)

	rev := revisionAt(t, s, old)
	if rev.Current || rev.Until.IsZero() {
		t.Errorf("revision %+v", rev)
	}
	u := stageRevision(t, s, rev.ID)
	if u.Result != UpdateAvailable || !u.Returning || u.ProposedPins[0].SHA != old || u.CurrentPins[0].SHA != newer["upstream/acme"] {
		t.Fatalf("staged %+v", u)
	}
	if len(u.Components) != 2 || u.Components[1].Change != ChangeChanged || len(u.Components[1].Destinations) != 4 {
		t.Errorf("components %+v", u.Components)
	}
	for _, c := range u.Components {
		if c.Approval != UpdateApproved { // the ledger holds v1's digests
			t.Errorf("%s reads %s", c.ID, c.Approval)
		}
	}
	if v, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills); err != nil || len(v.Files) != 1 || v.Base != "current" {
		t.Errorf("review %v %+v", err, v)
	}
	if !equalFiles(before, snapshotFiles(t, home)) {
		t.Fatal("previewing the return changed a file")
	}
	if err := s.PostponeUpdate(u.ID, ""); err == nil {
		t.Error("postponed a return")
	}

	if _, err := s.ApplyUpdate(context.Background(), u.ID, "v2 broke profiling", nil); err != nil {
		t.Fatal(err)
	}
	pins := readPins(t, repo)
	if pins["upstream/acme"] != old || pins["upstream/zoo"] != newer["upstream/zoo"] {
		t.Errorf("pins %v, want only acme back at %s", pins, old)
	}
	if !equalFiles(runtimes, runtimeFiles(t, home)) {
		t.Error("returning wrote to a runtime")
	}
	e := historyOf(t, s, "acme").Entries[0]
	if e.Kind != string(history.Return) || e.Outcome != "applied" || e.Note != "v2 broke profiling" || e.To[0].SHA != old {
		t.Errorf("entry %+v", e)
	}
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(home, ".claude/skills/go-profiling/SKILL.md")); !strings.Contains(got, "v1") {
		t.Errorf("installed %q", got)
	}
	views, err := s.CheckUpdates(context.Background(), []string{"acme"}, nil)
	if err != nil || views[0].Returning || views[0].ProposedPins[0].SHA != newer["upstream/acme"] {
		t.Errorf("the next check %v %+v", err, views)
	}
}

// A revision whose files the ledger does not hold needs a review, also
// when the history says they were approved then.
func TestReturnToAnUnknownDigestNeedsAReview(t *testing.T) {
	repo, home, src := updEnv(t)
	bump(t, src, "v2")
	s := load(t, repo, home)
	old := readPins(t, repo)["upstream/acme"]
	if _, err := s.UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(vet.LedgerPath(repo)); err != nil {
		t.Fatal(err)
	}
	if err := history.Append(core.HistoryPath(home, repo), history.Record{
		Kind: history.Fetch, Outcome: history.Applied, Source: "acme", From: map[string]string{"acme": old}, To: map[string]string{"acme": old},
		Components: []history.Component{{ID: "skills/acme/go-profiling", Change: "changed", Approved: true}},
	}); err != nil {
		t.Fatal(err)
	}
	s = load(t, repo, home)
	u := stageRevision(t, s, revisionAt(t, s, old).ID)
	if len(u.Blockers) != 2 {
		t.Fatalf("blockers %v, want both reviews", u.Blockers)
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrUpdateBlocked) {
		t.Fatalf("apply = %v", err)
	}
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if readPins(t, repo)["upstream/acme"] != old {
		t.Error("the pin did not move back")
	}
}

// matrix: proceed
func TestUnavailableRevisionFailsTheCheckAlone(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	at := func(sha string) string {
		t.Helper()
		if err := history.Append(core.HistoryPath(home, repo), history.Record{
			ID: "x" + sha[:4], Kind: history.Update, Outcome: history.Applied, Source: "acme",
			From: map[string]string{"acme": sha}, To: map[string]string{"acme": readPins(t, repo)["upstream/acme"]},
		}); err != nil {
			t.Fatal(err)
		}
		return "x" + sha[:4] + ".from"
	}
	gone, option := at(strings.Repeat("d", 40)), at("--upload-pack=touch")
	before := snapshotFiles(t, home)
	if u := stageRevision(t, s, gone); u.Result != UpdateFailed || u.Error == "" || u.ID != "" {
		t.Fatalf("a commit the remote does not have: %+v", u)
	}
	if u := stageRevision(t, s, option); u.Result != UpdateFailed || !strings.Contains(u.Error, "not a full commit id") {
		t.Fatalf("a damaged commit: %+v", u)
	}
	if _, err := s.StageRevision(context.Background(), "acme", "nope", nil); !errors.Is(err, ErrUnknownRevision) {
		t.Errorf("unknown revision: %v", err)
	}
	if _, err := s.StageRevision(context.Background(), "nope", gone, nil); !errors.Is(err, ErrUnknownRevision) {
		t.Errorf("unknown source: %v", err)
	}
	if !equalFiles(before, snapshotFiles(t, home)) {
		t.Error("a failed preview changed a file")
	}
	// what was staged and reviewed before stays
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	if got := stageRevision(t, s, gone); got.ID != u.ID || len(got.Blockers) != 1 || !strings.Contains(got.Error, "could not be fetched") {
		t.Errorf("after a failed preview %+v", got)
	}
}

func TestReturnPreviewExpiresAndCancels(t *testing.T) {
	repo, home, src := updEnv(t)
	ownTempDir(t)
	old := readPins(t, repo)["upstream/acme"]
	bump(t, src, "v2")
	s := load(t, repo, home)
	if _, err := s.UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	vettest.Approve(repo)
	id := revisionAt(t, s, old).ID

	// cancelled while it fetches: nothing staged, nothing written
	before := snapshotFiles(t, home)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := s.StageRevision(ctx, "acme", id, func(string) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preview = %v", err)
	}
	if len(s.Updates()) != 0 || len(stagedDirs(t)) != 0 || !equalFiles(before, snapshotFiles(t, home)) {
		t.Error("a cancelled preview left something")
	}

	// discarded: the same
	u := stageRevision(t, s, id)
	if err := s.DiscardUpdate(u.ID); err != nil || len(stagedDirs(t)) != 0 || !equalFiles(before, snapshotFiles(t, home)) {
		t.Errorf("discard = %v", err)
	}

	// the source moved after the preview: apply refuses and writes nothing
	u = stageRevision(t, s, id)
	bump(t, src, "v3")
	if _, err := load(t, repo, home).UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	pin := readPins(t, repo)["upstream/acme"]
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrStaleUpdate) {
		t.Errorf("stale preview = %v", err)
	}
	if readPins(t, repo)["upstream/acme"] != pin {
		t.Error("a stale preview moved the pin")
	}
}

// A component the older revision lacks is listed as removed, and blocks
// while install.yml names it.
func TestReturnShowsRemovalsAndBlocksNamedOnes(t *testing.T) {
	repo, home, src := updEnv(t)
	old := readPins(t, repo)["upstream/acme"]
	write(t, filepath.Join(src, "skills/late/SKILL.md"), "---\nname: late\ndescription: late\n---\n")
	commitAll(t, src)
	s := load(t, repo, home)
	if _, err := s.UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	vettest.Approve(repo)
	inst := filepath.Join(repo, "install.yml")
	saved := read(t, inst)
	write(t, inst, strings.Replace(saved, "codex:\n    skills: [go-profiling]", "codex:\n    skills: [go-profiling, late]", 1))
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	u := stageRevision(t, s, revisionAt(t, s, old).ID)
	if len(u.Components) != 1 || u.Components[0].Change != ChangeRemoved || u.Components[0].Key != "acme/late" || len(u.Components[0].Destinations) != 2 {
		t.Fatalf("components %+v", u.Components)
	}
	if len(u.Blockers) != 1 || !strings.Contains(u.Blockers[0], "codex's skills list names it") {
		t.Errorf("blockers %v", u.Blockers)
	}
	write(t, inst, saved)
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if err := s.CanApplyUpdate(u.ID); err != nil {
		t.Errorf("after the list no longer names it: %v", err)
	}
}

// The exact revision that was put off can be staged after the ref moved.
func TestPostponedRevisionCanBeStagedAfterTheRefMoved(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	if err := s.PostponeUpdate(u.ID, ""); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v3")
	got := stageRevision(t, s, s.Postponements()[0].ID)
	if got.ProposedPins[0] != u.ProposedPins[0] || got.Returning || got.Postponed || len(got.Blockers) != 2 {
		t.Errorf("staged %+v", got)
	}
}
