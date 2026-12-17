package ui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// running reports that Serve has not returned.
func (h *harness) running() bool {
	select {
	case err := <-h.served:
		h.served <- err
		return false
	case <-time.After(30 * time.Millisecond):
		return true
	}
}

// waitStopped waits for Serve to return after a stop signal.
func (h *harness) waitStopped() {
	h.t.Helper()
	if err := within(h.t, "the server to stop", h.served); err != nil {
		h.t.Errorf("Serve returned %v", err)
	}
	h.served <- nil
	h.stopped = true
}

func (h *harness) said(text string) bool { return strings.Contains(h.out.String(), text) }

// waitClosing waits until the server has read a stop signal and
// refuses new calls.
func (h *harness) waitClosing() {
	h.t.Helper()
	eventually(h.t, "the server refuses new calls", func() bool {
		h.srv.jobs.mu.Lock()
		defer h.srv.jobs.mu.Unlock()
		return h.srv.jobs.closing
	})
}

// With no job and nothing staged, Ctrl-C stops the server, and so does
// SIGTERM.
// matrix: proceed
func TestCtrlCOrTerminateStopsAnIdleServer(t *testing.T) {
	for _, sig := range []os.Signal{os.Interrupt, terminate} {
		h := start(t, newFake())
		h.signals <- sig
		h.waitStopped()
		if _, err := exchange(h.request(http.MethodGet, "/api/state", nil)); err == nil {
			t.Errorf("after %v the server still answers", sig)
		}
	}
}

// matrix: warn
func TestCtrlCWithStagedEditsWarnsFirst(t *testing.T) {
	f := newFake()
	h := start(t, f)
	// An edit stages something: the server learns it from Dirty() after
	// the call, and the signal handler never touches the session.
	f.DirtyNames = []string{"install.yml"}
	wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{Revision: 1, Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: true}))

	now := time.Now()
	h.srv.now = func() time.Time { return now }
	h.signals <- os.Interrupt
	eventually(t, "the warning is printed", func() bool { return h.said("staged edits are not saved") })
	if !h.running() {
		t.Fatal("the first Ctrl-C stopped a server with staged edits")
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Errorf("after the warning: status %d", a.status)
	}

	// A second Ctrl-C later than five seconds is a first one again.
	h.srv.now = func() time.Time { return now.Add(6 * time.Second) }
	h.signals <- os.Interrupt
	eventually(t, "the warning is printed again", func() bool {
		return strings.Count(h.out.String(), "staged edits are not saved") == 2
	})
	if !h.running() {
		t.Fatal("a Ctrl-C six seconds after the warning stopped the server")
	}
	// A second Ctrl-C within five seconds stops.
	h.srv.now = func() time.Time { return now.Add(9 * time.Second) }
	h.signals <- os.Interrupt
	h.waitStopped()
}

// SIGTERM does not ask twice, also with staged edits.
func TestTerminateStopsWithStagedEdits(t *testing.T) {
	f := newFake()
	f.DirtyNames = []string{"install.yml"}
	h := start(t, f)
	h.signals <- terminate
	h.waitStopped()
	if h.said("staged edits") {
		t.Error("SIGTERM printed the staged-edits warning")
	}
}

// matrix: proceed
func TestCtrlCCancelsARunningJobAndKeepsTheServer(t *testing.T) {
	f := newFake()
	entered := make(chan struct{}, 1)
	f.run = func(ctx context.Context) error {
		entered <- struct{}{}
		<-ctx.Done()
		return errors.New("vendir sync: signal: interrupt")
	}
	h := start(t, f)
	id := run(h, "update")
	within(t, "the update to start", entered)

	h.signals <- os.Interrupt
	fin := h.finished(id)
	if fin.Error == nil || fin.Error.Code != CodeCanceled {
		t.Errorf("the job finished with %+v, want canceled", fin.Error)
	}
	// The line is printed after the cancel, so the job can end first.
	eventually(t, "the terminal says that the job is cancelled", func() bool { return h.said("cancelling update") })
	if !h.running() {
		t.Fatal("Ctrl-C during a job stopped the server")
	}
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Errorf("after the cancelled job: status %d", a.status)
	}
}

// A job that cannot stop early runs to its end: Ctrl-C says so, the
// server keeps running, and the job's result stands.
func TestCtrlCDuringAJobThatCannotStop(t *testing.T) {
	for _, tc := range []struct {
		path, what, method string
		body               any
	}{
		{"/api/jobs/vet", "vet", "Vet", VetRequest{Revision: 1}},
		{"/api/jobs/run", "uninstall", "RunProgress", RunRequest{Revision: 1, Verb: "uninstall"}},
	} {
		t.Run(tc.what, func(t *testing.T) {
			f := newFake()
			held := newBarrier()
			f.on(tc.method, held.hook)
			h := start(t, f)
			defer held.release()
			id := h.startJob(tc.path, tc.body)
			held.waitEntered(t)

			h.signals <- os.Interrupt
			eventually(t, "the terminal says that the job runs on", func() bool {
				return h.said(tc.what + " cannot stop early and runs to its end")
			})
			h.signals <- os.Interrupt
			eventually(t, "a further Ctrl-C says so again", func() bool {
				return strings.Count(h.out.String(), "runs to its end") == 2
			})
			if !h.running() {
				t.Fatal("Ctrl-C during a job that cannot stop ended the server")
			}
			held.release()
			if fin := h.finished(id); fin.Error != nil {
				t.Errorf("the job finished with %+v, want success", fin.Error)
			}
		})
	}
}

// A further Ctrl-C while a cancelled job still stops does not exit.
func TestSecondCtrlCWhileACancelledJobStillRuns(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.run = func(ctx context.Context) error {
		<-ctx.Done()
		_ = held.hook() // the child takes its time to die
		return ctx.Err()
	}
	h := start(t, f)
	defer held.release()
	id := run(h, "update")
	h.signals <- os.Interrupt
	held.waitEntered(t)
	h.signals <- os.Interrupt
	eventually(t, "the terminal says that the job has not ended", func() bool {
		return h.said("update was told to stop and has not ended yet")
	})
	if !h.running() {
		t.Fatal("a second Ctrl-C during a cancelled job stopped the server")
	}
	held.release()
	if fin := h.finished(id); fin.Error == nil || fin.Error.Code != CodeCanceled {
		t.Errorf("the job finished with %+v, want canceled", fin.Error)
	}
}

// Ctrl-C while a job start runs its checks is a Ctrl-C during that job:
// dotcrate-ui keeps running, also with nothing staged, and the job is
// cancelled as it starts when it can stop early. One that cannot runs
// to its end.
// matrix: proceed
func TestCtrlCDuringAJobStartsChecks(t *testing.T) {
	for _, tc := range []struct {
		verb string
		want string // the finished error code, empty for success
	}{
		{"update", CodeCanceled},
		{"uninstall", ""},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			f := newFake()
			checks := newBarrier()
			f.run = func(ctx context.Context) error { return ctx.Err() }
			h := start(t, f)
			defer checks.release()
			// The checks of a run ask Dirty() under the session mutex.
			f.on("Dirty", checks.hook)

			starting := h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: tc.verb}))
			checks.waitEntered(t)
			h.signals <- os.Interrupt
			eventually(t, "the terminal says that a job is starting", func() bool { return h.said("a job is starting") })
			if !h.running() {
				t.Fatal("Ctrl-C during a job start's checks stopped the server")
			}
			checks.release()
			a := within(t, "the job start to answer", starting)
			if a.status != http.StatusAccepted {
				t.Fatalf("job start: status %d, body %q", a.status, a.body)
			}
			fin := h.finished(decode[JobStarted](t, a).JobID)
			switch {
			case tc.want == "" && fin.Error != nil:
				t.Errorf("the job finished with %+v, want success", fin.Error)
			case tc.want != "" && (fin.Error == nil || fin.Error.Code != tc.want):
				t.Errorf("the job finished with %+v, want %s", fin.Error, tc.want)
			}
			// a job that cannot stop early says so once it starts
			if runsOn := h.said(tc.verb + " cannot stop early and runs to its end"); runsOn != (tc.want == "") {
				t.Errorf("terminal says the job runs to its end: %v, want %v; output %q", runsOn, tc.want == "", h.out.String())
			}
			if !h.running() {
				t.Fatal("the server stopped after the job")
			}
		})
	}
}

// A second Ctrl-C during the same job start is a Ctrl-C with no job: with
// nothing staged it stops, so a job start that waits long cannot keep
// dotcrate-ui running. The stop still waits for the job start to end.
func TestSecondCtrlCDuringAJobStartStops(t *testing.T) {
	f := newFake()
	checks := newBarrier()
	h := start(t, f)
	defer checks.release()
	h.srv.drain = time.Millisecond
	f.on("Dirty", checks.hook)

	h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: "update"}))
	checks.waitEntered(t)
	h.signals <- os.Interrupt
	eventually(t, "the terminal says that a job is starting", func() bool { return h.said("a job is starting") })
	if !h.said("Ctrl-C again stops dotcrate-ui") {
		t.Errorf("the hint does not say a second Ctrl-C stops; output %q", h.out.String())
	}
	h.signals <- os.Interrupt
	h.waitClosing()
	checks.release()
	h.waitStopped()
}

// With staged edits, the second Ctrl-C during a job start warns about
// them, as a Ctrl-C with no job does, and a third one stops. The job
// start here waits for a short call that holds the session.
func TestSecondCtrlCDuringAJobStartWarnsAboutStagedEdits(t *testing.T) {
	f := newFake()
	f.written = "skills/hello/SKILL.md"
	h := start(t, f)
	f.DirtyNames = []string{"install.yml"}
	wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{Revision: 1, Runtime: "claude", Type: "skills", Installed: refOf("hi"), On: true}))
	held := newBarrier()
	f.on("Adopt", held.hook)
	defer held.release()
	h.srv.drain = time.Millisecond

	h.async(h.request(http.MethodPost, "/api/adopt", AdoptRequest{Revision: 2, Dest: refOf("/d")}))
	held.waitEntered(t)
	// a vet needs no saved config, so its start waits for the adopt
	h.async(h.request(http.MethodPost, "/api/jobs/vet", VetRequest{Revision: 2}))
	eventually(t, "the vet start is reserved", func() bool {
		h.srv.jobs.mu.Lock()
		defer h.srv.jobs.mu.Unlock()
		return h.srv.jobs.reserved
	})
	h.signals <- os.Interrupt
	eventually(t, "the terminal says that a job is starting", func() bool {
		return h.said("a job is starting") && h.said("Ctrl-C again warns about staged edits")
	})
	h.signals <- os.Interrupt
	eventually(t, "the staged-edits warning", func() bool { return h.said("staged edits are not saved") })
	if !h.running() {
		t.Fatal("the second Ctrl-C stopped a server with staged edits")
	}
	h.signals <- os.Interrupt
	h.waitClosing()
	held.release()
	h.waitStopped()
}

// A Ctrl-C during a job start whose checks then fail does not carry
// over to the next job start: a later run is not cancelled.
func TestCtrlCDuringJobStartChecksThatFail(t *testing.T) {
	f := newFake()
	checks := newBarrier()
	h := start(t, f)
	defer checks.release()
	f.on("Dirty", checks.hook)
	f.DirtyNames = []string{"install.yml"}

	starting := h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: "update"}))
	checks.waitEntered(t)
	h.signals <- os.Interrupt
	eventually(t, "the terminal says that a job is starting", func() bool { return h.said("a job is starting") })
	checks.release()
	if a := within(t, "the job start to answer", starting); a.status != http.StatusConflict {
		t.Fatalf("job start: status %d, want 409 unsaved; body %q", a.status, a.body)
	}
	// No job carries the earlier Ctrl-C: a later run is not cancelled.
	f.on("Dirty", nil)
	f.DirtyNames = nil
	if fin := h.finished(run(h, "update")); fin.Error != nil {
		t.Errorf("a later fetch finished with %+v, want success", fin.Error)
	}
}

// A stop waits for the call in flight: an adopt that has started is
// not cut off, its answer leaves, and calls that arrive meanwhile are
// refused as "closing".
func TestStopWaitsForAShortCallInFlight(t *testing.T) {
	f := newFake()
	f.written = "skills/hello/SKILL.md"
	held := newBarrier()
	f.on("Adopt", held.hook)
	h := start(t, f)
	defer held.release()

	adopt := h.async(h.request(http.MethodPost, "/api/adopt", AdoptRequest{Revision: 1, Dest: refOf("/d")}))
	held.waitEntered(t)
	h.signals <- terminate
	// Wait on the table, not with a request: a request sent before the
	// server reads the signal is admitted, and waits behind the adopt.
	h.waitClosing()
	e := wantError(t, h.get("/api/state"), http.StatusServiceUnavailable, CodeClosing)
	if e.Revision != 1 {
		t.Errorf("closing carries revision %d", e.Revision)
	}
	wantError(t, h.post("/api/jobs/run", RunRequest{Revision: 1, Verb: "install"}), http.StatusServiceUnavailable, CodeClosing)
	if !h.running() {
		t.Fatal("the server stopped while an adopt was in flight")
	}

	held.release()
	a := within(t, "the adopt", adopt)
	if got := wantOK[AdoptResponse](t, a); got.Written != "skills/hello/SKILL.md" {
		t.Errorf("the adopt answered %+v", got)
	}
	h.waitStopped()
}

// The stop waits for a call in flight as long as the call takes: the
// short wait for answers on their way out is not what holds it.
func TestStopHasNoTimeLimitForACallInFlight(t *testing.T) {
	f := newFake()
	held := newBarrier()
	ended := make(chan struct{})
	f.on("Save", func() error {
		_ = held.hook()
		close(ended)
		return nil
	})
	h := start(t, f)
	defer held.release()
	h.srv.drain = time.Millisecond

	h.async(h.request(http.MethodPost, "/api/save", RevisionRequest{Revision: 1}))
	held.waitEntered(t)
	h.signals <- terminate
	if !h.running() {
		t.Fatal("the server stopped while a save was in flight")
	}
	held.release()
	h.waitStopped()
	select {
	case <-ended:
	default:
		t.Error("the server stopped before the save ended")
	}
}

// A stop cancels a running job that can stop early and waits for it;
// a job that cannot stop early runs to its end first.
func TestStopWaitsForTheRunningJob(t *testing.T) {
	t.Run("a fetch is cancelled", func(t *testing.T) {
		f := newFake()
		entered := make(chan struct{}, 1)
		f.run = func(ctx context.Context) error {
			entered <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
		h := start(t, f)
		run(h, "update")
		within(t, "the update to start", entered)
		h.signals <- terminate
		h.waitStopped()
		if f.called("RunProgress") != 1 {
			t.Error("the fetch did not run")
		}
	})
	t.Run("an install runs to its end", func(t *testing.T) {
		f := newFake()
		held := newBarrier()
		ended := make(chan struct{})
		f.run = func(ctx context.Context) error {
			_ = held.hook()
			close(ended)
			return nil
		}
		h := start(t, f)
		defer held.release()
		run(h, "install")
		held.waitEntered(t)
		h.signals <- terminate
		if !h.running() {
			t.Fatal("the server stopped while an install ran")
		}
		held.release()
		h.waitStopped()
		select {
		case <-ended:
		default:
			t.Error("the server stopped before the install ended")
		}
	})
}

// A job start that waits for a short call when the stop comes is
// dropped: it answers "closing", and no job runs.
func TestStopDropsAReservedJobStart(t *testing.T) {
	f := newFake()
	held := newBarrier()
	f.on("Pending", held.hook)
	h := start(t, f)
	defer held.release()

	read := h.async(h.request(http.MethodGet, "/api/pending", nil))
	held.waitEntered(t)
	starting := h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: "install"}))
	eventually(t, "the job slot is reserved", func() bool {
		cur, _ := h.srv.jobs.current()
		return cur != nil
	})
	h.signals <- terminate
	wantError(t, within(t, "the reserved job start", starting), http.StatusServiceUnavailable, CodeClosing)
	if !h.running() {
		t.Fatal("the server stopped while a read was in flight")
	}
	held.release()
	if a := within(t, "the held read", read); a.status != http.StatusOK {
		t.Errorf("the held read: status %d", a.status)
	}
	h.waitStopped()
	if f.called("RunProgress") != 0 {
		t.Error("the job ran during the stop")
	}
}

// A stop that arrives while a job start still runs its checks waits
// for that job too: the start goes on, the job runs with a cancelled
// context, and an install among them runs to its end before the
// process may exit.
func TestStopWaitsForAJobStartInItsChecks(t *testing.T) {
	f := newFake()
	checks := newBarrier()
	ended := make(chan struct{})
	f.run = func(ctx context.Context) error {
		if ctx.Err() == nil {
			t.Error("the job of a stopping server runs with a live context")
		}
		close(ended)
		return nil
	}
	h := start(t, f)
	defer checks.release()
	// The wait for answers on their way out must not be what holds the
	// stop: the job start's own request is such an answer.
	h.srv.drain = time.Millisecond
	// The checks of a run ask Dirty() under the session mutex.
	f.on("Dirty", checks.hook)

	h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: "install"}))
	checks.waitEntered(t)
	h.signals <- terminate
	h.waitClosing()
	if !h.running() {
		t.Fatal("the server stopped while a job start ran its checks")
	}
	select {
	case <-ended:
		t.Fatal("the job ran before its checks ended")
	default:
	}
	checks.release()
	h.waitStopped()
	select {
	case <-ended:
	default:
		t.Error("the server stopped before the started install ended")
	}
}

// A stop that arrives while a job start's checks run, and the checks
// then fail, does not wait for a job that never comes: the dropped
// reservation wakes the stop.
func TestStopDuringJobStartChecksThatFail(t *testing.T) {
	f := newFake()
	checks := newBarrier()
	h := start(t, f)
	defer checks.release()
	// Edits are staged, so the checks refuse the run once they go on.
	f.DirtyNames = []string{"install.yml"}
	f.on("Dirty", checks.hook)

	starting := h.async(h.request(http.MethodPost, "/api/jobs/run", RunRequest{Revision: 1, Verb: "install"}))
	checks.waitEntered(t)
	h.signals <- terminate
	h.waitClosing()
	if !h.running() {
		t.Fatal("the server stopped while a job start ran its checks")
	}
	checks.release()
	h.waitStopped()
	wantError(t, within(t, "the job start", starting), http.StatusConflict, CodeUnsaved)
	if f.called("RunProgress") != 0 {
		t.Error("the refused job ran")
	}
}

// The answer of a call the stop waited for is whole when the stop
// closes the connection: it carries its length, so no part of it is
// left for net/http to send after the handler returned.
func TestAnswersCarryTheirLength(t *testing.T) {
	h := start(t, newFake())
	for what, a := range map[string]answer{
		"a read":   h.get("/api/state"),
		"an error": h.get("/api/file"),
		"a write":  h.post("/api/save", RevisionRequest{Revision: 1}),
	} {
		if got := a.header.Get("Content-Length"); got != strconv.Itoa(len(a.body)) {
			t.Errorf("%s: Content-Length %q, body of %d bytes", what, got, len(a.body))
		}
	}
}

// The answer has left when the route's handler returns, which is when
// the request is counted out and a stop may close the connection. The
// length alone sends nothing; the flush does. The stop tests lose an
// answer without the flush only on rare runs, so a recorder checks it.
func TestAnswersAreFlushedWhenTheHandlerReturns(t *testing.T) {
	h := start(t, newFake())
	routes := h.srv.handler()
	for what, c := range map[string]struct {
		req    *http.Request
		status int
	}{
		"a read":   {h.request(http.MethodGet, "/api/state", nil), http.StatusOK},
		"an error": {h.request(http.MethodGet, "/api/file", nil), http.StatusBadRequest},
		"a write":  {h.request(http.MethodPost, "/api/save", RevisionRequest{Revision: 1}), http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, c.req)
		if rec.Code != c.status {
			t.Errorf("%s: status %d, want %d; body %q", what, rec.Code, c.status, rec.Body)
		}
		if !rec.Flushed {
			t.Errorf("%s: the answer was not flushed when the handler returned", what)
		}
		if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(rec.Body.Len()) {
			t.Errorf("%s: Content-Length %q, body of %d bytes", what, got, rec.Body.Len())
		}
	}
}

// After every call returned, the stop waits for the answers still on
// their way out, up to the drain limit, before it closes the
// connections. The counter is raised by hand, so no timing luck decides
// whether an answer is in flight.
func TestStopWaitsForAnswersOnTheirWayOut(t *testing.T) {
	t.Run("until the answer has left", func(t *testing.T) {
		h := start(t, newFake())
		h.srv.answering.Add(1)
		h.signals <- terminate
		h.waitClosing()
		if !h.running() {
			t.Fatal("the server stopped while an answer was on its way out")
		}
		h.srv.answering.Add(-1)
		h.waitStopped()
	})
	t.Run("no longer than the drain limit", func(t *testing.T) {
		h := start(t, newFake())
		h.srv.drain = 50 * time.Millisecond
		h.srv.answering.Add(1)
		h.signals <- terminate
		h.waitStopped()
	})
}

// A stop can take the table lock between the end of the last short
// call and the moment the job start that waited for it wakes up. The
// stop then waits for the reservation, and only the job start's
// wake-up when it drops the reservation ends that wait: a closing
// table admits nothing else that could wake it.
func TestStopWokenByAJobStartThatDropsItsReservation(t *testing.T) {
	jt := newJobTable()
	if _, refused := jt.admit(); refused != nil {
		t.Fatal(refused)
	}
	reserved := make(chan *apiError, 1)
	go func() { reserved <- jt.reserve() }()
	eventually(t, "the job start waits for the short call", func() bool {
		jt.mu.Lock()
		defer jt.mu.Unlock()
		return jt.reserved
	})
	closed := make(chan struct{})
	go func() {
		// The short call ends inside the stop's lock, so the stop holds
		// the lock before the job start sees that no call is admitted.
		jt.close(func() { jt.admitted-- })
		close(closed)
	}()
	if e := within(t, "the job start", reserved); e == nil || e.code != CodeClosing {
		t.Errorf("reserve during a stop = %+v, want closing", e)
	}
	within(t, "the stop", closed)
}
