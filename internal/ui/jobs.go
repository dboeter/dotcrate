package ui

import (
	"context"
	"net/http"
	"sync"
)

// A job is one long facade call: a run, an add, a browse or a vet
// (docs/architecture/gui.md, One session). At most one exists at a time, and it owns the
// session mutex from its start to its end.
type job struct {
	id, kind, verb string
	cancellable    bool
	rereads        bool // the call re-reads the repository: a run or an add
	cancel         context.CancelFunc

	// The fields below are guarded by the job table's lock.
	events   []event
	subs     map[*subscriber]struct{}
	canceled bool // a cancel was recorded before the call returned
	done     bool
}

// describe names the job for the terminal: its verb, or else its kind.
func (j *job) describe() string {
	if j.verb != "" {
		return j.verb
	}
	return j.kind
}

func (j *job) info() JobInfo {
	return JobInfo{JobID: line(j.id), Kind: j.kind, Verb: line(j.verb), Cancellable: j.cancellable}
}

// event is one server-sent event of a job. IDs count from 1, and the
// job keeps every event, so a subscriber can ask for the ones it missed.
type event struct {
	id   int
	name string
	data []byte
}

// subscriber is one open event stream. A subscriber that does not read
// is dropped when its buffer is full: it reconnects and asks for what it
// missed, so a slow or closed tab never makes the job wait.
type subscriber struct {
	ch chan event
}

// jobTable decides who may use the session. Its lock is never held
// during a facade call, so the routes that read only the table (the
// current job, an event stream, a cancel) answer while a job runs.
type jobTable struct {
	mu       sync.Mutex
	cond     *sync.Cond // signalled when a short call, a reservation or a job ends
	closing  bool
	admitted int  // short calls that hold or wait for the session mutex
	reserved bool // a job start is checking, or waits for the admitted calls
	// interrupted records a Ctrl-C during the reservation: the job is
	// cancelled as it starts, when it can stop early.
	interrupted bool
	running     *job
	last        map[string]*job // the last finished job of each kind
	buffer      int             // events a subscriber may fall behind
}

func newJobTable() *jobTable {
	t := &jobTable{last: map[string]*job{}, buffer: 64}
	t.cond = sync.NewCond(&t.mu)
	return t
}

// refuse says why no call may start now, or nil. Callers hold the lock.
func (t *jobTable) refuse() *apiError {
	switch {
	case t.closing:
		return &apiError{status: http.StatusServiceUnavailable, code: CodeClosing, message: "dotcrate-ui is stopping"}
	case t.running != nil:
		return &apiError{status: http.StatusConflict, code: CodeBusy, message: "a job is running", jobID: t.running.id}
	case t.reserved:
		return &apiError{status: http.StatusConflict, code: CodeBusy, message: "a job is starting"}
	}
	return nil
}

// admit counts a short call in, or refuses it. The caller takes the
// session mutex next, and calls release after it gave the mutex back.
func (t *jobTable) admit() (release func(), refused *apiError) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.refuse(); e != nil {
		return nil, e
	}
	t.admitted++
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.admitted--
		t.cond.Broadcast()
	}, nil
}

// reserve claims the one job slot, then waits until no short call is
// admitted, so the session mutex is free when it returns. A short call
// that arrives meanwhile is refused and never waits behind the job. If
// the server began to stop during the wait, the reservation is dropped.
func (t *jobTable) reserve() *apiError {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.refuse(); e != nil {
		return e
	}
	t.reserved, t.interrupted = true, false
	for t.admitted > 0 && !t.closing {
		t.cond.Wait()
	}
	if t.closing {
		t.reserved, t.interrupted = false, false
		t.cond.Broadcast()
		return t.refuse()
	}
	return nil
}

// unreserve drops a reservation whose checks failed.
func (t *jobTable) unreserve() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reserved, t.interrupted = false, false
	t.cond.Broadcast()
}

// start turns the reservation into the running job j and publishes its
// first event. It reports a Ctrl-C during the reservation that j cannot
// act on, because j cannot stop early.
func (t *jobTable) start(j *job, started []byte) (runsOn bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reserved, t.running = false, j
	j.subs = map[*subscriber]struct{}{}
	t.publish(j, "started", started)
	interrupted := t.interrupted
	t.interrupted = false
	if interrupted && j.cancellable {
		j.canceled = true
		j.cancel()
	}
	return interrupted && !j.cancellable
}

// finish publishes j's last event, closes its streams, and frees the
// slot. The job's goroutine released the session mutex before, so a
// page that reloads on "finished" is not refused as busy.
func (t *jobTable) finish(j *job, finished []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.publish(j, "finished", finished)
	j.done = true
	for sub := range j.subs {
		close(sub.ch)
	}
	j.subs = nil
	t.running, t.last[j.kind] = nil, j
	t.cond.Broadcast()
}

// progress publishes a progress line of the running job j.
func (t *jobTable) progress(j *job, data []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.publish(j, "progress", data)
}

// publish records an event and hands it to every stream that has room.
// Callers hold the lock.
func (t *jobTable) publish(j *job, name string, data []byte) {
	ev := event{id: len(j.events) + 1, name: name, data: data}
	j.events = append(j.events, ev)
	for sub := range j.subs {
		select {
		case sub.ch <- ev:
		default:
			close(sub.ch)
			delete(j.subs, sub)
		}
	}
}

// forget drops the last finished job of kind: its events are gone, and
// GET /jobs/current no longer names it.
func (t *jobTable) forget(kind string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.last, kind)
}

// find returns the running job or a kept finished job by ID. Callers
// hold the lock.
func (t *jobTable) find(id string) *job {
	if t.running != nil && t.running.id == id {
		return t.running
	}
	for _, j := range t.last {
		if j.id == id {
			return j
		}
	}
	return nil
}

// subscribe returns the events of job id after event number after, and
// a subscriber for the ones still to come; sub is nil when the job is
// done, because the backlog then ends with "finished". Both come from
// one moment, so no event is missed or sent twice.
func (t *jobTable) subscribe(id string, after int) (backlog []event, sub *subscriber, j *job) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if j = t.find(id); j == nil {
		return nil, nil, nil
	}
	for _, ev := range j.events {
		if ev.id > after {
			backlog = append(backlog, ev)
		}
	}
	if !j.done {
		sub = &subscriber{ch: make(chan event, t.buffer)}
		j.subs[sub] = struct{}{}
	}
	return backlog, sub, j
}

// unsubscribe forgets a stream whose reader left.
func (t *jobTable) unsubscribe(j *job, sub *subscriber) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(j.subs, sub)
}

// The answers of interrupt.
const (
	noJob        = iota // no job runs
	jobCancelled        // the running job was told to stop now
	jobStopping         // the running job was told to stop before and still runs
	jobRunsOn           // the running job cannot stop early
	jobStarting         // a job start runs its checks; the job is cancelled as it starts if it can stop early
)

// interrupt cancels the running job, if one runs and can stop early and
// was not told yet. It returns what it did and the job's description.
// A job that is only reserved has no kind or context yet, so the
// interrupt waits on the table until the job starts. A second Ctrl-C
// during the same reservation answers noJob, so a job start that waits
// long cannot keep dotcrate-ui from stopping.
func (t *jobTable) interrupt() (int, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	j := t.running
	if j == nil {
		if t.reserved && !t.interrupted {
			t.interrupted = true
			return jobStarting, ""
		}
		return noJob, ""
	}
	what := j.describe()
	switch {
	case !j.cancellable:
		return jobRunsOn, what
	case j.canceled:
		return jobStopping, what
	}
	j.canceled = true
	j.cancel()
	return jobCancelled, what
}

// cancelJob is the cancel route: it tells the running job id to stop.
// A job that cannot stop early, and a job that is done, are left as
// they are. It reports whether the table knows the ID.
func (t *jobTable) cancelJob(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	j := t.find(id)
	if j == nil {
		return false
	}
	if j == t.running && j.cancellable && !j.canceled {
		j.canceled = true
		j.cancel()
	}
	return true
}

// wasCanceled reports whether a cancel was recorded for j.
func (t *jobTable) wasCanceled(j *job) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return j.canceled
}

// current describes the job that holds the session, and the last
// finished job of each kind.
func (t *jobTable) current() (*CurrentJob, map[string]string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	last := map[string]string{}
	for kind, j := range t.last {
		last[kind] = line(j.id)
	}
	switch {
	case t.running != nil:
		info := t.running.info()
		return &CurrentJob{State: "running", JobInfo: &info}, last
	case t.reserved:
		return &CurrentJob{State: "reserved"}, last
	}
	return nil, last
}

// close marks the server as stopping, so every new call is refused,
// ends every job's context through cancelAll, and waits until each
// admitted short call and the job (running or still reserved) has
// returned. So no save, adopt, restore or install stops halfway.
func (t *jobTable) close(cancelAll func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closing = true
	cancelAll()
	t.cond.Broadcast()
	for t.admitted > 0 || t.reserved || t.running != nil {
		t.cond.Wait()
	}
}
