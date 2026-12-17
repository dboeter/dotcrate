package history

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/manifest"
)

func rec(source string, o Outcome, note string) Record {
	return Record{Kind: Update, Outcome: o, Source: source, Note: note}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustLoad(t *testing.T, path string) Log {
	t.Helper()
	log, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

func TestMissingHistoryIsEmptyAndTheNextRecordCreatesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "h.jsonl")
	if log := mustLoad(t, path); len(log.Records) != 0 || log.Unreadable != 0 {
		t.Fatalf("missing history reads as %+v", log)
	}
	if err := Append(path, rec("acme", Applied, "why")); err != nil {
		t.Fatal(err)
	}
	log := mustLoad(t, path)
	if len(log.Records) != 1 || log.Records[0].Note != "why" || log.Records[0].ID == "" || log.Records[0].At.IsZero() {
		t.Fatalf("read back %+v", log)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600: reasons are private", fi.Mode().Perm())
	}
}

// A damaged line, one of a newer version and a write cut short each cost
// only themselves, and later writes keep them in the file.
func TestDamagedLinesAreSkippedCountedAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path, rec("acme", Applied, "first")); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	newer := `{"v":2,"id":"x","at":"2027-01-01T00:00:00Z","kind":"update","outcome":"applied","source":"acme"}`
	put(t, path, string(good)+"not json\n"+newer+"\n"+`{"v":1,"id":"torn","at":"20`)
	if err := Append(path, rec("acme", Applied, "second")); err != nil {
		t.Fatal(err)
	}
	log := mustLoad(t, path)
	if log.Unreadable != 3 || len(log.Records) != 2 || log.Records[1].Note != "second" {
		t.Fatalf("log %+v", log)
	}
	for range KeptChanges { // forces a rewrite
		if err := Append(path, rec("acme", Applied, "more")); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), newer) || mustLoad(t, path).Unreadable != 3 {
		t.Error("a rewrite dropped lines this build cannot read")
	}
}

func TestRetentionIsPerSourceAndFailuresCannotEvictChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path, rec("other", Applied, "kept"), rec("acme", Partial, "kept")); err != nil {
		t.Fatal(err)
	}
	for range KeptFailed + 5 {
		if err := Append(path, rec("acme", Failed, "")); err != nil {
			t.Fatal(err)
		}
	}
	count := func() map[string]int {
		out := map[string]int{}
		for _, r := range mustLoad(t, path).Records {
			out[r.Source+" "+string(r.Outcome)]++
		}
		return out
	}
	if c := count(); c["acme failed"] != KeptFailed || c["acme partial"] != 1 || c["other applied"] != 1 {
		t.Fatalf("after failures: %v", c)
	}
	for range KeptChanges {
		if err := Append(path, rec("acme", Applied, "")); err != nil {
			t.Fatal(err)
		}
	}
	if c := count(); c["acme applied"] != KeptChanges || c["acme partial"] != 0 || c["other applied"] != 1 || c["acme failed"] != KeptFailed {
		t.Fatalf("after changes: %v", c)
	}
}

func TestNotesAreBounded(t *testing.T) {
	if n, err := CleanNote("  why \n"); err != nil || n != "why" {
		t.Error(n, err)
	}
	for _, bad := range []string{strings.Repeat("x", NoteMax+1), "\xff"} {
		if _, err := CleanNote(bad); err == nil {
			t.Errorf("accepted %.10q", bad)
		}
	}
}

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// config is a config with two pinned sources, one skill each.
func config(t *testing.T) (repo string, pin func(acme, other string)) {
	t.Helper()
	repo = t.TempDir()
	put(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n"+
		"      - path: acme\n        git: {url: https://example.com/a, ref: main}\n      - path: other\n        git: {url: https://example.com/b, ref: v1}\n")
	pin = func(acme, other string) {
		put(t, manifest.LockPath(repo), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n"+
			"      - path: acme\n        git: {sha: "+acme+"}\n      - path: other\n        git: {sha: "+other+"}\n")
	}
	pin(shaA, shaA)
	put(t, filepath.Join(repo, "upstream/acme/skills/one/SKILL.md"), "v1")
	put(t, filepath.Join(repo, "upstream/acme/skills/one-more/SKILL.md"), "v1")
	put(t, filepath.Join(repo, "upstream/other/skills/two/SKILL.md"), "v1")
	return repo, pin
}

func finish(t *testing.T, r *Recorder, runErr error, want int) []Record {
	t.Helper()
	n, err := r.Finish(runErr)
	if err != nil || n != want {
		t.Fatalf("finish = %d %v, want %d", n, err, want)
	}
	return mustLoad(t, r.path).Records
}

// The record says what is on disk after the run, whatever the run said.
func TestRecorderWritesWhatTheRunReallyDid(t *testing.T) {
	boom := errors.New("boom")
	t.Run("applied", func(t *testing.T) {
		repo, pin := config(t)
		r := Start(repo, filepath.Join(t.TempDir(), "h"), Update, "newer go")
		pin(shaB, shaA)
		put(t, filepath.Join(repo, "upstream/acme/skills/one/SKILL.md"), "v2")
		put(t, filepath.Join(repo, "upstream/acme/skills/new/SKILL.md"), "v1")
		if err := os.RemoveAll(filepath.Join(repo, "upstream/acme/skills/one-more")); err != nil {
			t.Fatal(err)
		}
		got := finish(t, r, nil, 1)[0] // other did not change: no record
		if got.Source != "acme" || got.Outcome != Applied || got.From["acme"] != shaA || got.To["acme"] != shaB || got.Note != "newer go" || got.Ref != "main" {
			t.Errorf("record %+v", got)
		}
		want := []Component{{ID: "skills/acme/new", Change: "added"}, {ID: "skills/acme/one", Change: "changed"}, {ID: "skills/acme/one-more", Change: "removed"}}
		if len(got.Components) != 3 || got.Components[0] != want[0] || got.Components[1] != want[1] || got.Components[2] != want[2] {
			t.Errorf("components %+v", got.Components)
		}
	})
	t.Run("nothing changed", func(t *testing.T) {
		repo, _ := config(t)
		finish(t, Start(repo, filepath.Join(t.TempDir(), "h"), Update, "why"), nil, 0)
	})
	t.Run("failed before it changed anything", func(t *testing.T) {
		repo, _ := config(t)
		got := finish(t, Start(repo, filepath.Join(t.TempDir(), "h"), Update, "", "acme"), boom, 1)[0]
		if got.Outcome != Failed || got.To["acme"] != shaA || got.Error != "the fetch failed: see the output of the run" || len(got.Components) != 0 {
			t.Errorf("record %+v", got)
		}
	})
	t.Run("failed halfway through the files", func(t *testing.T) {
		repo, _ := config(t)
		r := Start(repo, filepath.Join(t.TempDir(), "h"), Update, "", "acme")
		put(t, filepath.Join(repo, "upstream/acme/skills/one/SKILL.md"), "half")
		got := finish(t, r, boom, 1)[0]
		if got.Outcome != Partial || got.From["acme"] != shaA || got.To["acme"] != shaA || len(got.Components) != 1 {
			t.Errorf("record %+v", got)
		}
	})
	t.Run("a source nobody declared", func(t *testing.T) {
		repo, _ := config(t)
		finish(t, Start(repo, filepath.Join(t.TempDir(), "h"), Update, "", "typo"), boom, 0)
	})
	t.Run("a config it cannot read", func(t *testing.T) {
		repo, _ := config(t)
		put(t, manifest.LockPath(repo), "[")
		if _, err := Start(repo, filepath.Join(t.TempDir(), "h"), Update, "").Finish(nil); err == nil {
			t.Error("no error for a state it never read")
		}
	})
}

// A postponement is keyed to the source and the proposed revision.
func TestPostponementHoldsForOneRevisionUntilTheSourceGetsThere(t *testing.T) {
	a, b, c := map[string]string{"acme": shaA}, map[string]string{"acme": shaB}, map[string]string{"acme": strings.Repeat("c", 40)}
	put := func(from, to map[string]string) Record {
		return Record{Kind: Postpone, Source: "acme", From: from, Proposed: to}
	}
	moved := func(from, to map[string]string) Record {
		return Record{Kind: Update, Outcome: Applied, Source: "acme", From: from, To: to}
	}
	log := Log{Records: []Record{put(a, b)}}
	if log.Postponed("acme", b) == nil || log.Postponed("acme", c) != nil || log.Postponed("other", b) != nil {
		t.Error("not keyed to the source and the revision")
	}
	if log.Waiting("acme", a) == nil || log.Waiting("acme", c) != nil {
		t.Error("waits only while the source is where it was put off")
	}
	log.Records = append(log.Records, moved(a, c))
	if log.Postponed("acme", b) == nil || log.Waiting("acme", c) != nil {
		t.Error("another revision landed: the decision stays, the source no longer waits")
	}
	log.Records = append(log.Records, moved(c, b))
	if log.Postponed("acme", b) != nil {
		t.Error("still postponed after it landed")
	}
	log.Records = append(log.Records, moved(b, a), put(a, b))
	if log.Waiting("acme", a) == nil {
		t.Error("cannot postpone a revision the source came back from")
	}
}

func TestPostponementsHaveTheirOwnRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path, rec("acme", Applied, "kept")); err != nil {
		t.Fatal(err)
	}
	for range KeptPostponed + 3 {
		if err := Append(path, Record{Kind: Postpone, Source: "acme", Proposed: map[string]string{"acme": shaB}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := mustLoad(t, path).Records; len(got) != KeptPostponed+1 || got[0].Note != "kept" {
		t.Errorf("%d records, first %+v", len(got), got[0])
	}
	if err := Append(path, Record{Kind: Postpone, Source: "acme"}); err == nil {
		t.Error("accepted a postponement of nothing")
	}
}

func TestRevisionsAreWhatTheSourceHad(t *testing.T) {
	shaC := strings.Repeat("c", 40)
	pin := func(sha string) map[string]string { return map[string]string{"acme": sha} }
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	log := Log{Records: []Record{
		{ID: "1", Kind: Update, Outcome: Applied, Source: "acme", At: day(1), From: pin(shaA), To: pin(shaB), Note: "up"},
		{ID: "2", Kind: Postpone, Source: "acme", At: day(2), From: pin(shaB), Proposed: pin(shaC)},
		{ID: "3", Kind: Update, Outcome: Failed, Source: "acme", At: day(3), From: pin(shaB), To: pin(shaB)},
		{ID: "4", Kind: Return, Outcome: Partial, Source: "acme", At: day(4), From: pin(shaB), To: pin(shaA), Note: "back"},
		{ID: "5", Kind: Update, Outcome: Applied, Source: "other", At: day(5), To: pin(shaC)},
	}}
	got := log.Revisions("acme")
	if len(got) != 2 || got[0].Pins["acme"] != shaA || got[1].Pins["acme"] != shaB {
		t.Fatalf("revisions %+v", got)
	}
	if !got[0].Since.Equal(day(4)) || !got[0].Until.IsZero() || got[0].Note != "back" || !got[1].Since.Equal(day(1)) || !got[1].Until.Equal(day(4)) {
		t.Errorf("revisions %+v", got)
	}
	for _, r := range got {
		if pins, had, ok := log.Find("acme", r.ID); !ok || !had || pins["acme"] != r.Pins["acme"] {
			t.Errorf("find %s = %v %v %v", r.ID, pins, had, ok)
		}
	}
	if pins, had, ok := log.Find("acme", "2.proposed"); !ok || had || pins["acme"] != shaC {
		t.Errorf("a postponed revision = %v %v %v", pins, had, ok)
	}
	if _, _, ok := log.Find("other", got[0].ID); ok {
		t.Error("found another source's revision")
	}
}

// A source that a git pull brought to the postponed revision leaves no
// record of its own; the next record shows where it was.
func TestPostponementEndsWhenAnyRecordShowsTheRevision(t *testing.T) {
	a, b, c := map[string]string{"acme": shaA}, map[string]string{"acme": shaB}, map[string]string{"acme": strings.Repeat("c", 40)}
	put := Record{Kind: Postpone, Source: "acme", From: a, Proposed: b}
	for name, later := range map[string]Record{
		"returned from it":       {Kind: Return, Outcome: Applied, Source: "acme", From: b, To: a},
		"a run failed there":     {Kind: Update, Outcome: Failed, Source: "acme", From: b, To: b},
		"postponed another from": {Kind: Postpone, Source: "acme", From: b, Proposed: c},
	} {
		log := Log{Records: []Record{put, later}}
		if log.Postponed("acme", b) != nil || log.Waiting("acme", a) != nil {
			t.Errorf("%s: still postponed", name)
		}
	}
}

func TestRetentionDoesNotReviveAFinishedPostponement(t *testing.T) {
	a, b, c := map[string]string{"acme": shaA}, map[string]string{"acme": shaB}, map[string]string{"acme": strings.Repeat("c", 40)}
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path,
		Record{Kind: Postpone, Source: "acme", From: a, Proposed: b},
		Record{Kind: Postpone, Source: "acme", From: a, Proposed: c, Note: "open"},
		Record{Kind: Update, Outcome: Applied, Source: "acme", From: a, To: b},
		Record{Kind: Return, Outcome: Applied, Source: "acme", From: b, To: a},
	); err != nil {
		t.Fatal(err)
	}
	for range KeptChanges + 1 {
		if err := Append(path, Record{Kind: Fetch, Outcome: Applied, Source: "acme", From: a, To: a}); err != nil {
			t.Fatal(err)
		}
	}
	log := mustLoad(t, path)
	if log.Postponed("acme", b) != nil {
		t.Error("the postponement came back once retention dropped the record that ended it")
	}
	if log.Postponed("acme", c) == nil {
		t.Error("an open postponement was dropped with it")
	}
}

// matrix: proceed
func TestBadHistoryFileIsRefusedAtOnce(t *testing.T) {
	oldFile, oldLine := maxFile, maxLine
	maxFile, maxLine = 2000, 500
	t.Cleanup(func() { maxFile, maxLine = oldFile, oldLine })

	dir := t.TempDir()
	if _, err := Load(dir); err == nil {
		t.Error("read a directory")
	}
	big := filepath.Join(dir, "big")
	put(t, big, strings.Repeat("x", maxFile+1))
	if _, err := Load(big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a file over the limit: %v", err)
	}
	if err := Append(big, rec("acme", Applied, "")); err == nil {
		t.Error("appended to a file over the limit")
	}

	long := filepath.Join(dir, "long")
	put(t, long, strings.Repeat("x", maxLine+1)+"\n")
	if log := mustLoad(t, long); log.Unreadable != 1 {
		t.Errorf("a line over the limit: %+v", log)
	}
	if err := Append(long, rec("acme", Applied, strings.Repeat("n", maxLine))); err == nil {
		t.Error("wrote a record it would not read")
	}

	// what Append writes always reads back, with the newest record in it
	path := filepath.Join(dir, "h")
	for i := range 30 {
		if err := Append(path, rec(fmt.Sprint("source-", i), Applied, strings.Repeat("n", 100))); err != nil {
			t.Fatal(err)
		}
	}
	log := mustLoad(t, path)
	if n := len(log.Records); n < 2 || log.Records[n-1].Source != "source-29" {
		t.Errorf("%d records, last %+v", n, log.Records)
	}
}

func TestRefChangeAtTheSamePinIsRecorded(t *testing.T) {
	repo, _ := config(t)
	r := Start(repo, filepath.Join(t.TempDir(), "h"), Update, "pin the release", "acme")
	path := filepath.Join(repo, "sources.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, strings.Replace(string(data), "ref: main", "ref: rel1", 1))
	got := finish(t, r, nil, 1)[0]
	if got.Outcome != Applied || got.RefFrom != "main" || got.Ref != "rel1" || got.Note != "pin the release" || got.From["acme"] != got.To["acme"] {
		t.Errorf("record %+v", got)
	}
}

// Each postponement here is the proof that the one before is over.
func TestRetentionKeepsAChainOfFinishedPostponementsFinished(t *testing.T) {
	at := func(c string) map[string]string { return map[string]string{"acme": strings.Repeat(c, 40)} }
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path,
		Record{Kind: Postpone, Source: "acme", From: at("a"), Proposed: at("b")},
		Record{Kind: Postpone, Source: "acme", From: at("b"), Proposed: at("c")},
		Record{Kind: Update, Outcome: Applied, Source: "acme", From: at("c"), To: at("d")},
	); err != nil {
		t.Fatal(err)
	}
	for range KeptChanges {
		if err := Append(path, Record{Kind: Fetch, Outcome: Applied, Source: "acme", From: at("d"), To: at("d")}); err != nil {
			t.Fatal(err)
		}
	}
	log := mustLoad(t, path)
	if log.Postponed("acme", at("b")) != nil || log.Postponed("acme", at("c")) != nil {
		t.Errorf("a finished postponement came back: %+v", log.Records[0])
	}
}

// Every command reads the file, so the worst one within the limits costs
// little, and one outside them costs less.
func TestHostileHistoryCostsLittle(t *testing.T) {
	dir := t.TempDir()
	small := `{"v":1,"id":"a","at":"2026-12-17T00:00:00Z","kind":"update","outcome":"applied","source":"s%d"}` + "\n"
	var records strings.Builder
	for i := range maxLines - 1 {
		fmt.Fprintf(&records, small, i)
	}
	nested := `{"v":1,"id":"a","at":"2026-12-17T00:00:00Z","kind":"update","outcome":"applied","source":"s","components":[` + strings.Repeat(`{},`, maxLine/3-60) + `{}]}` + "\n"
	for name, content := range map[string]string{
		"short lines":     strings.Repeat("x\n", maxFile/2),
		"one long line":   strings.Repeat("x", maxFile),
		"many records":    records.String(),
		"full components": strings.Repeat(strings.Replace(nested, strings.Repeat(`{},`, maxLine/3-60)+`{}`, strings.Repeat(`{"id":"a","change":"b"},`, maxLine/24-60)+`{"id":"a","change":"b"}`, 1), maxFile/maxLine),
		"many components": strings.Repeat(nested, maxFile/len(nested)),
	} {
		path := filepath.Join(dir, name)
		put(t, path, content)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		_, _ = Load(path)
		_ = Append(path, rec("acme", Applied, ""))
		runtime.ReadMemStats(&after)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 100 {
			t.Errorf("%s: allocated %d MB", name, mb)
		} else {
			t.Logf("%s: %d MB in %v", name, mb, time.Since(start))
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
}

func TestAppendStaysReadableAtTheLineLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h")
	put(t, path, strings.Repeat("\n", maxLines))
	if err := Append(path, rec("acme", Applied, "kept")); err != nil {
		t.Fatal(err)
	}
	if log := mustLoad(t, path); len(log.Records) != 1 {
		t.Errorf("log %+v", log)
	}
}

// An error that panics when it is read still leaves a record, and
// recording never ends the run.
func TestRecordingNeverCrashesARun(t *testing.T) {
	repo, _ := config(t)
	r := Start(repo, filepath.Join(t.TempDir(), "h"), Update, "", "acme")
	if got := finish(t, r, hostileError{}, 1)[0]; got.Error != "the fetch failed: see the output of the run" {
		t.Errorf("record %+v", got)
	}
	var broken *Recorder
	if _, err := broken.Finish(errors.New("the run's own error")); err == nil || strings.Contains(err.Error(), "nil pointer") {
		t.Errorf("a recorder that panics: %v", err)
	}
}

type hostileError struct{}

func (hostileError) Error() string { panic("S3CRET") }
func (hostileError) Unwrap() error { panic("S3CRET") }
