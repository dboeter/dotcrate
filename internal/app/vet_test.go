package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/vet"
)

// unvetted is the facade fixture with its ledger removed, so gamma
// (vendored, selected) waits for approval.
func unvetted(t *testing.T) (repo, home string) {
	t.Helper()
	repo, home = fixture(t)
	if err := os.Remove(vet.LedgerPath(repo)); err != nil {
		t.Fatal(err)
	}
	return repo, home
}

func TestVetShowsWholeComponentThenApproves(t *testing.T) {
	repo, home := unvetted(t)
	s := load(t, repo, home)
	views, err := s.Vet("")
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Key != "src-a/gamma" || views[0].Approved || views[0].Base != "" {
		t.Fatalf("views %+v; want gamma, unapproved, no base", views)
	}
	if len(views[0].Files) != 1 || views[0].Files[0].Path != "SKILL.md" || views[0].Digest == "" {
		t.Fatalf("files %+v; want the whole component as added", views[0].Files)
	}
	if err := s.Approve(views[0].ID); err != nil {
		t.Fatal(err)
	}
	ledger, _ := os.ReadFile(vet.LedgerPath(repo))
	// the entry records the pin dotcrate.lock holds for the source
	if !strings.HasPrefix(string(ledger), views[0].Digest+" src-a/gamma aaaa ") {
		t.Fatalf("ledger %q", ledger)
	}
	// an ID works once; a new view of an approved component appends nothing
	if err := s.Approve(views[0].ID); !errors.Is(err, ErrUnknownReview) {
		t.Fatalf("second Approve of one ID = %v", err)
	}
	if named, err := s.Vet("src-a/gamma"); err != nil || len(named) != 1 || s.Approve(named[0].ID) != nil {
		t.Fatalf("approving an approved component again: %+v, %v", named, err)
	}
	if again, _ := os.ReadFile(vet.LedgerPath(repo)); string(again) != string(ledger) {
		t.Fatalf("a second approval appended: %q", again)
	}
	if views, err := s.Vet(""); err != nil || len(views) != 0 {
		t.Fatalf("after approval Vet = %+v, %v", views, err)
	}
	if views, err := s.Vet("src-a/gamma"); err != nil || len(views) != 1 || !views[0].Approved {
		t.Fatalf("named Vet = %+v, %v; want gamma approved", views, err)
	}
	if rep, err := s.Run("install"); err != nil {
		t.Fatalf("install after approval: %v %+v", err, rep)
	}
}

func TestVetDiffsAgainstNewestApprovedSnapshot(t *testing.T) {
	repo, home := unvetted(t)
	snaps := core.SnapshotDir(home, repo)
	old := "---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# Gamma, old\n"
	newer := "---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# Gamma, unapproved\n"
	write(t, filepath.Join(snaps, "src-a", "20261101T000000.000000000_aaaa", "skills", "gamma", "SKILL.md"), old)
	write(t, filepath.Join(snaps, "src-a", "20261102T000000.000000000_bbbb", "skills", "gamma", "SKILL.md"), newer)
	if err := vet.Append(repo, vet.Entry{Digest: vet.DigestFiles(map[string][]byte{"SKILL.md": []byte(old)}), Key: "src-a/gamma", Pin: "-", Date: "2026-11-01"}); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	views, err := s.Vet("")
	if err != nil || len(views) != 1 {
		t.Fatalf("Vet = %+v, %v", views, err)
	}
	if views[0].Base != "20261101T000000.000000000_aaaa" {
		t.Fatalf("base %q; want the approved snapshot, not the newer unapproved one", views[0].Base)
	}
	diff := views[0].Files[0].Unified(0)
	if !strings.Contains(diff, "-# Gamma, old") || !strings.Contains(diff, "+# Gamma") {
		t.Fatalf("diff %s", diff)
	}
}

// matrix: block
func TestApproveRefusesWhenTheComponentChangedSinceShown(t *testing.T) {
	repo, home := unvetted(t)
	s := load(t, repo, home)
	views, err := s.Vet("")
	if err != nil || len(views) != 1 {
		t.Fatalf("Vet = %+v, %v", views, err)
	}
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "extra.md"), "slipped in\n")
	if err := s.Approve(views[0].ID); !errors.Is(err, ErrDigestChanged) {
		t.Fatalf("Approve = %v; want ErrDigestChanged", err)
	}
	if _, err := os.Stat(vet.LedgerPath(repo)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused approval wrote the ledger")
	}
}

func TestVetNamedRefusals(t *testing.T) {
	repo, home := unvetted(t)
	s := load(t, repo, home)
	if _, err := s.Vet("own/alpha"); err == nil || !strings.Contains(err.Error(), "not vendored") {
		t.Fatalf("Vet own/alpha = %v", err)
	}
	if _, err := s.Vet("src-a/nope"); err == nil || !strings.Contains(err.Error(), "no component") {
		t.Fatalf("Vet src-a/nope = %v", err)
	}
}

// A binary file cannot be shown as lines, so the view gives its size
// and SHA-256 on both sides instead, and the operator may approve it:
// hooks often ship binaries.
func TestVetShowsABinaryFileBySizeAndHash(t *testing.T) {
	repo, home := unvetted(t)
	bin := "\x7fELF\x00\x01\x02"
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "tool"), bin)
	s := load(t, repo, home)
	views, err := s.Vet("")
	if err != nil || len(views) != 1 || views[0].Refused != "" {
		t.Fatalf("Vet = %+v, %v; want gamma, not refused", views, err)
	}
	var f FileDiff
	for _, d := range views[0].Files {
		if d.Path == "tool" {
			f = d
		}
	}
	sum := sha256.Sum256([]byte(bin))
	if !f.Binary || f.NewSize != len(bin) || f.NewSHA256 != hex.EncodeToString(sum[:]) || f.OldSHA256 != "" {
		t.Fatalf("binary diff %+v", f)
	}
	if u := f.Unified(3); !strings.Contains(u, "7 bytes") || !strings.Contains(u, f.NewSHA256) {
		t.Fatalf("Unified %q lacks size and hash", u)
	}
	if err := s.Approve(views[0].ID); err != nil {
		t.Fatal(err)
	}
}

// Approve takes only an ID that Vet issued in this session: a caller
// cannot build a view and approve what nobody was shown.
// matrix: block
func TestApproveTakesOnlyAnIDVetIssued(t *testing.T) {
	repo, home := unvetted(t)
	s := load(t, repo, home)
	for _, id := range []string{"", "made-up"} {
		if err := s.Approve(id); !errors.Is(err, ErrUnknownReview) {
			t.Fatalf("Approve(%q) = %v; want ErrUnknownReview", id, err)
		}
	}
	views, err := s.Vet("")
	if err != nil || len(views) != 1 || views[0].ID == "" {
		t.Fatalf("Vet = %+v, %v; want an ID", views, err)
	}
	if other := load(t, repo, home); other.Approve(views[0].ID) == nil {
		t.Fatal("a second session accepted an ID it did not issue")
	}
	if _, err := os.Stat(vet.LedgerPath(repo)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused approval wrote the ledger")
	}
}

// An old snapshot may hold skills/ as a stored symlink, a regular file:
// the component's path under it is absent, not an error.
func TestVetSkipsASnapshotWhoseAncestorIsAFile(t *testing.T) {
	repo, home := unvetted(t)
	write(t, filepath.Join(core.SnapshotDir(home, repo), "src-a", "20261101T000000.000000000_aaaa", "skills"), "symlink:elsewhere")
	s := load(t, repo, home)
	views, err := s.Vet("")
	if err != nil || len(views) != 1 || views[0].Base != "" || len(views[0].Files) != 1 {
		t.Fatalf("Vet = %+v, %v; want gamma shown whole", views, err)
	}
}

// A file that was binary and is now text shows its text: only a binary
// side may be reduced to its size and hash.
func TestDiffShowsTheTextSideOfAFileThatWasBinary(t *testing.T) {
	f := diffFile("run", []byte("\x00bin"), []byte("#!/bin/sh\necho hi\n"), true, true)
	u := f.Unified(3)
	if f.Binary || f.OldSHA256 == "" || f.NewSHA256 != "" || !strings.Contains(u, "+echo hi") || !strings.Contains(u, "4 bytes") {
		t.Fatalf("diff %+v\n%s", f, u)
	}
	f = diffFile("run", []byte("#!/bin/sh\n"), []byte("\x00bin"), true, true)
	if u := f.Unified(3); f.Binary || f.NewSHA256 == "" || !strings.Contains(u, "-#!/bin/sh") {
		t.Fatalf("diff %+v\n%s", f, u)
	}
}

// A front end tells the gate's refusal from other errors with
// IsUnapproved, so it can offer the review.
func TestIsUnapprovedMatchesTheGateRefusalOnly(t *testing.T) {
	repo, home := unvetted(t)
	s := load(t, repo, home)
	_, err := s.Run("install")
	if err == nil || !IsUnapproved(err) {
		t.Fatalf("install = %v; want a gate refusal that IsUnapproved matches", err)
	}
	if IsUnapproved(ErrDigestChanged) || IsUnapproved(nil) || IsUnapproved(errors.New("install refused: x")) {
		t.Fatal("IsUnapproved matched an error that is not the gate's")
	}
}

func vettedFindings(s *Session) int {
	n := 0
	for _, f := range s.Findings() {
		if f.Gate == "vetted" {
			n++
		}
	}
	return n
}

// Approve recomputes, so the session's findings drop the vetted warning
// both when it appends the digest and when the ledger already holds it.
func TestApproveRecomputesFindings(t *testing.T) {
	for _, already := range []bool{false, true} {
		repo, home := unvetted(t)
		s := load(t, repo, home)
		views, err := s.Vet("")
		if err != nil || len(views) != 1 || vettedFindings(s) != 1 {
			t.Fatalf("before: Vet = %+v, %v; vetted findings %d", views, err, vettedFindings(s))
		}
		if already { // another dotcrate approved it meanwhile
			if err := vet.Append(repo, vet.Entry{Digest: views[0].Digest, Key: "src-a/gamma", Pin: "-", Date: "2026-11-17"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Approve(views[0].ID); err != nil {
			t.Fatal(err)
		}
		if n := vettedFindings(s); n != 0 {
			t.Errorf("already=%v: %d vetted findings after Approve; want 0", already, n)
		}
	}
}
