package ui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// terminate is a stop signal that is not Ctrl-C.
var terminate os.Signal = syscall.SIGTERM

// lockedBuffer collects what the server prints for the terminal.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// harness is a running server over a fake facade, and a client that
// went through the launch, so it holds the cookie and the key.
type harness struct {
	t       *testing.T
	srv     *Server
	f       *fake
	base    string
	host    string
	cookie  *http.Cookie
	key     string
	signals chan os.Signal
	out     *lockedBuffer
	served  chan error // gets Serve's result
	stopped bool
}

// start serves f on a loopback port and launches a client.
func start(t *testing.T, f Facade) *harness {
	t.Helper()
	return startWith(t, f, Options{})
}

func startWith(t *testing.T, f Facade, o Options) *harness {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, signals: make(chan os.Signal, 8), out: &lockedBuffer{}, served: make(chan error, 1)}
	h.f, _ = f.(*fake)
	o.Signals, o.Out = h.signals, h.out
	if h.srv, err = New(f, ln, o); err != nil {
		t.Fatal(err)
	}
	h.host = fmt.Sprintf("127.0.0.1:%d", h.srv.port)
	h.base = "http://" + h.host
	go func() { h.served <- h.srv.Serve() }()
	t.Cleanup(h.stop)
	// Serve makes the first launch token. A token made before that
	// would be replaced by it, so wait until it is printed.
	eventually(t, "the launch URL is printed", func() bool { return strings.Contains(h.out.String(), "/launch?t=") })
	h.cookie, h.key = h.launch()
	return h
}

// stop ends the server and waits for Serve to return.
func (h *harness) stop() {
	if h.stopped {
		return
	}
	h.stopped = true
	h.signals <- terminate
	select {
	case err := <-h.served:
		if err != nil {
			h.t.Errorf("Serve returned %v after a stop", err)
		}
	case <-time.After(10 * time.Second):
		h.t.Error("the server did not stop")
	}
}

// plain is a client that follows no redirect and keeps no cookie, so a
// test sees and sends exactly what it names.
var plain = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// launch opens a fresh launch URL and returns the cookie and the key.
func (h *harness) launch() (*http.Cookie, string) {
	h.t.Helper()
	launchURL, err := h.srv.newLaunchURL()
	if err != nil {
		h.t.Fatal(err)
	}
	resp, err := plain.Get(launchURL)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		h.t.Fatalf("launch: status %d", resp.StatusCode)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(loc.Fragment, "k=") {
		h.t.Fatalf("launch: Location %q has no key", resp.Header.Get("Location"))
	}
	if len(resp.Cookies()) != 1 {
		h.t.Fatalf("launch: %d cookies", len(resp.Cookies()))
	}
	return resp.Cookies()[0], strings.TrimPrefix(loc.Fragment, "k=")
}

// request builds a request as the page sends it: the cookie, the key,
// and for a POST the Origin and the JSON content type. edit changes it
// before it is sent.
func (h *harness) request(method, path string, body any, edit ...func(*http.Request)) *http.Request {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		data, ok := body.([]byte)
		if !ok {
			var err error
			if data, err = json.Marshal(body); err != nil {
				h.t.Fatal(err)
			}
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, h.base+path, rd)
	if err != nil {
		h.t.Fatal(err)
	}
	req.AddCookie(h.cookie)
	req.Header.Set(keyHeader, h.key)
	if method == http.MethodPost {
		req.Header.Set("Origin", h.base)
		req.Header.Set("Content-Type", "application/json")
	}
	for _, e := range edit {
		e(req)
	}
	return req
}

// answer is a response with its body read.
type answer struct {
	status int
	header http.Header
	body   []byte
}

func (h *harness) send(req *http.Request) answer {
	h.t.Helper()
	a, err := exchange(req)
	if err != nil {
		h.t.Fatal(err)
	}
	return a
}

func exchange(req *http.Request) (answer, error) {
	resp, err := plain.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return answer{}, err
	}
	return answer{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

func (h *harness) get(path string) answer { return h.send(h.request(http.MethodGet, path, nil)) }

func (h *harness) post(path string, body any) answer {
	return h.send(h.request(http.MethodPost, path, body))
}

// rev is the revision the page would show now.
func (h *harness) rev() int64 { return h.srv.revision.Load() }

// decode reads a JSON body into T and fails on a field T does not have.
func decode[T any](t *testing.T, a answer) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(a.body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %T from status %d %q: %v", v, a.status, a.body, err)
	}
	return v
}

// wantError checks an error answer's status and code and returns it.
func wantError(t *testing.T, a answer, status int, code string) ErrorResponse {
	t.Helper()
	if a.status != status {
		t.Fatalf("status = %d, want %d; body %q", a.status, status, a.body)
	}
	e := decode[ErrorResponse](t, a)
	if e.Code != code {
		t.Fatalf("code = %q, want %q; message %q", e.Code, code, e.Message)
	}
	return e
}

// wantOK checks a 200 answer and decodes it.
func wantOK[T any](t *testing.T, a answer) T {
	t.Helper()
	if a.status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %q", a.status, a.body)
	}
	return decode[T](t, a)
}

// startJob posts a job start and returns the job's ID.
func (h *harness) startJob(path string, body any) string {
	h.t.Helper()
	a := h.post(path, body)
	if a.status != http.StatusAccepted {
		h.t.Fatalf("job start %s: status %d, body %q", path, a.status, a.body)
	}
	return decode[JobStarted](h.t, a).JobID
}

// sse is one server-sent event.
type sse struct {
	id   int
	name string
	data string
}

// stream opens a job's event stream. after is the Last-Event-ID to
// send, or zero for none.
func (h *harness) stream(id string, after int) *http.Response {
	h.t.Helper()
	req := h.request(http.MethodGet, "/api/jobs/"+id+"/events", nil)
	if after > 0 {
		req.Header.Set("Last-Event-ID", strconv.Itoa(after))
	}
	resp, err := plain.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// readEvent reads the next event of a stream; ok is false at its end.
func readEvent(t *testing.T, rd *bufio.Reader) (ev sse, ok bool) {
	t.Helper()
	for {
		l, err := rd.ReadString('\n')
		if err != nil {
			return sse{}, false
		}
		l = strings.TrimRight(l, "\n")
		switch {
		case l == "":
			return ev, true
		case strings.HasPrefix(l, "id: "):
			ev.id, _ = strconv.Atoi(strings.TrimPrefix(l, "id: "))
		case strings.HasPrefix(l, "event: "):
			ev.name = strings.TrimPrefix(l, "event: ")
		case strings.HasPrefix(l, "data: "):
			ev.data = strings.TrimPrefix(l, "data: ")
		}
	}
}

// events reads a job's stream to its end.
func (h *harness) events(id string, after int) []sse {
	h.t.Helper()
	resp := h.stream(id, after)
	if resp.StatusCode != http.StatusOK {
		h.t.Fatalf("events of %s: status %d", id, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		h.t.Fatalf("events of %s: Content-Type %q", id, ct)
	}
	rd := bufio.NewReader(resp.Body)
	var out []sse
	for {
		ev, ok := readEvent(h.t, rd)
		if !ok {
			return out
		}
		out = append(out, ev)
	}
}

// finished waits for a job's end and returns its last event's payload.
func (h *harness) finished(id string) Finished {
	h.t.Helper()
	evs := h.events(id, 0)
	if len(evs) == 0 || evs[len(evs)-1].name != "finished" {
		h.t.Fatalf("events of %s do not end with finished: %+v", id, evs)
	}
	var fin Finished
	dec := json.NewDecoder(strings.NewReader(evs[len(evs)-1].data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fin); err != nil {
		h.t.Fatalf("finished payload %q: %v", evs[len(evs)-1].data, err)
	}
	return fin
}

// eventually polls until ok holds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// within waits for a result that must arrive.
func within[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// async sends a request on its own goroutine. A request that fails to
// travel gives an answer with status 0 and the error as its body.
func (h *harness) async(req *http.Request) <-chan answer {
	ch := make(chan answer, 1)
	go func() {
		a, err := exchange(req)
		if err != nil {
			a = answer{body: []byte(err.Error())}
		}
		ch <- a
	}()
	return ch
}
