package ui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

func run(h *harness, verb string) string {
	h.t.Helper()
	return h.startJob("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: verb})
}

// A job runs one verb, and the page follows it: 202 with the job's ID,
// "started", then "finished" with the report and the new revision.
func TestRunJobReportsStartedAndFinished(t *testing.T) {
	f := newFake()
	f.report = fullReport(false)
	h := start(t, f)
	id := run(h, "install")

	evs := h.events(id, 0)
	if len(evs) != 2 || evs[0].name != "started" || evs[1].name != "finished" || evs[0].id != 1 || evs[1].id != 2 {
		t.Fatalf("events = %+v, want started (1) and finished (2)", evs)
	}
	var started JobInfo
	if err := json.Unmarshal([]byte(evs[0].data), &started); err != nil {
		t.Fatal(err)
	}
	if want := (JobInfo{JobID: id, Kind: KindRun, Verb: "install", Cancellable: true}); started != want {
		t.Errorf("started = %+v, want %+v", started, want)
	}
	fin := h.finished(id)
	want := reportOf(fullReport(false))
	if fin.Kind != KindRun || fin.Error != nil || fin.Report == nil || !reflect.DeepEqual(*fin.Report, want) {
		t.Errorf("finished = %+v", fin)
	}
	// A run re-reads the repository, so the revision rose, and the page
	// that reloads on "finished" is not refused as busy.
	if fin.Revision != 2 || h.rev() != 2 {
		t.Errorf("finished at revision %d, server at %d; want 2", fin.Revision, h.rev())
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Errorf("GET /state after finished: status %d", a.status)
	}
	if got := f.argsOf("RunProgress"); !reflect.DeepEqual(got, []any{"install"}) {
		t.Errorf("RunProgress got %q", got)
	}
}

// An update with a source moves only that source's pin: the job calls
// UpdateSource, never RunProgress, and stays cancellable.
func TestRunJobUpdatesOneSource(t *testing.T) {
	f := newFake()
	h := start(t, f)
	id := h.startJob("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "update", Source: refOf("src-a")})
	fin := h.finished(id)
	if fin.Error != nil || fin.Report == nil || fin.Report.Verb != "update" {
		t.Fatalf("finished = %+v", fin)
	}
	if got := f.argsOf("UpdateSource"); !reflect.DeepEqual(got, []any{"src-a"}) || f.called("RunProgress") != 0 {
		t.Fatalf("UpdateSource got %q, RunProgress called %d times", got, f.called("RunProgress"))
	}
	var started JobInfo
	if err := json.Unmarshal([]byte(h.events(id, 0)[0].data), &started); err != nil {
		t.Fatal(err)
	}
	if want := (JobInfo{JobID: id, Kind: KindRun, Verb: "update", Cancellable: true}); started != want {
		t.Errorf("started = %+v, want %+v", started, want)
	}
}

// Each phase a run reports becomes a "progress" event between "started"
// and "finished", escaped as one line, and a reader that comes later
// replays them.
func TestRunPhasesArriveAsProgressEvents(t *testing.T) {
	f := newFake()
	f.phases = []string{"fetch", "check", hostile}
	h := start(t, f)
	id := h.startJob("/api/jobs/run", RunRequest{Revision: 1, Verb: "install"})
	h.finished(id)
	var names, lines []string
	for _, ev := range h.events(id, 0) {
		names = append(names, ev.name)
		if ev.name == "progress" {
			var p Progress
			if err := json.Unmarshal([]byte(ev.data), &p); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, p.Line)
		}
	}
	if want := []string{"started", "progress", "progress", "progress", "finished"}; !reflect.DeepEqual(names, want) {
		t.Errorf("events %q, want %q", names, want)
	}
	if want := []string{"fetch", "check", textfmt.EscapeLine(hostile)}; !reflect.DeepEqual(lines, want) {
		t.Errorf("progress lines %q, want %q", lines, want)
	}
	// after the second event, a reconnect gets the rest
	if evs := h.events(id, 2); len(evs) != 3 || evs[0].name != "progress" || evs[2].name != "finished" {
		t.Errorf("events after 2: %+v", evs)
	}
}

// Which jobs a cancel can stop early: update, install, a browse and an
// add. check, uninstall and vet run to their end.
func TestCancellableJobs(t *testing.T) {
	f := newFake()
	f.browsed = fullBrowse()
	h := start(t, f)
	cancellable := func(id string) bool {
		t.Helper()
		var info JobInfo
		if err := json.Unmarshal([]byte(h.events(id, 0)[0].data), &info); err != nil {
			t.Fatal(err)
		}
		return info.Cancellable
	}
	for verb, want := range map[string]bool{"update": true, "install": true, "check": false, "uninstall": false} {
		if got := cancellable(run(h, verb)); got != want {
			t.Errorf("run %s: cancellable = %v, want %v", verb, got, want)
		}
	}
	browse := h.startJob("/api/jobs/browse", BrowseRequest{Revision: h.rev(), URL: "https://example.com/a.git"})
	if !cancellable(browse) {
		t.Error("a browse is not cancellable")
	}
	fin := h.finished(browse)
	add := h.startJob("/api/jobs/add", AddRequest{Revision: h.rev(), Browse: fin.Browse.ID, Name: "a-2", Paths: []string{}})
	if !cancellable(add) {
		t.Error("an add is not cancellable")
	}
	h.finished(add)
	if cancellable(h.startJob("/api/jobs/vet", VetRequest{Revision: h.rev()})) {
		t.Error("a vet is cancellable, but Vet takes no context")
	}
}

// matrix: block
func TestCallsWhileAJobRunsAreRefusedAsBusy(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.on("RunProgress", held.hook)
	h := start(t, f)
	defer held.release()
	id := run(h, "install")
	held.waitEntered(t)

	// A short call and a second job start are refused at once, and name
	// the job, so the page can follow it.
	for what, a := range map[string]answer{
		"a read":         h.get("/api/state"),
		"an edit":        h.post("/api/edits/toggle", ToggleRequest{Revision: h.rev(), Runtime: "claude", Type: "skills", Installed: refOf("hi")}),
		"a save":         h.post("/api/save", RevisionRequest{Revision: h.rev()}),
		"a second start": h.post("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "check"}),
	} {
		e := decode[ErrorResponse](t, a)
		if a.status != http.StatusConflict || e.Code != CodeBusy || e.JobID != id {
			t.Errorf("%s: status %d, code %q, jobId %q; want 409 busy with %q", what, a.status, e.Code, e.JobID, id)
		}
	}
	if n := f.called("Toggle") + f.called("Save"); n != 0 {
		t.Errorf("%d calls reached the facade while the job held the session", n)
	}
	// The routes that read only the job table keep working.
	jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current"))
	if jobs.Current == nil || jobs.Current.State != "running" || jobs.Current.JobInfo == nil ||
		*jobs.Current.JobInfo != (JobInfo{JobID: id, Kind: KindRun, Verb: "install", Cancellable: true}) {
		t.Errorf("jobs/current = %+v", jobs.Current)
	}
	if a := h.post("/api/jobs/"+id+"/cancel", CancelRequest{}); a.status != http.StatusOK {
		t.Errorf("cancel while the job runs: status %d", a.status)
	}

	held.release()
	if fin := h.finished(id); fin.Error != nil {
		t.Errorf("finished with %+v", fin.Error)
	}
	jobs = wantOK[JobsResponse](t, h.get("/api/jobs/current"))
	if jobs.Current != nil || jobs.Last[KindRun] != id {
		t.Errorf("after the job: current %+v, last %v", jobs.Current, jobs.Last)
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Errorf("a read after the job: status %d", a.status)
	}
}

// A short call that is admitted just before a job start is not cut
// off: the job start waits for it. Calls that arrive while the start
// waits are refused, so none waits behind the job.
func TestJobStartWaitsForAnAdmittedShortCall(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.on("Pending", held.hook)
	h := start(t, f)
	defer held.release()

	read := h.async(h.request(http.MethodGet, "/api/pending", nil))
	held.waitEntered(t)
	starting := h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "check"}))
	eventually(t, "the job slot is reserved", func() bool {
		cur, _ := h.srv.jobs.current()
		return cur != nil && cur.State == "reserved"
	})

	// While the start waits: busy without a job ID, for a short call
	// and for a second job start.
	for what, a := range map[string]answer{
		"a read":         h.get("/api/state"),
		"a second start": h.post("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "check"}),
	} {
		e := decode[ErrorResponse](t, a)
		if a.status != http.StatusConflict || e.Code != CodeBusy || e.JobID != "" {
			t.Errorf("%s: status %d, code %q, jobId %q; want 409 busy without a job", what, a.status, e.Code, e.JobID)
		}
	}
	jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current"))
	if jobs.Current == nil || jobs.Current.State != "reserved" || jobs.Current.JobInfo != nil {
		t.Errorf("jobs/current = %+v, want reserved", jobs.Current)
	}
	if f.called("RunProgress") != 0 {
		t.Fatal("the job ran while a short call held the session")
	}

	held.release()
	if a := within(t, "the held read", read); a.status != http.StatusOK {
		t.Errorf("the held read: status %d, body %q", a.status, a.body)
	}
	a := within(t, "the job start", starting)
	if a.status != http.StatusAccepted {
		t.Fatalf("the job start: status %d, body %q", a.status, a.body)
	}
	h.finished(decode[JobStarted](t, a).JobID)
}

// A job start that waited behind a call which changed the session is
// stale when its turn comes: it must not run on a session the page did
// not show. Its reservation is dropped.
func TestJobStartBehindAChangeIsStale(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.on("Save", held.hook)
	h := start(t, f)
	defer held.release()

	save := h.async(h.request(http.MethodPost, "/api/save", RevisionRequest{Revision: 1}))
	held.waitEntered(t)
	starting := h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: "install"}))
	eventually(t, "the job slot is reserved", func() bool {
		cur, _ := h.srv.jobs.current()
		return cur != nil
	})
	held.release()
	if a := within(t, "the save", save); a.status != http.StatusOK {
		t.Errorf("the save: status %d", a.status)
	}
	wantError(t, within(t, "the job start", starting), http.StatusConflict, CodeStale)
	if f.called("RunProgress") != 0 {
		t.Error("the stale job ran")
	}
	if cur, _ := h.srv.jobs.current(); cur != nil {
		t.Errorf("the stale job start left the slot taken: %+v", cur)
	}
}

// Two job starts at once: one runs, the other is refused at once and
// never waits behind the first.
func TestTwoJobStartsAtOnce(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.on("RunProgress", held.hook)
	h := start(t, f)
	defer held.release()

	body := RunRequest{Revision: 1, Verb: "install"}
	a, b := h.async(h.request(http.MethodPost, "/api/jobs/run", body)), h.async(h.request(http.MethodPost, "/api/jobs/run", body))
	first, second := within(t, "one job start", a), within(t, "the other job start", b)
	if first.status != http.StatusAccepted {
		first, second = second, first
	}
	if first.status != http.StatusAccepted {
		t.Fatalf("neither start was accepted: %d %q, %d %q", first.status, first.body, second.status, second.body)
	}
	wantError(t, second, http.StatusConflict, CodeBusy)
	held.waitEntered(t)
	held.release()
	h.finished(decode[JobStarted](t, first).JobID)
	if n := f.called("RunProgress"); n != 1 {
		t.Errorf("RunProgress ran %d times, want 1", n)
	}
}

// A job needs the saved config: with staged edits it is refused before
// it starts, as the facade refuses, and no job exists afterwards.
func TestJobStartWithStagedEditsIsUnsaved(t *testing.T) {
	f := newFake()
	f.DirtyNames = []string{"install.yml"}
	f.browsed = fullBrowse()
	h := start(t, f)
	for path, body := range map[string]any{
		"/api/jobs/run":    RunRequest{Revision: 1, Verb: "install"},
		"/api/jobs/browse": BrowseRequest{Revision: 1, URL: "https://example.com/a.git"},
		"/api/jobs/add":    AddRequest{Revision: 1, Browse: "b", Name: "n", Paths: []string{}},
	} {
		wantError(t, h.post(path, body), http.StatusConflict, CodeUnsaved)
	}
	if n := f.called("RunProgress") + f.called("Browse") + f.called("Add"); n != 0 {
		t.Errorf("%d jobs ran with staged edits", n)
	}
	jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current"))
	if jobs.Current != nil || len(jobs.Last) != 0 {
		t.Errorf("a refused start left a job: %+v", jobs)
	}
	// A vet reads only what is saved, so staged edits do not stop it.
	h.finished(h.startJob("/api/jobs/vet", VetRequest{Revision: 1}))
}

// matrix: block
func TestPanicAnswersInternalAndFreesTheSession(t *testing.T) {
	f := newFake()
	h := start(t, f)

	// in a handler: 500 "internal", and the revision still rises,
	// because the call may have changed the session before it panicked
	f.on("Save", func() error { panic("boom in save") })
	e := wantError(t, h.post("/api/save", RevisionRequest{Revision: 1}), http.StatusInternalServerError, CodeInternal)
	if !strings.Contains(e.Message, "boom in save") || e.Revision != 2 {
		t.Errorf("panic in a handler: message %q, revision %d", e.Message, e.Revision)
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Fatalf("the call after a panic in a handler: status %d, body %q", a.status, a.body)
	}

	// in the event stream route: a job that is not done and has no map
	// of streams makes subscribe panic, as a fault in the table would
	h.srv.jobs.mu.Lock()
	h.srv.jobs.last["broken"] = &job{id: "broken", kind: "broken"}
	h.srv.jobs.mu.Unlock()
	wantError(t, h.get("/api/jobs/broken/events"), http.StatusInternalServerError, CodeInternal)
	h.srv.jobs.mu.Lock()
	delete(h.srv.jobs.last, "broken")
	h.srv.jobs.mu.Unlock()
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Fatalf("the call after a panic in the event stream: status %d, body %q", a.status, a.body)
	}

	// in a job start's checks: 500 "internal", and no reservation stays
	f.on("Dirty", func() error { panic("boom in checks") })
	wantError(t, h.post("/api/jobs/run", RunRequest{Revision: h.rev(), Verb: "install"}), http.StatusInternalServerError, CodeInternal)
	f.on("Dirty", nil)
	if jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current")); jobs.Current != nil {
		t.Fatalf("a panic in the checks left the slot taken: %+v", jobs.Current)
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Fatalf("the call after a panic in the checks: status %d, body %q", a.status, a.body)
	}

	// in a job: it finishes with "internal", and the session is free
	f.on("RunProgress", func() error { panic("boom in job") })
	before := h.rev()
	fin := h.finished(run(h, "install"))
	if fin.Error == nil || fin.Error.Code != CodeInternal || !strings.Contains(fin.Error.Message, "boom in job") {
		t.Errorf("panic in a job: finished with %+v", fin.Error)
	}
	if fin.Revision != before+1 {
		t.Errorf("panic in a job: revision %d, want %d", fin.Revision, before+1)
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Fatalf("the call after a panic in a job: status %d, body %q", a.status, a.body)
	}
	f.on("RunProgress", nil)
	if fin := h.finished(run(h, "install")); fin.Error != nil {
		t.Errorf("the job after a panic in a job: %+v", fin.Error)
	}
}

// A failed verb can still have changed files and found things: its
// "finished" carries the report and the error together.
func TestFailedRunCarriesReportAndError(t *testing.T) {
	f := newFake()
	f.report = fullReport(true)
	f.fails("RunProgress", fmt.Errorf("vendir sync: %w\n%s", errors.New("exit status 1"), "fatal: "+hostile))
	h := start(t, f)
	fin := h.finished(run(h, "install"))
	if fin.Error == nil || fin.Error.Code != CodeRefused {
		t.Fatalf("error = %+v, want refused", fin.Error)
	}
	if !strings.Contains(fin.Error.Message, "exit status 1") || fin.Error.Message != text(fin.Error.Message) ||
		!strings.Contains(fin.Error.Message, `\x1b`) {
		t.Errorf("error message %q: want the facade's error, escaped", fin.Error.Message)
	}
	if fin.Report == nil || !fin.Report.Failed || len(fin.Report.Changes) != 5 || len(fin.Report.Lines) != 1 {
		t.Errorf("report = %+v, want the failed report with its changes and lines", fin.Report)
	}
	if fin.Revision != 2 {
		t.Errorf("revision = %d, want 2: a failed run re-read the repository", fin.Revision)
	}
	// A sentinel keeps its code in a job too.
	f.fails("RunProgress", fmt.Errorf("repo: %w", app.ErrLocked))
	if fin := h.finished(run(h, "update")); fin.Error == nil || fin.Error.Code != CodeLocked {
		t.Errorf("a locked run: %+v", fin.Error)
	}
}

// Events are numbered and kept: a reader gets the ones after its
// Last-Event-ID, a reader that connects after the end gets them all,
// and a reader of a running job gets the live ones.
func TestEventsReplayAndFollow(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.on("RunProgress", held.hook)
	h := start(t, f)
	defer held.release()
	id := run(h, "install")
	held.waitEntered(t)

	// live: "started" comes at once, "finished" when the job ends
	resp := h.stream(id, 0)
	rd := bufio.NewReader(resp.Body)
	if ev, ok := readEvent(t, rd); !ok || ev.name != "started" || ev.id != 1 {
		t.Fatalf("first live event = %+v, %v", ev, ok)
	}
	// a second live reader that has "started" already gets nothing yet
	after := h.stream(id, 1)
	next := make(chan sse, 1)
	go func() {
		ev, _ := readEvent(t, bufio.NewReader(after.Body))
		next <- ev
	}()
	select {
	case ev := <-next:
		t.Fatalf("a reader after event 1 got %+v before the job ended", ev)
	case <-time.After(20 * time.Millisecond):
	}
	held.release()
	if ev, ok := readEvent(t, rd); !ok || ev.name != "finished" || ev.id != 2 {
		t.Fatalf("second live event = %+v, %v", ev, ok)
	}
	if _, ok := readEvent(t, rd); ok {
		t.Error("the stream stays open after finished")
	}
	if ev := within(t, "the reader after event 1", next); ev.name != "finished" || ev.id != 2 {
		t.Errorf("the reader after event 1 got %+v", ev)
	}

	// after the end: everything, or what comes after Last-Event-ID
	if evs := h.events(id, 0); len(evs) != 2 || evs[0].name != "started" || evs[1].name != "finished" {
		t.Errorf("a late reader got %+v", evs)
	}
	if evs := h.events(id, 1); len(evs) != 1 || evs[0].name != "finished" || evs[0].id != 2 {
		t.Errorf("a reader after event 1 got %+v", evs)
	}
	if evs := h.events(id, 2); len(evs) != 0 {
		t.Errorf("a reader that has everything got %+v", evs)
	}
}

// One finished job of each kind is kept; a job that a newer one of its
// kind replaced is gone, and its ID is unknown.
func TestOnlyTheLastJobOfAKindIsKept(t *testing.T) {
	f := newFake()
	h := start(t, f)
	first := run(h, "check")
	h.finished(first)
	vet := h.startJob("/api/jobs/vet", VetRequest{Revision: h.rev()})
	h.finished(vet)
	second := run(h, "check")
	h.finished(second)

	jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current"))
	if want := map[string]string{KindRun: second, KindVet: vet}; !reflect.DeepEqual(jobs.Last, want) {
		t.Errorf("last = %v, want %v: a vet does not lose the run's report", jobs.Last, want)
	}
	wantError(t, h.send(h.request(http.MethodGet, "/api/jobs/"+first+"/events", nil)), http.StatusNotFound, CodeUnknownID)
	wantError(t, h.post("/api/jobs/"+first+"/cancel", CancelRequest{}), http.StatusNotFound, CodeUnknownID)
	wantError(t, h.send(h.request(http.MethodGet, "/api/jobs/nope/events", nil)), http.StatusNotFound, CodeUnknownID)
	if evs := h.events(vet, 0); len(evs) != 2 {
		t.Errorf("the kept vet job has %d events", len(evs))
	}
	// a cancel of a job that is done changes nothing
	if a := h.post("/api/jobs/"+second+"/cancel", CancelRequest{}); a.status != http.StatusOK {
		t.Errorf("cancel of a finished job: status %d", a.status)
	}
}

// A reader that does not read is dropped when it is one buffer behind,
// so it never makes the job wait; it reconnects for what it missed.
func TestSlowSubscriberDoesNotBlockTheJob(t *testing.T) {
	table := newJobTable()
	table.buffer = 2
	j := &job{id: "j", kind: KindRun, cancel: func() {}}
	table.reserved = true
	table.start(j, []byte(`{}`))
	_, slow, _ := table.subscribe("j", 1)
	_, quick, _ := table.subscribe("j", 1)
	seen := make(chan event, 16)
	go func() {
		for ev := range quick.ch {
			seen <- ev
		}
		close(seen)
	}()

	// Five events, and nobody reads the slow stream. Publishing must
	// not wait for it; the quick reader takes each event as it comes.
	published := make(chan struct{})
	go func() {
		defer close(published)
		for i := 0; i < 5; i++ {
			table.mu.Lock()
			table.publish(j, "progress", []byte(`{}`))
			table.mu.Unlock()
			<-seen
		}
	}()
	within(t, "the job to publish past a reader that does not read", published)

	// The slow reader got what fit. Its stream is closed already, while
	// the job still runs: it does not hang until the job ends.
	var got []event
	for range 3 {
		select {
		case ev, ok := <-slow.ch:
			if ok {
				got = append(got, ev)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the slow reader's stream stays open while it is behind")
		}
	}
	if len(got) != 2 || got[0].id != 2 || got[1].id != 3 {
		t.Errorf("the slow reader got %+v, want events 2 and 3 and then the end", got)
	}
	table.mu.Lock()
	subs := len(j.subs)
	table.mu.Unlock()
	if subs != 1 {
		t.Errorf("the job has %d readers, want only the quick one", subs)
	}

	table.finish(j, []byte(`{}`))
	if ev, ok := within(t, "the quick reader's last event", seen), true; !ok || ev.name != "finished" || ev.id != 7 {
		t.Errorf("the quick reader's last event = %+v", ev)
	}
	// The slow reader reconnects after the last event it got and misses
	// nothing.
	backlog, sub, _ := table.subscribe("j", got[len(got)-1].id)
	if sub != nil || len(backlog) != 4 || backlog[0].id != 4 || backlog[3].name != "finished" {
		t.Errorf("the reconnect got %+v", backlog)
	}
}

// A cancel ends the job's context. The job that was told to stop
// failed because of that, whatever its error says.
func TestCancelStopsACancellableJob(t *testing.T) {
	f := newFake()
	entered := make(chan struct{}, 4)
	f.run = func(ctx context.Context) error {
		entered <- struct{}{}
		<-ctx.Done()
		return fmt.Errorf("vendir sync: %w", ctx.Err())
	}
	h := start(t, f)

	id := run(h, "update")
	within(t, "the fetch to start", entered)
	if a := h.post("/api/jobs/"+id+"/cancel", CancelRequest{}); a.status != http.StatusOK {
		t.Fatalf("cancel: status %d, body %q", a.status, a.body)
	}
	fin := h.finished(id)
	if fin.Error == nil || fin.Error.Code != CodeCanceled {
		t.Fatalf("finished with %+v, want canceled", fin.Error)
	}
	if fin.Report == nil || fin.Report.Verb != "update" {
		t.Errorf("a cancelled run lost its report: %+v", fin.Report)
	}

	// The child can die of the signal before the context error shows:
	// the error is then the child's, and the code is still "canceled".
	f.run = func(ctx context.Context) error {
		entered <- struct{}{}
		<-ctx.Done()
		return errors.New("vendir sync: signal: interrupt")
	}
	id = run(h, "update")
	within(t, "the lock to start", entered)
	h.post("/api/jobs/"+id+"/cancel", CancelRequest{})
	if fin := h.finished(id); fin.Error == nil || fin.Error.Code != CodeCanceled {
		t.Errorf("a job that failed after a cancel: %+v, want canceled", fin.Error)
	}

	// A cancelled job that still succeeds, succeeded.
	f.run = func(ctx context.Context) error {
		entered <- struct{}{}
		<-ctx.Done()
		return nil
	}
	id = run(h, "install")
	within(t, "the install to start", entered)
	h.post("/api/jobs/"+id+"/cancel", CancelRequest{})
	if fin := h.finished(id); fin.Error != nil {
		t.Errorf("a cancelled job that succeeded: %+v", fin.Error)
	}

	// A job that cannot stop early ignores the cancel: its context
	// stays, and a failure keeps its own code.
	held := newBarrier()
	f.run = func(ctx context.Context) error {
		_ = held.hook()
		if ctx.Err() != nil {
			return errors.New("the context of an uninstall was cancelled")
		}
		return errors.New("uninstall: disk full")
	}
	id = run(h, "uninstall")
	held.waitEntered(t)
	if a := h.post("/api/jobs/"+id+"/cancel", CancelRequest{}); a.status != http.StatusOK {
		t.Errorf("cancel of an uninstall: status %d", a.status)
	}
	held.release()
	if fin := h.finished(id); fin.Error == nil || fin.Error.Code != CodeRefused || !strings.Contains(fin.Error.Message, "disk full") {
		t.Errorf("an uninstall that failed after a cancel request: %+v, want its own refusal", fin.Error)
	}
}

// A child that Ctrl-C killed reports "signal: interrupt" and not a
// context error; that failure is a cancel too.
func TestChildKilledByInterruptIsACancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a child killed by SIGINT")
	}
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("no sleep command:", err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	werr := cmd.Wait()
	if !interruptedChild(fmt.Errorf("vendir sync: %w\n%s", werr, "output")) {
		t.Errorf("interruptedChild(%v) = false", werr)
	}
	if interruptedChild(errors.New("exit status 1")) || interruptedChild(exec.Command("false").Run()) {
		t.Error("an ordinary failure counts as interrupted")
	}

	f := newFake()
	f.fails("RunProgress", fmt.Errorf("vendir sync: %w", werr))
	h := start(t, f)
	if fin := h.finished(run(h, "update")); fin.Error == nil || fin.Error.Code != CodeCanceled {
		t.Errorf("a fetch whose child was interrupted: %+v, want canceled", fin.Error)
	}
}

// The browse result stays in the server: the page names it by ID, and
// the view the facade gets is the one the server kept (gui.md, One session). It expires
// when the session re-reads the repository and when the next browse
// starts.
func TestBrowseResultStaysInTheServer(t *testing.T) {
	f := newFake()
	f.browsed = fullBrowse()
	f.addLines = []app.AddLine{{Path: "skills/x", Source: "src-a", Extends: true}}
	h := start(t, f)
	browse := func() string {
		t.Helper()
		fin := h.finished(h.startJob("/api/jobs/browse", BrowseRequest{Revision: h.rev(), URL: "https://example.com/a.git", GitRef: "main"}))
		if fin.Error != nil || fin.Browse == nil {
			t.Fatalf("browse finished with %+v", fin)
		}
		if want := browseOf(fin.Browse.ID, fullBrowse()); !reflect.DeepEqual(*fin.Browse, want) {
			t.Fatalf("browse result = %+v", fin.Browse)
		}
		return fin.Browse.ID
	}
	plan := func(id string) answer {
		return h.post("/api/browse/"+id+"/plan", PlanAddRequest{Revision: h.rev(), Name: "a-2", Paths: []string{refOf("skills/x")}})
	}

	id := browse()
	if got := f.argsOf("Browse"); !reflect.DeepEqual(got, []any{"https://example.com/a.git", "main"}) {
		t.Errorf("Browse got %q", got)
	}
	if h.rev() != 1 {
		t.Errorf("revision = %d after a browse, want 1: a browse changes nothing", h.rev())
	}
	lines := wantOK[PlanAddResponse](t, plan(id))
	if !reflect.DeepEqual(lines.Lines, []AddLine{{Path: "skills/x", Source: "src-a", Extends: true}}) {
		t.Errorf("plan = %+v", lines.Lines)
	}
	if got := f.argsOf("PlanAdd"); !reflect.DeepEqual(got, []any{fullBrowse(), "a-2", []string{"skills/x"}}) {
		t.Errorf("PlanAdd got %+v, want the kept view", got)
	}
	wantError(t, plan("forged"), http.StatusNotFound, CodeUnknownID)

	// a newer browse replaces the kept result: an add that names the
	// older one, or a forged one, is refused and starts no job
	older, id := id, browse()
	for _, bad := range []string{older, "forged"} {
		a := h.post("/api/jobs/add", AddRequest{Revision: h.rev(), Browse: bad, Name: "a-2", Paths: []string{refOf("skills/x")}})
		wantError(t, a, http.StatusNotFound, CodeUnknownID)
	}
	if jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current")); jobs.Current != nil || jobs.Last[KindAdd] != "" {
		t.Errorf("an add with a wrong browse ID started a job: %+v", jobs)
	}
	if got := f.argsOf("Add"); got != nil {
		t.Errorf("an add with a wrong browse ID called Add with %+v", got)
	}

	// an add takes the kept view by ID
	add := h.startJob("/api/jobs/add", AddRequest{Revision: h.rev(), Browse: id, Name: "a-2", Paths: []string{refOf("skills/x")}})
	if fin := h.finished(add); fin.Error != nil || fin.Report == nil || fin.Kind != KindAdd {
		t.Fatalf("add finished with %+v", fin)
	}
	if got := f.argsOf("Add"); !reflect.DeepEqual(got, []any{fullBrowse(), "a-2", []string{"skills/x"}}) {
		t.Errorf("Add got %+v, want the kept view", got)
	}
	if h.rev() != 2 {
		t.Errorf("revision = %d after an add, want 2", h.rev())
	}
	// the add re-read the repository: the result is gone, and so is its
	// job, so a page that loads now does not replay it
	gone := func(id string) {
		t.Helper()
		wantError(t, plan(id), http.StatusNotFound, CodeUnknownID)
		if jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current")); jobs.Last[KindBrowse] != "" {
			t.Errorf("GET /jobs/current still names the browse job %q", jobs.Last[KindBrowse])
		}
	}
	gone(id)
	wantError(t, h.post("/api/jobs/add", AddRequest{Revision: h.rev(), Browse: id, Name: "a-2", Paths: []string{}}), http.StatusNotFound, CodeUnknownID)

	// so do a run, a save, a discard and a refresh
	for _, expire := range []func(){
		func() { h.finished(run(h, "check")) },
		func() { h.post("/api/save", RevisionRequest{Revision: h.rev()}) },
		func() { h.post("/api/discard", RevisionRequest{Revision: h.rev()}) },
		func() { h.post("/api/refresh", RevisionRequest{Revision: h.rev()}) },
	} {
		id := browse()
		if a := plan(id); a.status != http.StatusOK {
			t.Fatalf("plan on a fresh result: status %d, body %q", a.status, a.body)
		}
		expire()
		gone(id)
	}
	// and the next browse replaces it
	old := browse()
	next := browse()
	wantError(t, plan(old), http.StatusNotFound, CodeUnknownID)
	if a := plan(next); a.status != http.StatusOK {
		t.Errorf("plan on the newest result: status %d", a.status)
	}

	// a pick the facade refuses stops the add before a job exists
	f.fails("PlanAdd", fmt.Errorf("skills/x is in upstream/src-a: %w", app.ErrVendored))
	wantError(t, h.post("/api/jobs/add", AddRequest{Revision: h.rev(), Browse: next, Name: "a-2", Paths: []string{refOf("skills/x")}}), http.StatusConflict, CodeVendored)
	if jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current")); jobs.Current != nil || jobs.Last[KindAdd] != add {
		t.Errorf("a refused add left a job: %+v", jobs)
	}

	// a declared source is browsed by its ref
	f.fails("PlanAdd", nil)
	h.finished(h.startJob("/api/jobs/browse", BrowseRequest{Revision: h.rev(), Source: refOf("src\xff")}))
	if got := f.argsOf("BrowseSource"); !reflect.DeepEqual(got, []any{"src\xff"}) {
		t.Errorf("BrowseSource got %q", got)
	}
	// a failed browse carries only its error, and the result before it
	// is gone too: it expired when that browse started
	kept := browse()
	f.fails("Browse", errors.New("git: repository not found"))
	fin := h.finished(h.startJob("/api/jobs/browse", BrowseRequest{Revision: h.rev(), URL: "https://example.com/none.git"}))
	if fin.Error == nil || fin.Error.Code != CodeRefused || fin.Browse != nil {
		t.Errorf("a failed browse finished with %+v", fin)
	}
	wantError(t, plan(kept), http.StatusNotFound, CodeUnknownID)
}

// A vet job returns the reviews with their IDs; with a key it reviews
// that component.
func TestVetJobReturnsTheReviews(t *testing.T) {
	f := newFake()
	f.reviews = []app.VetView{fullReview()}
	h := start(t, f)
	fin := h.finished(h.startJob("/api/jobs/vet", VetRequest{Revision: 1, Key: refOf("src-a/x")}))
	if fin.Error != nil || fin.Vet == nil || !reflect.DeepEqual(*fin.Vet, vetResult(f.reviews)) {
		t.Errorf("vet finished with %+v", fin)
	}
	if got := f.argsOf("Vet"); !reflect.DeepEqual(got, []any{"src-a/x"}) {
		t.Errorf("Vet got %q", got)
	}
	if h.rev() != 1 {
		t.Errorf("revision = %d after a vet, want 1", h.rev())
	}
	// without a key: every pending component; none is an empty list
	f.reviews = nil
	fin = h.finished(h.startJob("/api/jobs/vet", VetRequest{Revision: 1}))
	if got := f.argsOf("Vet"); !reflect.DeepEqual(got, []any{""}) {
		t.Errorf("Vet got %q", got)
	}
	if fin.Vet == nil || fin.Vet.Reviews == nil || len(fin.Vet.Reviews) != 0 {
		t.Errorf("a vet with nothing pending finished with %+v", fin.Vet)
	}
	f.fails("Vet", errors.New("dotcrate.vetted: malformed line 3"))
	if fin := h.finished(h.startJob("/api/jobs/vet", VetRequest{Revision: 1})); fin.Error == nil || fin.Vet != nil {
		t.Errorf("a failed vet finished with %+v", fin)
	}
}

// matrix: proceed
func TestJobOutlivesItsReaderAndAReloadFindsIt(t *testing.T) {
	f := newFake()
	f.report = fullReport(false)
	held := newBarrier()
	f.on("RunProgress", held.hook)
	h := start(t, f)
	defer held.release()
	id := run(h, "install")
	held.waitEntered(t)

	// The page follows the job, then the browser closes.
	resp := h.stream(id, 0)
	if ev, ok := readEvent(t, bufio.NewReader(resp.Body)); !ok || ev.name != "started" {
		t.Fatalf("first event = %+v, %v", ev, ok)
	}
	_ = resp.Body.Close()
	eventually(t, "the server forgets the closed stream", func() bool {
		h.srv.jobs.mu.Lock()
		defer h.srv.jobs.mu.Unlock()
		return len(h.srv.jobs.running.subs) == 0
	})

	// The job runs on. A reloaded page finds it through jobs/current.
	jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current"))
	if jobs.Current == nil || jobs.Current.JobInfo == nil || jobs.Current.JobID != id {
		t.Fatalf("jobs/current = %+v, want the running job %s", jobs.Current, id)
	}
	held.release()
	// It replays the job's events from the start and gets the report.
	fin := h.finished(id)
	if fin.Error != nil || fin.Report == nil || len(fin.Report.Changes) != 5 {
		t.Errorf("the reloaded page got %+v", fin)
	}
	// A page that loads after the end finds the report as the last run.
	if jobs := wantOK[JobsResponse](t, h.get("/api/jobs/current")); jobs.Current != nil || jobs.Last[KindRun] != id {
		t.Errorf("after the job: %+v", jobs)
	}
}

// A reservation that the stop drops takes its Ctrl-C with it, so no
// later reader of the table sees an interrupt for a job start that
// never came.
func TestDroppedReservationClearsItsInterrupt(t *testing.T) {
	table := newJobTable()
	release, refused := table.admit()
	if refused != nil {
		t.Fatalf("admit: %v", refused)
	}
	reserved := make(chan *apiError, 1)
	go func() { reserved <- table.reserve() }()
	eventually(t, "the job slot is reserved", func() bool {
		table.mu.Lock()
		defer table.mu.Unlock()
		return table.reserved
	})
	if got, _ := table.interrupt(); got != jobStarting {
		t.Fatalf("interrupt during the reservation = %d, want jobStarting", got)
	}
	closed := make(chan struct{})
	go func() { table.close(func() {}); close(closed) }()
	select {
	case e := <-reserved:
		if e == nil || e.code != CodeClosing {
			t.Fatalf("reserve during a stop = %+v, want closing", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reserve did not return when the stop came")
	}
	table.mu.Lock()
	interrupted := table.interrupted
	table.mu.Unlock()
	if interrupted {
		t.Error("the dropped reservation left its interrupt set")
	}
	release()
	within(t, "the stop", closed)
}

// noPlan is a session in which an edit leaves a config without a plan.
type noPlan struct{ *fake }

func (noPlan) Toggle(string, app.ComponentType, string, bool) (app.Outcome, error) {
	return app.Outcome{PlanErr: "one\ntwo"}, nil
}

// The refusal of such an edit is the plan's error, on one line as in the state.
func TestARefusedEditShowsThePlanErrorOnOneLine(t *testing.T) {
	h := start(t, noPlan{newFake()})
	a := h.post("/api/edits/toggle", ToggleRequest{Revision: 1, Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: true})
	if got := wantError(t, a, http.StatusUnprocessableEntity, CodeRefused).Message; got != `one\ntwo` {
		t.Errorf("got %q", got)
	}
}

// An error can take several lines, but a path that the system names in it
// takes one, in the answer to a call and in the end of a job.
func TestAPathInAnErrorStaysOnOneLine(t *testing.T) {
	err := fmt.Errorf("planner claude: %w", &fs.PathError{Op: "open", Path: "/c/a\nremoved 3 files", Err: errors.New("denied")})
	want := `planner claude: open /c/a\nremoved 3 files: denied`
	if got := asAPIError(err).message; got != want {
		t.Errorf("answer: %q", got)
	}
	f := newFake()
	f.fails("RunProgress", err)
	h := start(t, f)
	if fin := h.finished(run(h, "install")); fin.Error == nil || fin.Error.Message != want {
		t.Errorf("job: %+v", fin.Error)
	}
}
