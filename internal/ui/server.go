package ui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
)

// Options are what the caller knows and the server cannot see.
type Options struct {
	// Approval is set only when dotcrate-ui runs on a terminal, as for dotcrate
	// vet (ADR 0012). Without it the server never approves.
	Approval bool
	// Signals delivers the stop signals: os.Interrupt (Ctrl-C) and any
	// other signal, which stops the server at once. Tests inject them.
	Signals <-chan os.Signal
	// Out gets the lines for the terminal: the launch URL, a used
	// token, a warning. Nil discards them.
	Out io.Writer
	// Input is the terminal's input: each line read prints a new launch
	// URL. Nil reads nothing.
	Input io.Reader
	// Open opens the first launch URL in a browser. Nil opens nothing.
	Open func(url string) error
}

// Server serves the API over one facade session (docs/architecture/gui.md).
type Server struct {
	f    Facade
	opts Options
	ln   net.Listener
	port int
	now  func() time.Time
	// drain is drainLimit; a test shortens it.
	drain time.Duration

	// mu is the session mutex: every facade call runs under it. A short
	// call holds it for the call; a job holds it from its start to its
	// end. browse is guarded by it too.
	mu     sync.Mutex
	browse *browseResult

	// revision rises after every facade call that can change the
	// session. It is atomic so that the routes that never take mu can
	// read it.
	revision atomic.Int64
	// dirty mirrors Dirty() for the signal handler, which must not
	// touch the session.
	dirty atomic.Bool

	// answering counts the requests whose answer is not written yet, so
	// a stop can let the answer of a finished call leave.
	answering atomic.Int64

	jobs *jobTable
	// ctx ends when the server stops; every job's context derives from
	// it.
	ctx  context.Context
	stop context.CancelFunc

	sec security

	outMu sync.Mutex
}

// browseResult is the one browse result the server keeps (gui.md, One session). The page
// names it by ID and never sends a view back.
type browseResult struct {
	id   string
	view app.BrowseView
}

// New makes a server for f that will serve on ln, which must listen on
// a loopback address.
func New(f Facade, ln net.Listener, o Options) (*Server, error) {
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() {
		return nil, fmt.Errorf("dotcrate-ui serves only on a loopback address, not on %s", ln.Addr())
	}
	s := &Server{f: f, opts: o, ln: ln, port: addr.Port, now: time.Now, drain: drainLimit, jobs: newJobTable()}
	s.ctx, s.stop = context.WithCancel(context.Background())
	var err error
	if s.sec.cookie, err = secret(); err != nil {
		return nil, err
	}
	if s.sec.key, err = secret(); err != nil {
		return nil, err
	}
	s.revision.Store(1)
	s.dirty.Store(len(f.Dirty()) > 0)
	return s, nil
}

// secret is 32 random bytes in a form that is safe in a URL, a cookie
// and a header.
func secret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// newID names a job or a browse result.
func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// say prints one line for the person at the terminal.
func (s *Server) say(format string, args ...any) {
	if s.opts.Out == nil {
		return
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, _ = fmt.Fprintf(s.opts.Out, "dotcrate-ui: "+format+"\n", args...)
}

// Serve prints the launch URL and serves until a stop signal arrives
// (see wait). Before it returns it refuses new calls and waits for every
// call in flight and for the running job.
func (s *Server) Serve() error {
	hs := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- hs.Serve(s.ln) }()

	url, err := s.newLaunchURL()
	if err != nil {
		_ = hs.Close()
		return err
	}
	s.say("open %s", url)
	s.say("the URL works once, for 60 seconds; press Enter for a new one, Ctrl-C to stop")
	if s.opts.Open != nil {
		if err := s.opts.Open(url); err != nil {
			s.say("could not open a browser: %v", err)
		}
	}
	if s.opts.Input != nil {
		go s.readEnter(s.opts.Input)
	}

	err = s.wait(served)
	s.jobs.close(s.stop)
	// No call runs any more: remove the staged updates' files.
	s.mu.Lock()
	s.f.Close()
	s.mu.Unlock()
	// Every call and the job have returned; only answers on their way
	// out are left. Give them a moment to leave, then Close. Not
	// Shutdown: it waits for open event streams, and for up to five
	// seconds for a connection a browser opened ahead and never used.
	for deadline := time.Now().Add(s.drain); s.answering.Load() > 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	_ = hs.Close()
	return err
}

// drainLimit is how long a stop waits for answers on their way out. A
// call in flight has no such limit: the stop waits for it to return.
const drainLimit = 2 * time.Second

// readEnter prints a new launch URL for each line of input. It stops
// quietly at end of input or on a read error; the server keeps running.
func (s *Server) readEnter(in io.Reader) {
	buf := make([]byte, 256)
	for {
		n, err := in.Read(buf)
		if bytes.IndexByte(buf[:n], '\n') >= 0 {
			if url, uerr := s.newLaunchURL(); uerr == nil {
				s.say("open %s", url)
			}
		}
		if err != nil {
			return
		}
	}
}

// handler is every route behind the security checks.
func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /launch", s.handleLaunch)
	mux.HandleFunc("GET /{$}", s.handlePage)
	mux.Handle("GET /assets/", handleAssets())

	route := func(pattern string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			s.answering.Add(1)
			defer s.answering.Add(-1)
			defer s.recoverPanic(w)
			body, err := h(r)
			if err != nil {
				s.writeError(w, asAPIError(err))
				return
			}
			status := http.StatusOK
			if _, ok := body.(JobStarted); ok {
				status = http.StatusAccepted
			}
			s.writeJSON(w, status, body)
		})
	}
	route("GET /api/state", s.getState)
	route("POST /api/edits/toggle", s.postToggle)
	route("POST /api/edits/exclude", s.postExclude)
	route("POST /api/edits/list", s.postList)
	route("POST /api/edits/preset", s.postPreset)
	route("POST /api/edits/preset-toggle", s.postPresetToggle)
	route("POST /api/edits/override", s.postOverride)
	route("POST /api/edits/ref", s.postRef)
	route("POST /api/tags", s.postTags)
	route("GET /api/pending", s.getPending)
	route("POST /api/save", s.postSave)
	route("POST /api/discard", s.postDiscard)
	route("POST /api/refresh", s.postRefresh)
	route("GET /api/file", s.getFile)
	route("GET /api/search", s.getSearch)
	route("GET /api/diff", s.getDiff)
	route("GET /api/backups", s.getBackups)
	route("GET /api/backup-diff", s.getBackupDiff)
	route("GET /api/upstream-diff", s.getUpstreamDiff)
	route("POST /api/adopt", s.postAdopt)
	route("POST /api/restore", s.postRestore)
	route("POST /api/jobs/run", s.postRun)
	route("POST /api/jobs/browse", s.postBrowse)
	route("POST /api/browse/{id}/plan", s.postPlanAdd)
	route("POST /api/jobs/add", s.postAdd)
	route("POST /api/jobs/vet", s.postVet)
	route("POST /api/reviews/{id}/approve", s.postApprove)
	route("POST /api/reviews/{id}/mark-reviewed", s.postMarkReviewed)
	route("POST /api/jobs/check-updates", s.postCheckUpdates)
	route("POST /api/updates/{id}/review", s.postUpdateReview)
	route("POST /api/updates/{id}/discard", s.postDiscardUpdate)
	route("POST /api/updates/{id}/postpone", s.postPostponeUpdate)
	route("GET /api/history", s.getHistory)
	route("POST /api/jobs/stage-revision", s.postStageRevision)
	route("POST /api/jobs/apply-update", s.postApplyUpdate)
	route("GET /api/jobs/current", s.getCurrentJob)
	route("POST /api/jobs/{id}/cancel", s.postCancel)
	mux.HandleFunc("GET /api/jobs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		defer s.recoverPanic(w)
		s.streamEvents(w, r)
	})
	// An unknown path under /api answers in the API's error shape.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, &apiError{status: http.StatusNotFound, code: CodeBadRequest, message: "no such route"})
	})
	return s.secure(mux)
}

// recoverPanic answers 500 "internal" for a panic in a handler:
// net/http recovers one too, but writes no status. The deferred
// releases of the handler ran before, so the session is free again.
func (s *Server) recoverPanic(w http.ResponseWriter) {
	rec := recover()
	if rec == nil {
		return
	}
	if rec == http.ErrAbortHandler {
		panic(rec)
	}
	s.writeError(w, &apiError{
		status: http.StatusInternalServerError, code: CodeInternal,
		message: fmt.Sprintf("internal error: %v", rec),
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		status = http.StatusInternalServerError
		data, _ = json.Marshal(errorResponse(s.revision.Load(), CodeInternal, "encode the response: "+err.Error(), ""))
	}
	data = append(data, '\n')
	w.Header().Set("Content-Type", "application/json")
	// The request is counted out of answering when the handler returns,
	// and net/http finishes an answer only after that. A stop must not
	// close the connection in between, so the whole answer leaves here:
	// with its length set it is not chunked (a chunked answer ends with
	// a last chunk that net/http sends after the handler), and the flush
	// sends it now.
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
	_ = http.NewResponseController(w).Flush()
}

// writeError answers with the error shape. It reads the revision when
// it writes, so an error after a call that changed the session carries
// the new one.
func (s *Server) writeError(w http.ResponseWriter, e *apiError) {
	s.writeJSON(w, e.status, errorResponse(s.revision.Load(), e.code, e.message, e.jobID))
}

// decodeBody reads a POST body into v. The body is one JSON object with
// known fields and nothing after it.
func decodeBody(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("malformed request body: " + err.Error())
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return badRequest("malformed request body: data after the JSON object")
	}
	return nil
}

var errStale = &apiError{
	status: http.StatusConflict, code: CodeStale,
	message: "the session changed since this page loaded it: reload and try again",
}

// changed records that a facade call may have changed the session: the
// revision rises, also when the call failed, because a failed call can
// still change it.
func (s *Server) changed() {
	s.revision.Add(1)
	s.dirty.Store(len(s.f.Dirty()) > 0)
}

// call runs one short call under the session mutex, or refuses it while
// a job holds the session or the server stops. rev, when not nil, is
// the revision the request named: a request from a page that shows an
// older session changes nothing. fn, when not nil, is a facade call that
// can change the session, so the revision rises after it, also when it
// fails or panics. respond then builds the answer under the same mutex,
// so it shows what fn left.
func (s *Server) call(rev *int64, fn func() error, respond func(revision int64) (any, error)) (any, error) {
	release, refused := s.jobs.admit()
	if refused != nil {
		return nil, refused
	}
	defer release()
	s.mu.Lock()
	defer s.mu.Unlock()
	if rev != nil && *rev != s.revision.Load() {
		return nil, errStale
	}
	if fn != nil {
		err := func() error {
			defer s.changed()
			return fn()
		}()
		if err != nil {
			return nil, err
		}
	}
	return respond(s.revision.Load())
}

// state is the answer of every call that returns the state.
func (s *Server) state(revision int64) (any, error) {
	return stateResponse(revision, s.f), nil
}
