package app

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/vet"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// updEnv is a config that vendors two skills, go-profiling and
// format-on-write, from a local repository through vendir. Four
// runtimes select go-profiling; only claude also selects
// format-on-write. Everything is approved. It needs git and vendir.
func updEnv(t *testing.T) (repo, home, remote string) {
	t.Helper()
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home = t.TempDir()
	repo = filepath.Join(home, "repo")
	src := t.TempDir()
	write(t, filepath.Join(src, "skills/go-profiling/SKILL.md"), "---\nname: go-profiling\ndescription: profile go\n---\nv1\n")
	write(t, filepath.Join(src, "skills/format-on-write/SKILL.md"), "---\nname: format-on-write\ndescription: format\n---\nv1\n")
	gitIn(t, src, "init", "-q", "-b", "main")
	commitAll(t, src)
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(src)}
	remote = u.String()
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n"+
		"  - path: upstream\n    contents:\n      - path: acme\n        git:\n          url: "+remote+"\n          ref: main\n"+
		"        includePaths:\n          - skills/**/*\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n"+
		"  claude:\n    skills: all\n"+
		"  codex:\n    skills: [go-profiling]\n"+
		"  opencode:\n    skills: [go-profiling]\n"+
		"  pi:\n    skills: [go-profiling]\n")
	write(t, filepath.Join(repo, "skills/own/SKILL.md"), "---\nname: own\ndescription: own skill\n---\n")
	s := load(t, repo, home)
	if rep, err := s.Run("update"); err != nil {
		t.Fatalf("update: %v %+v", err, rep)
	}
	vettest.Approve(repo)
	return repo, home, src
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "next")
}

// bump changes both skills upstream.
func bump(t *testing.T, src, body string) {
	t.Helper()
	write(t, filepath.Join(src, "skills/go-profiling/SKILL.md"), "---\nname: go-profiling\ndescription: profile go\n---\n"+body+"\n")
	write(t, filepath.Join(src, "skills/format-on-write/SKILL.md"), "---\nname: format-on-write\ndescription: format\n---\n"+body+"\n")
	commitAll(t, src)
}

// snapshotFiles reads every file under root, so a test can say nothing
// changed there.
func snapshotFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = string(data)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

func equalFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func checkOne(t *testing.T, s *Session) UpdateView {
	t.Helper()
	views, err := s.CheckUpdates(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("updates %+v", views)
	}
	return views[0]
}

func needsReview(s *Session) []string {
	var out []string
	for _, c := range s.Components() {
		if c.Selected && (c.Approval == ApprovalNeedsReview || c.Approval == ApprovalRefused) {
			out = append(out, c.ID)
		}
	}
	return out
}

func markReviewed(t *testing.T, s *Session, u UpdateView, key string) {
	t.Helper()
	v, err := s.ReviewUpdate(u.ID, key, Skills)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkReviewed(v.ID); err != nil {
		t.Fatal(err)
	}
}

// Checking, reviewing and discarding leave the lock, upstream/, the
// ledger and the runtimes alone, and a pending update does not keep the
// approved config from installing.
func TestCheckReviewDiscardChangeNothingOnDisk(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if rep, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); err != nil {
		t.Fatalf("install: %v %+v", err, rep)
	}
	bump(t, src, "v2")
	before := snapshotFiles(t, home)

	u := checkOne(t, s)
	if u.Result != UpdateAvailable || u.Stale || u.PinOnly || len(u.Components) != 2 {
		t.Fatalf("update %+v", u)
	}
	if u.CurrentPins[0].SHA == u.ProposedPins[0].SHA {
		t.Fatalf("pins did not move: %+v", u)
	}
	if !slices.Equal(u.Blockers, []string{"acme/format-on-write (skills) needs review", "acme/go-profiling (skills) needs review"}) {
		t.Fatalf("blockers %q", u.Blockers)
	}
	for _, c := range u.Components {
		if c.Change != ChangeChanged || c.Approval != UpdateNeedsReview || c.CurrentDigest == "" || c.ProposedDigest == c.CurrentDigest {
			t.Fatalf("component %+v", c)
		}
	}
	if c := component(t, s, Skills, "go-profiling"); c.Approval != ApprovalApproved || c.Update != ComponentUpdateAvailable ||
		c.ID != "skills/acme/go-profiling" || !c.Vendored || c.Source != "acme" {
		t.Fatalf("component %+v", c)
	}
	if got := needsReview(s); len(got) != 0 {
		t.Fatalf("a candidate update counts as a review: %v", got)
	}

	v, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
	if err != nil {
		t.Fatal(err)
	}
	if v.ID == "" || v.Update != u.ID || v.BaseLabel != "current files (approved)" || len(v.Current) != 0 ||
		len(v.Files) != 1 || v.Files[0].Change != "changed" || len(v.Destinations) != 4 || v.ProposedPin != u.ProposedPins[0].SHA {
		t.Fatalf("review %+v", v)
	}
	if err := s.Approve(v.ID); !errors.Is(err, ErrUnknownReview) {
		t.Fatalf("Approve of an update review = %v, want ErrUnknownReview", err)
	}
	if err := s.MarkReviewed(v.ID); err != nil {
		t.Fatal(err)
	}
	if c := component(t, s, Skills, "go-profiling"); c.Update != UpdateReviewed {
		t.Fatalf("after mark %+v", c)
	}
	if after := snapshotFiles(t, home); !equalFiles(before, after) {
		t.Fatal("check or review wrote under home")
	}
	// the approved current config still installs while the update waits
	if rep, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); err != nil {
		t.Fatalf("install with a pending update: %v %+v", err, rep)
	}
	installed := snapshotFiles(t, home)
	dir := s.updates["acme"].staged.Dir
	if err := s.DiscardUpdate(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("discard left the staged files")
	}
	if len(s.Updates()) != 0 || component(t, s, Skills, "go-profiling").Update != "" {
		t.Fatal("discard left the update")
	}
	if after := snapshotFiles(t, home); !equalFiles(installed, after) {
		t.Fatal("discard wrote under home")
	}
	if err := s.DiscardUpdate(u.ID); !errors.Is(err, ErrUnknownUpdate) {
		t.Fatalf("second discard = %v", err)
	}
}

// Two selected components changed together: one review cannot move the
// pin; after both, one apply moves only that source's pin, records both
// approvals and installs nothing.
// matrix: block
func TestApplyNeedsEveryReviewAndMovesOnlyThatSource(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	runtimes := snapshotFiles(t, filepath.Join(home, ".claude"))

	markReviewed(t, s, u, "acme/go-profiling")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrUpdateBlocked) ||
		!strings.Contains(err.Error(), "format-on-write") {
		t.Fatalf("apply after one review = %v", err)
	}
	if got := s.Updates()[0].Blockers; !slices.Equal(got, []string{"acme/format-on-write (skills) needs review"}) {
		t.Fatalf("blockers %q", got)
	}
	markReviewed(t, s, u, "acme/format-on-write")
	if !slices.Equal(s.Updates()[0].Blockers, []string{}) {
		t.Fatalf("blockers after both %q", s.Updates()[0].Blockers)
	}
	pinBefore := readPins(t, repo)["upstream/acme"]
	rep, err := s.ApplyUpdate(context.Background(), u.ID, "", nil)
	if err != nil {
		t.Fatalf("apply: %v %+v", err, rep)
	}
	if p := readPins(t, repo)["upstream/acme"]; p != u.ProposedPins[0].SHA || p == pinBefore {
		t.Fatalf("pin %s, want %s", p, u.ProposedPins[0].SHA)
	}
	if !strings.Contains(read(t, filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md")), "v2") {
		t.Fatal("upstream not updated")
	}
	approvals := 0
	for _, l := range rep.Lines {
		if strings.HasPrefix(l, "approved ") {
			approvals++
		}
	}
	if approvals != 2 || rep.Verb != "apply-update" || !slices.ContainsFunc(rep.Changes, func(c ChangeView) bool { return c.Kind == "pin" }) {
		t.Fatalf("report %+v", rep)
	}
	if got := needsReview(s); len(got) != 0 {
		t.Fatalf("after apply still needs review: %v", got)
	}
	if len(s.Updates()) != 0 {
		t.Fatal("apply kept the update")
	}
	if after := snapshotFiles(t, filepath.Join(home, ".claude")); !equalFiles(runtimes, after) {
		t.Fatal("apply changed runtime files")
	}
	// the tree before the update is kept, under the old pin
	if slices.ContainsFunc(rep.Changes, func(c ChangeView) bool { return c.Kind == "no-snapshot" }) {
		t.Fatalf("apply kept no snapshot: %+v", rep.Changes)
	}
	if snap, ok, err := fetch.LatestSnapshot(core.SnapshotDir(home, repo), "acme"); err != nil || !ok ||
		!strings.HasSuffix(snap, "_"+pinBefore[:12]) || !strings.Contains(read(t, filepath.Join(snap, "skills/go-profiling/SKILL.md")), "v1") {
		t.Fatalf("snapshot %q %v %v", snap, ok, err)
	}
	// the change now reads as drift: install is the next step
	if !slices.ContainsFunc(s.Needs(), func(n Need) bool { return n.Kind == NeedDrift }) {
		t.Fatalf("needs %+v", s.Needs())
	}
}

func readPins(t *testing.T, repo string) map[string]string {
	t.Helper()
	p, err := manifest.LoadLockPins(repo)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// An unselected changed component needs no review to apply; it lands
// unapproved and blocks nothing until it is selected.
func TestUnselectedChangeNeedsNoReview(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if _, err := s.SetExclude("claude", Skills, []string{"format-on-write"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if c := component(t, s, Skills, "format-on-write"); c.Selected || c.Approval != ApprovalNeedsReview {
		t.Fatalf("format-on-write %+v", c)
	}
	if got := needsReview(s); len(got) != 0 {
		t.Fatalf("unselected counts: %v", got)
	}
	// selecting it brings its missing approval into the count once saved
	if _, err := s.SetExclude("claude", Skills, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := needsReview(s); !slices.Equal(got, []string{"skills/acme/format-on-write"}) {
		t.Fatalf("needs review %v", got)
	}
	if _, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); !IsUnapproved(err) {
		t.Fatalf("install with an unapproved selection = %v", err)
	}
	// deselecting its last destination clears the blocker
	if _, err := s.SetExclude("claude", Skills, []string{"format-on-write"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := needsReview(s); len(got) != 0 {
		t.Fatalf("after deselect %v", got)
	}
}

// Apply fetches the commit that was checked and reviewed, even after
// the remote ref moved on.
func TestApplyLandsTheCheckedCommitAfterTheRefMoved(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "reviewed")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	bump(t, src, "unseen")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md")); !strings.Contains(got, "reviewed") {
		t.Fatalf("applied %q, want the reviewed bytes", got)
	}
	if got := needsReview(s); len(got) != 0 {
		t.Fatalf("needs review %v", got)
	}
}

// A changed staged file or a changed source invalidates the consent.
// matrix: block
func TestStaleInputsRefuseApply(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")

	staged := filepath.Join(s.updates["acme"].staged.Dir, "upstream/acme/skills/go-profiling/SKILL.md")
	orig := read(t, staged)
	write(t, staged, orig+"unseen\n")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("apply after a staged file changed = %v", err)
	}
	if _, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("review after a staged file changed = %v", err)
	}
	write(t, staged, orig)

	lock := read(t, filepath.Join(repo, "dotcrate.lock"))
	write(t, filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md"), "hand edit\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if !s.Updates()[0].Stale {
		t.Fatal("update not stale after the source's files changed")
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("apply after the source changed = %v", err)
	}
	if read(t, filepath.Join(repo, "dotcrate.lock")) != lock {
		t.Fatal("a refused apply wrote dotcrate.lock")
	}
}

// A failed ledger write after the pin moved leaves the approvals it did
// not record visible as outstanding.
// matrix: block
func TestFailedLedgerWriteLeavesApprovalsOutstanding(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	appendLedger = func(string, vet.Entry) error { return errors.New("disk full") }
	t.Cleanup(func() { appendLedger = vet.Append })
	rep, err := s.ApplyUpdate(context.Background(), u.ID, "", nil)
	if err == nil || !strings.Contains(err.Error(), "disk full") || !rep.Failed {
		t.Fatalf("apply = %v %+v", err, rep)
	}
	if readPins(t, repo)["upstream/acme"] != u.ProposedPins[0].SHA {
		t.Fatal("the pin did not move")
	}
	if got := needsReview(s); len(got) != 2 {
		t.Fatalf("needs review after a failed ledger write %v, want both", got)
	}
}

// A component the update removes while a literal list names it blocks
// the apply with a reason; one an all list picks up does not.
// matrix: block
func TestRemovedComponentNamedByAListBlocks(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if err := os.RemoveAll(filepath.Join(src, "skills/go-profiling")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, src)
	u := checkOne(t, s)
	if len(u.Components) != 1 || u.Components[0].Change != ChangeRemoved || !u.Components[0].Selected {
		t.Fatalf("components %+v", u.Components)
	}
	if len(u.Blockers) != 3 || !strings.Contains(u.Blockers[0], "is not in the proposed revision") {
		t.Fatalf("blockers %q", u.Blockers)
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrUpdateBlocked) {
		t.Fatalf("apply = %v", err)
	}
}

// Runtimes that share a preset share one blocker, which names the preset:
// that is the one place to edit.
func TestRemovedComponentNamedByAPresetBlocksOnce(t *testing.T) {
	repo, home, src := updEnv(t)
	write(t, filepath.Join(repo, "install.yml"), "presets:\n  lean: [go-profiling, own]\nruntimes:\n"+
		"  codex:\n    skills: preset:lean\n  pi:\n    skills: preset:lean\n")
	s := load(t, repo, home)
	if err := os.RemoveAll(filepath.Join(src, "skills/go-profiling")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, src)
	u := checkOne(t, s)
	if len(u.Blockers) != 1 || !strings.Contains(u.Blockers[0], "preset lean's list names it") {
		t.Fatalf("blockers %q", u.Blockers)
	}
	if _, err := s.TogglePreset("lean", "go-profiling", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if b := s.Updates()[0].Blockers; len(b) != 0 {
		t.Fatalf("blockers after the preset dropped it %q", b)
	}
}

// A component the update removes while an `all` list's exclude entries
// name it blocks the apply until the exclusion is removed, because an
// unknown exclude entry makes the config fail to compose.
func TestRemovedComponentNamedByExcludeBlocks(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if _, err := s.Toggle("claude", Skills, "format-on-write", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "skills/format-on-write")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, src)
	u := checkOne(t, s)
	if len(u.Blockers) != 1 || !strings.Contains(u.Blockers[0], "exclude list names it") {
		t.Fatalf("blockers %q", u.Blockers)
	}
	if err := s.CanApplyUpdate(u.ID); !errors.Is(err, ErrUpdateBlocked) {
		t.Fatalf("CanApplyUpdate = %v, want ErrUpdateBlocked", err)
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrUpdateBlocked) {
		t.Fatalf("apply = %v, want ErrUpdateBlocked", err)
	}
	// Removing the exclusion clears the blocker and leaves a composable config.
	if _, err := s.SetExclude("claude", Skills, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := s.CanApplyUpdate(u.ID); err != nil {
		t.Fatalf("CanApplyUpdate after removing exclude = %v", err)
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatalf("apply after removing exclude = %v", err)
	}
	if s.PlanError() != "" {
		t.Fatalf("PlanError after apply = %q", s.PlanError())
	}
}

// An unchanged source reports unchanged and keeps nothing staged; an
// unreachable one fails alone.
// matrix: proceed
func TestCheckReportsUnchangedAndFailedSeparately(t *testing.T) {
	repo, home, _ := updEnv(t)
	s := load(t, repo, home)
	u := checkOne(t, s)
	if u.Result != UpdateUnchanged || u.ID != "" || u.CheckedAt.IsZero() {
		t.Fatalf("update %+v", u)
	}
	if err := s.SetRef("acme", "no-such-branch"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	u = checkOne(t, s)
	if u.Result != UpdateFailed || u.Error == "" {
		t.Fatalf("update %+v", u)
	}
	if _, err := s.CheckUpdates(context.Background(), []string{"nope"}, nil); err == nil {
		t.Fatal("check of an undeclared source succeeded")
	}
}

// A failed check, and a run that the history does not hold, keep an error as
// text. A path in it stays on one line.
func TestAStoredErrorKeepsAPathOnOneLine(t *testing.T) {
	if goruntime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a line break in a file name and a directory that cannot be read")
	}
	repo, home, _ := updEnv(t)
	s := load(t, repo, home)
	us, err := s.CheckUpdates(context.Background(), nil, func(string) {
		if err := os.Mkdir(filepath.Join(repo, "upstream", "acme", "skills", "go-profiling", "a\nb"), 0); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil || us[0].Result != UpdateFailed || !strings.Contains(us[0].Error, `a\nb: permission denied`) {
		t.Errorf("check: %+v, %v", us, err)
	}
	var rep Report
	if _ = finish(s.record(history.Update, ""), &rep, nil); !strings.Contains(rep.Unrecorded, `a\nb: permission denied`) {
		t.Errorf("history: %+v", rep)
	}
}

// RunInstall refuses a plan that changed since it was previewed, before
// any runtime mutation.
// matrix: block
func TestRunInstallRefusesAChangedPlan(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	previewed := s.PlanDigest()
	if previewed == "" {
		t.Fatal("no plan digest")
	}
	write(t, filepath.Join(repo, "skills/alpha/SKILL.md"), "---\nname: alpha\ndescription: changed after preview\n---\n")
	before := snapshotFiles(t, filepath.Join(home, ".claude"))
	if _, err := s.RunInstall(context.Background(), previewed, nil); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("install of a changed plan = %v", err)
	}
	if after := snapshotFiles(t, filepath.Join(home, ".claude")); !equalFiles(before, after) {
		t.Fatal("a refused install wrote runtime files")
	}
	if s.PlanDigest() == previewed {
		t.Fatal("the digest did not follow the change")
	}
	if rep, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); err != nil {
		t.Fatalf("install of the previewed plan: %v %+v", err, rep)
	}
}

// Components carry approval for the files in the config now.
func TestComponentsShowApproval(t *testing.T) {
	repo, home := unvetted(t)
	s := load(t, repo, home)
	if c := component(t, s, Skills, "gamma"); c.Approval != ApprovalNeedsReview || !c.Vendored || c.Digest == "" || !c.Selected {
		t.Fatalf("gamma %+v", c)
	}
	if c := component(t, s, Skills, "alpha"); c.Approval != ApprovalOwn || c.Vendored || c.Digest != "" {
		t.Fatalf("alpha %+v", c)
	}
	views, err := s.Vet("")
	if err != nil || len(views) != 1 {
		t.Fatal(views, err)
	}
	if err := s.Approve(views[0].ID); err != nil {
		t.Fatal(err)
	}
	if c := component(t, s, Skills, "gamma"); c.Approval != ApprovalApproved {
		t.Fatalf("after approve %+v", c)
	}
}

// The prototype's example: two selected unapproved components count two
// reviews, then one, then none; approval changes no status verdict, and
// codex selects one of them.
func TestReviewCountFallsWithEachApproval(t *testing.T) {
	repo, home, _ := updEnv(t)
	if err := os.Remove(vet.LedgerPath(repo)); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	if got := needsReview(s); len(got) != 2 {
		t.Fatalf("needs review %v, want 2", got)
	}
	codex := 0
	for _, c := range s.Components() {
		if c.Runtimes["codex"] == Included {
			codex++
		}
	}
	if codex != 1 {
		t.Fatalf("codex selects %d components, want 1", codex)
	}
	status := s.Status()
	for want := 1; want >= 0; want-- {
		views, err := s.Vet("")
		if err != nil || len(views) == 0 {
			t.Fatal(views, err)
		}
		if err := s.Approve(views[0].ID); err != nil {
			t.Fatal(err)
		}
		if got := needsReview(s); len(got) != want {
			t.Fatalf("needs review %v, want %d", got, want)
		}
		if !slices.Equal(s.Status(), status) {
			t.Fatal("an approval changed a status verdict")
		}
	}
}

// Two components with one name from two sources stay two, and an
// override rename adds no review.
func TestSameNameFromTwoSourcesStaysDistinct(t *testing.T) {
	repo, home := unvetted(t)
	write(t, filepath.Join(repo, "upstream", "src-b", "skills", "gamma", "SKILL.md"), "---\nname: gamma\ndescription: other gamma\n---\n")
	write(t, filepath.Join(repo, "install.yml"), "overrides:\n  src-b/gamma: gamma-b\nruntimes:\n  claude:\n    skills: [gamma, gamma-b]\n")
	s := load(t, repo, home)
	var ids []string
	for _, c := range s.Components() {
		if c.Name == "gamma" {
			ids = append(ids, c.ID)
		}
	}
	if !slices.Equal(ids, []string{"skills/src-a/gamma", "skills/src-b/gamma"}) {
		t.Fatalf("ids %v", ids)
	}
	before := needsReview(s)
	if len(before) != 2 {
		t.Fatalf("needs review %v", before)
	}
	if _, err := s.SetOverride("src-b/gamma", "gamma-two"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if got := needsReview(s); !slices.Equal(got, before) {
		t.Fatalf("after a rename %v, want %v", got, before)
	}
}

// An update made outside dotcrate-ui (dotcrate update) shows in the current
// review queue after a refresh, and approving it needs no second fetch.
func TestCLIUpdateShowsInTheReviewQueue(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	other := load(t, repo, home)
	if _, err := other.UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if got := needsReview(s); len(got) != 2 {
		t.Fatalf("needs review %v, want both", got)
	}
	t.Setenv("PATH", t.TempDir()) // no git, no vendir: approval fetches nothing
	views, err := s.Vet("")
	if err != nil || len(views) != 2 {
		t.Fatal(views, err)
	}
	for _, v := range views {
		if v.BaseLabel == "" || len(v.Files) != 1 || v.Files[0].Change != "changed" {
			t.Fatalf("view %+v, want a diff from the approved snapshot", v)
		}
		if err := s.Approve(v.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := needsReview(s); len(got) != 0 {
		t.Fatalf("needs review %v", got)
	}
}

// A removed component an override names blocks the apply, since the
// override would then match nothing and the plan would not compose; one
// only an all list picks up does not block.
func TestRemovedComponentWithAnOverrideBlocks(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if err := os.RemoveAll(filepath.Join(src, "skills/format-on-write")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, src)
	if u := checkOne(t, s); len(u.Blockers) != 0 || len(u.Components) != 1 || !u.Components[0].Selected {
		t.Fatalf("an all-list removal blocks: %+v", u)
	}
	if _, err := s.SetOverride("acme/format-on-write", "fmt"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	u := s.Updates()[0]
	if len(u.Blockers) != 1 || !strings.Contains(u.Blockers[0], "overrides it") {
		t.Fatalf("blockers %q", u.Blockers)
	}
}

// A failed check keeps the staged update and its consent.
func TestFailedRecheckKeepsTheStagedUpdate(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	t.Setenv("PATH", t.TempDir()) // no git: the check fails
	again := checkOne(t, s)
	if again.ID != u.ID || again.Result != UpdateAvailable || !strings.HasPrefix(again.Error, "the last check failed") {
		t.Fatalf("after a failed check %+v", again)
	}
	if component(t, s, Skills, "go-profiling").Update != UpdateReviewed {
		t.Fatal("a failed check dropped the consent")
	}
}

func collisionBlockers(u UpdateView) []string {
	var out []string
	for _, b := range u.Blockers {
		if strings.Contains(b, "name collision") {
			out = append(out, b)
		}
	}
	return out
}

// applyBlocked asserts ApplyUpdate refuses with ErrUpdateBlocked naming
// want, and leaves the lock and upstream/ as they were.
func applyBlocked(t *testing.T, s *Session, repo, id, want string) {
	t.Helper()
	lock := read(t, filepath.Join(repo, "dotcrate.lock"))
	upstream := snapshotFiles(t, filepath.Join(repo, "upstream"))
	_, err := s.ApplyUpdate(context.Background(), id, "", nil)
	if !errors.Is(err, ErrUpdateBlocked) || !strings.Contains(err.Error(), want) {
		t.Fatalf("apply = %v, want blocked by %s", err, want)
	}
	if read(t, filepath.Join(repo, "dotcrate.lock")) != lock || !equalFiles(upstream, snapshotFiles(t, filepath.Join(repo, "upstream"))) {
		t.Fatal("a blocked apply changed the lock or upstream/")
	}
}

// An update that adds a skill whose installed name an own skill already
// has is blocked before anything moves, whether or not a runtime selects
// it; an override that renames the own skill clears the blocker.
// matrix: block
func TestUpdateAddingACollidingNameBlocks(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	write(t, filepath.Join(src, "skills/own/SKILL.md"), "---\nname: own\ndescription: acme own\n---\n")
	commitAll(t, src)
	u := checkOne(t, s)
	got := collisionBlockers(u)
	if len(got) != 1 || !strings.Contains(got[0], "own/own and acme/own") {
		t.Fatalf("collision blockers %q", u.Blockers)
	}
	applyBlocked(t, s, repo, u.ID, "own/own and acme/own")

	if _, err := s.SetOverride("own/own", "own-local"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	u = s.Updates()[0]
	if got := collisionBlockers(u); len(got) != 0 {
		t.Fatalf("after the override %q", got)
	}
	markReviewed(t, s, u, "acme/own")
	if rep, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatalf("apply: %v %+v", err, rep)
	}
}

// An override counts: an added skill whose name another component is
// renamed to collides.
func TestUpdateCollidingWithAnOverrideBlocks(t *testing.T) {
	repo, home, src := updEnv(t)
	write(t, filepath.Join(repo, "install.yml"), "overrides:\n  acme/go-profiling: profiling\nruntimes:\n"+
		"  codex:\n    skills: [profiling]\n")
	s := load(t, repo, home)
	write(t, filepath.Join(src, "skills/profiling/SKILL.md"), "---\nname: profiling\ndescription: other\n---\n")
	commitAll(t, src)
	u := checkOne(t, s)
	if len(u.Components) != 1 || u.Components[0].Change != ChangeAdded {
		t.Fatalf("components %+v", u.Components)
	}
	got := collisionBlockers(u)
	if len(got) != 1 || !strings.Contains(got[0], "acme/go-profiling and acme/profiling") {
		t.Fatalf("collision blockers %q", u.Blockers)
	}
	applyBlocked(t, s, repo, u.ID, "acme/profiling")
}

// A collision the config already has is not the update's to block, and
// apply checks the config as it is under the lock: a component another
// session added since the check is seen.
func TestApplyRevalidatesCollisionsUnderTheLock(t *testing.T) {
	repo, home, src := updEnv(t)
	write(t, filepath.Join(repo, "skills/format-on-write/SKILL.md"), "---\nname: format-on-write\ndescription: mine\n---\n")
	vettest.Approve(repo)
	s := load(t, repo, home)
	bump(t, src, "v2")
	write(t, filepath.Join(src, "skills/gamma/SKILL.md"), "---\nname: gamma\ndescription: g\n---\n")
	commitAll(t, src)
	u := checkOne(t, s)
	if got := collisionBlockers(u); len(got) != 0 {
		t.Fatalf("an existing collision blocks: %q", got)
	}
	for _, key := range []string{"acme/go-profiling", "acme/format-on-write", "acme/gamma"} {
		markReviewed(t, s, u, key)
	}
	if b := s.Updates()[0].Blockers; len(b) != 0 {
		t.Fatalf("blockers %q", b)
	}
	// another writer adds an own gamma after the check; the session has
	// not refreshed, so only the apply under the lock can see it
	write(t, filepath.Join(repo, "skills/gamma/SKILL.md"), "---\nname: gamma\ndescription: mine\n---\n")
	applyBlocked(t, s, repo, u.ID, "own/gamma and acme/gamma")
}

// Another source counts both ways: a clash it already has with this
// source blocks nothing, and a new one blocks. The source sorts after
// acme, so the gate's provider order must not read an old clash as new.
func TestUpdateCollisionWithAnotherSource(t *testing.T) {
	repo, home, src := updEnv(t)
	write(t, filepath.Join(repo, "upstream/zeta/skills/go-profiling/SKILL.md"), "---\nname: go-profiling\ndescription: zeta\n---\n")
	write(t, filepath.Join(repo, "upstream/zeta/skills/gamma/SKILL.md"), "---\nname: gamma\ndescription: zeta\n---\n")
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	if got := collisionBlockers(u); len(got) != 0 {
		t.Fatalf("an existing collision blocks: %q", got)
	}
	write(t, filepath.Join(src, "skills/gamma/SKILL.md"), "---\nname: gamma\ndescription: g\n---\n")
	commitAll(t, src)
	u = checkOne(t, s)
	got := collisionBlockers(u)
	if len(got) != 1 || !strings.Contains(got[0], "acme/gamma and zeta/gamma") {
		t.Fatalf("collision blockers %q", u.Blockers)
	}
	applyBlocked(t, s, repo, u.ID, "acme/gamma and zeta/gamma")
}

// A previously approved candidate digest needs no repeat approval, so
// ComponentView.Update reads UpdateReviewed immediately after CheckUpdates.
func TestAlreadyApprovedCandidateShowsReviewed(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	for _, key := range []string{"acme/go-profiling", "acme/format-on-write"} {
		markReviewed(t, s, u, key)
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	// Move back to v1 and apply so v2 is already in dotcrate.vetted.
	bump(t, src, "v1")
	uBack := checkOne(t, s)
	if c := component(t, s, Skills, "go-profiling"); c.Update != UpdateReviewed {
		t.Fatalf("already-approved candidate Update = %q, want %q", c.Update, UpdateReviewed)
	}
	if err := s.CanApplyUpdate(uBack.ID); err != nil {
		t.Fatalf("CanApplyUpdate on already-approved candidate = %v", err)
	}
}

// ReviewUpdate and MarkReviewed refuse with ErrStaleUpdate and drop
// prior consent when the source on disk changed since CheckUpdates.
func TestReviewAndMarkRefuseStaleSource(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	rv, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
	if err != nil {
		t.Fatal(err)
	}
	// Mutate the source on disk behind the staged update.
	write(t, filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md"), "---\nname: go-profiling\ndescription: disk edit\n---\n")
	if err := s.MarkReviewed(rv.ID); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("MarkReviewed after disk edit = %v, want ErrStaleUpdate", err)
	}
	if _, err := s.ReviewUpdate(u.ID, "acme/format-on-write", Skills); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("ReviewUpdate after disk edit = %v, want ErrStaleUpdate", err)
	}
	if err := s.CanApplyUpdate(u.ID); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("CanApplyUpdate after disk edit = %v, want ErrStaleUpdate", err)
	}
}

// RecordView and VerdictView carry ComponentID so a skill and an agent
// definition sharing origin/name remain distinct.
func TestRecordsAndVerdictsCarryComponentID(t *testing.T) {
	repo, home, _ := updEnv(t)
	write(t, filepath.Join(repo, "skills/shared/SKILL.md"), "---\nname: shared\ndescription: skill\n---\n")
	write(t, filepath.Join(repo, "agents/shared.md"), "---\nname: shared\ndescription: agent\n---\n\nbody\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [shared]\n    agents: [shared]\n")
	s := load(t, repo, home)
	recIDs := map[string]bool{}
	for _, r := range s.Records() {
		if r.ComponentID != "" {
			recIDs[r.ComponentID] = true
		}
	}
	if !recIDs["skills/own/shared"] || !recIDs["agents/own/shared"] {
		t.Fatalf("record ComponentIDs = %v", recIDs)
	}
	verdictIDs := map[string]bool{}
	for _, v := range s.Status() {
		if v.ComponentID != "" {
			verdictIDs[v.ComponentID] = true
		}
	}
	if !verdictIDs["skills/own/shared"] || !verdictIDs["agents/own/shared"] {
		t.Fatalf("verdict ComponentIDs = %v", verdictIDs)
	}
}

// stagedDirs lists the staging directories under the temp directory.
func stagedDirs(t *testing.T) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(os.TempDir(), "dotcrate-update-*"))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

// ownTempDir gives the test a temp directory of its own, so it can count
// the staging directories in it.
func ownTempDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, dir)
	}
}

// A successful check of the same source replaces the staged update, also
// at the same commit: its consent, its ID, its open reviews and its files
// go. Nothing under home changes.
func TestSuccessfulRecheckClearsReviews(t *testing.T) {
	repo, home, src := updEnv(t)
	ownTempDir(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	before := snapshotFiles(t, home)
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	open, err := s.ReviewUpdate(u.ID, "acme/format-on-write", Skills)
	if err != nil {
		t.Fatal(err)
	}

	again := checkOne(t, s)
	if again.ID == u.ID || again.Result != UpdateAvailable || len(again.Blockers) != 2 {
		t.Fatalf("after a recheck %+v, want a new update with both reviews open", again)
	}
	if got := component(t, s, Skills, "go-profiling").Update; got != ComponentUpdateAvailable {
		t.Fatalf("go-profiling update %q after a recheck", got)
	}
	if err := s.MarkReviewed(open.ID); !errors.Is(err, ErrUnknownReview) {
		t.Fatalf("MarkReviewed of the replaced update's review = %v", err)
	}
	if _, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills); !errors.Is(err, ErrUnknownUpdate) {
		t.Fatalf("ReviewUpdate of the replaced update = %v", err)
	}
	if dirs := stagedDirs(t); len(dirs) != 1 {
		t.Fatalf("staging directories %v, want only the new one", dirs)
	}
	if !equalFiles(before, snapshotFiles(t, home)) {
		t.Fatal("a recheck wrote under home")
	}
}

// A check cancelled while it fetches keeps the staged update and its
// consent, removes what it had staged and writes nothing under home.
func TestCancelledCheckKeepsReviews(t *testing.T) {
	repo, home, src := updEnv(t)
	ownTempDir(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	before := snapshotFiles(t, home)
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// the progress line comes just before the fetch starts
	if _, err := s.CheckUpdates(ctx, nil, func(string) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled check = %v", err)
	}
	got := s.Updates()
	if len(got) != 1 || got[0].ID != u.ID || got[0].Error != "" || len(got[0].Blockers) != 1 {
		t.Fatalf("after a cancelled check %+v", got)
	}
	if c := component(t, s, Skills, "go-profiling"); c.Update != UpdateReviewed {
		t.Fatalf("a cancelled check dropped the consent: %+v", c)
	}
	if dirs := stagedDirs(t); len(dirs) != 1 {
		t.Fatalf("staging directories %v, want only the kept update's", dirs)
	}
	if !equalFiles(before, snapshotFiles(t, home)) {
		t.Fatal("a cancelled check wrote under home")
	}
}

// Updates and reviews belong to one session: another session does not
// know their IDs, and closing the session removes them and their files.
func TestUpdatesExpireWithTheSession(t *testing.T) {
	repo, home, src := updEnv(t)
	ownTempDir(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	before := snapshotFiles(t, home)
	u := checkOne(t, s)
	v, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
	if err != nil {
		t.Fatal(err)
	}
	gone := func(s *Session) {
		t.Helper()
		if len(s.Updates()) != 0 {
			t.Fatalf("updates %+v", s.Updates())
		}
		if err := s.MarkReviewed(v.ID); !errors.Is(err, ErrUnknownReview) {
			t.Fatalf("MarkReviewed = %v", err)
		}
		if _, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills); !errors.Is(err, ErrUnknownUpdate) {
			t.Fatalf("ReviewUpdate = %v", err)
		}
		if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrUnknownUpdate) {
			t.Fatalf("ApplyUpdate = %v", err)
		}
	}
	gone(load(t, repo, home))
	s.Close()
	gone(s)
	if dirs := stagedDirs(t); len(dirs) != 0 {
		t.Fatalf("Close left %v", dirs)
	}
	if !equalFiles(before, snapshotFiles(t, home)) {
		t.Fatal("the session wrote under home")
	}
}

// Without an approved base a review shows every proposed file and labels
// no base; the current files, which nobody approved, are offered as a
// second diff. With an approved snapshot older than the current files,
// the snapshot is the base.
func TestReviewNamesItsBaseOrShowsEveryFile(t *testing.T) {
	repo, home, src := updEnv(t)
	// an unapproved v2 lands in the config, as dotcrate update leaves it
	bump(t, src, "v2")
	if _, err := load(t, repo, home).UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v3")

	review := func() VetView {
		t.Helper()
		s := load(t, repo, home)
		defer s.Close()
		v, err := s.ReviewUpdate(checkOne(t, s).ID, "acme/go-profiling", Skills)
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Files) != 1 || len(v.Current) != 1 || v.Current[0].Change != "changed" {
			t.Fatalf("review %+v", v)
		}
		return v
	}
	v := review()
	if !strings.HasPrefix(v.BaseLabel, "approved snapshot ") || v.Files[0].Change != "changed" {
		t.Fatalf("with an approved snapshot: base %q, change %q", v.BaseLabel, v.Files[0].Change)
	}
	if err := os.Remove(vet.LedgerPath(repo)); err != nil {
		t.Fatal(err)
	}
	v = review()
	if v.Base != "" || v.BaseLabel != "" || v.Files[0].Change != "added" {
		t.Fatalf("without an approval: base %q %q, change %q", v.Base, v.BaseLabel, v.Files[0].Change)
	}
}

// A staged file that changed after the check expires the whole update,
// whichever call finds it: every consent goes, and putting the old bytes
// back does not revive it. Only a new check does.
func TestTamperedCandidateExpiresTheUpdate(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	for name, find := range map[string]func(u UpdateView, open string) error{
		"review": func(u UpdateView, _ string) error {
			_, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
			return err
		},
		"mark": func(_ UpdateView, open string) error {
			err := s.MarkReviewed(open)
			if !errors.Is(err, ErrDigestChanged) {
				return err
			}
			return ErrStaleUpdate
		},
		"apply": func(u UpdateView, _ string) error {
			_, err := s.ApplyUpdate(context.Background(), u.ID, "", nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			u := checkOne(t, s)
			open, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
			if err != nil {
				t.Fatal(err)
			}
			markReviewed(t, s, u, "acme/go-profiling")
			markReviewed(t, s, u, "acme/format-on-write")
			before := snapshotFiles(t, home)
			staged := filepath.Join(s.updates["acme"].staged.Dir, "upstream/acme/skills/go-profiling/SKILL.md")
			orig := read(t, staged)
			write(t, staged, orig+"unseen\n")
			if err := find(u, open.ID); !errors.Is(err, ErrStaleUpdate) {
				t.Fatalf("tampered candidate: %v", err)
			}
			write(t, staged, orig)
			got := s.Updates()[0]
			if !got.Stale || len(got.Blockers) != 2 {
				t.Fatalf("after tampering: %+v, want stale with both reviews open", got)
			}
			if err := s.CanApplyUpdate(u.ID); !errors.Is(err, ErrStaleUpdate) {
				t.Fatalf("CanApplyUpdate = %v", err)
			}
			if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); !errors.Is(err, ErrStaleUpdate) {
				t.Fatalf("ApplyUpdate = %v", err)
			}
			if !equalFiles(before, snapshotFiles(t, home)) {
				t.Fatal("a refused candidate changed files under home")
			}
		})
	}
	if u := checkOne(t, s); u.Stale {
		t.Fatalf("a new check is stale: %+v", u)
	}
}

// Staged files that are gone (a temp directory cleaned behind a session
// left open) expire the update like changed ones.
func TestRemovedStagingDirectoryExpiresTheUpdate(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	for name, find := range map[string]func(u UpdateView, open string) error{
		"review": func(u UpdateView, _ string) error {
			_, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
			return err
		},
		"mark": func(_ UpdateView, open string) error { return s.MarkReviewed(open) },
		"apply": func(u UpdateView, _ string) error {
			_, err := s.ApplyUpdate(context.Background(), u.ID, "", nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			u := checkOne(t, s)
			open, err := s.ReviewUpdate(u.ID, "acme/go-profiling", Skills)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(s.updates["acme"].staged.Dir); err != nil {
				t.Fatal(err)
			}
			if err := find(u, open.ID); !errors.Is(err, ErrStaleUpdate) && !errors.Is(err, ErrDigestChanged) {
				t.Fatalf("after the staging directory went: %v", err)
			}
			if !s.Updates()[0].Stale {
				t.Fatal("the update is not stale")
			}
		})
	}
}

// installBlockedByReviews asserts that exactly want needs review, that
// install refuses for it, and that the runtimes still hold runtimes.
func installBlockedByReviews(t *testing.T, s *Session, home string, runtimes map[string]string, want ...string) {
	t.Helper()
	if got := needsReview(s); !slices.Equal(got, want) {
		t.Fatalf("needs review %v, want %v", got, want)
	}
	if _, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); !IsUnapproved(err) {
		t.Fatalf("install with outstanding approvals = %v", err)
	}
	if !equalFiles(runtimes, runtimeFiles(t, home)) {
		t.Fatal("runtime files changed")
	}
}

// runtimeFiles reads every file under home outside the config directory
// and DotCrate's own state, which holds the snapshots an apply writes.
func runtimeFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	out := snapshotFiles(t, home)
	for p := range out {
		for _, dir := range []string{filepath.Join(home, "repo"), core.StateDir(home)} {
			if strings.HasPrefix(p, dir+string(filepath.Separator)) {
				delete(out, p)
			}
		}
	}
	return out
}

// Applying one source's update leaves another source's pin, tree and
// staged update, with its consent, as they were.
func TestApplyLeavesAnotherSourceAndItsUpdate(t *testing.T) {
	repo, home, src := updEnv(t)
	other := t.TempDir()
	write(t, filepath.Join(other, "skills/zeta/SKILL.md"), "---\nname: zeta\ndescription: z\n---\nv1\n")
	gitIn(t, other, "init", "-q", "-b", "main")
	commitAll(t, other)
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(other)}
	sources := filepath.Join(repo, "sources.yml")
	write(t, sources, read(t, sources)+"      - path: zoo\n        git:\n          url: "+u.String()+"\n          ref: main\n"+
		"        includePaths:\n          - skills/**/*\n")
	s := load(t, repo, home)
	if _, err := s.Run("update"); err != nil {
		t.Fatal(err)
	}
	vettest.Approve(repo)
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v2")
	write(t, filepath.Join(other, "skills/zeta/SKILL.md"), "---\nname: zeta\ndescription: z\n---\nv2\n")
	commitAll(t, other)

	views, err := s.CheckUpdates(context.Background(), nil, nil)
	if err != nil || len(views) != 2 || views[0].Source != "acme" || views[1].Source != "zoo" {
		t.Fatalf("updates %+v, %v", views, err)
	}
	markReviewed(t, s, views[1], "zoo/zeta")
	markReviewed(t, s, views[0], "acme/go-profiling")
	markReviewed(t, s, views[0], "acme/format-on-write")
	pin, tree := readPins(t, repo)["upstream/zoo"], snapshotFiles(t, filepath.Join(repo, "upstream/zoo"))
	if _, err := s.ApplyUpdate(context.Background(), views[0].ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := readPins(t, repo); got["upstream/zoo"] != pin || got["upstream/acme"] != views[0].ProposedPins[0].SHA {
		t.Fatalf("pins %v", got)
	}
	if !equalFiles(tree, snapshotFiles(t, filepath.Join(repo, "upstream/zoo"))) {
		t.Fatal("the apply changed another source's files")
	}
	rest := s.Updates()
	if len(rest) != 1 || rest[0].ID != views[1].ID || rest[0].Stale || len(rest[0].Blockers) != 0 {
		t.Fatalf("the other source's update: %+v", rest)
	}
	if _, err := s.ApplyUpdate(context.Background(), rest[0].ID, "", nil); err != nil {
		t.Fatal(err)
	}
}

// Bytes that differ from the reviewed ones when the pin lands get no
// approval: the apply fails, the component needs review and install
// refuses it. What landed as reviewed keeps its approval.
// matrix: block
func TestApplyNeverApprovesSubstitutedBytes(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if _, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	runtimes := runtimeFiles(t, home)
	fetchtest.After(t, fetchtest.Append, "upstream/acme/skills/go-profiling/SKILL.md")
	rep, err := s.ApplyUpdate(context.Background(), u.ID, "", nil)
	if err == nil || !strings.Contains(err.Error(), "differ from the reviewed ones") || !rep.Failed {
		t.Fatalf("apply of substituted bytes = %v %+v", err, rep)
	}
	if !strings.Contains(read(t, filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md")), "substituted") {
		t.Fatal("the fixture substituted nothing")
	}
	installBlockedByReviews(t, s, home, runtimes, "skills/acme/go-profiling")
}

// When the ledger takes the first approval and fails on the second, the
// session shows just the second as outstanding, the runtimes stay as
// they were, and a review of the landed files finishes the job.
func TestPartialLedgerWriteBlocksOnlyTheRest(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if _, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	runtimes := runtimeFiles(t, home)
	writes := 0
	appendLedger = func(repo string, e vet.Entry) error {
		if writes++; writes > 1 {
			return errors.New("disk full")
		}
		return vet.Append(repo, e)
	}
	t.Cleanup(func() { appendLedger = vet.Append })
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("apply = %v", err)
	}
	installBlockedByReviews(t, s, home, runtimes, "skills/acme/go-profiling")
	appendLedger = vet.Append
	views, err := s.Vet("")
	if err != nil || len(views) != 1 {
		t.Fatal(views, err)
	}
	if err := s.Approve(views[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunInstall(context.Background(), s.PlanDigest(), nil); err != nil {
		t.Fatal(err)
	}
}
