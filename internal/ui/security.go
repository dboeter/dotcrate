package ui

import (
	"crypto/subtle"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

// security holds what proves that a request comes from the page of the
// person who started dotcrate-ui (docs/architecture/gui.md, Local security). The API can write under
// the home directory and fetch any git URL, so a request needs both
// secrets: the cookie, which the browser sends to every port of the
// host, and the key, which only this page's own requests carry.
type security struct {
	cookie string // secret A, in the cookie
	key    string // secret B, in the X-DotCrate-Key header

	mu      sync.Mutex
	token   string // the launch token; empty once used
	expires time.Time
}

const (
	keyHeader   = "X-DotCrate-Key"
	launchLife  = 60 * time.Second
	contentType = "application/json"
)

func (s *Server) cookieName() string { return fmt.Sprintf("dotcrate_ui_%d", s.port) }

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// newLaunchURL makes a fresh launch token, which replaces the one
// before it, and returns the URL that carries it.
func (s *Server) newLaunchURL() (string, error) {
	token, err := secret()
	if err != nil {
		return "", err
	}
	s.sec.mu.Lock()
	s.sec.token, s.sec.expires = token, s.now().Add(launchLife)
	s.sec.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d/launch?t=%s", s.port, token), nil
}

// handleLaunch trades the launch token for the two secrets: the cookie,
// and the key in the fragment of the redirect, which the browser never
// sends to a server. The token works once.
func (s *Server) handleLaunch(w http.ResponseWriter, r *http.Request) {
	// The route pattern "GET /launch" also matches HEAD. Only a GET
	// launches: any other method leaves the token unused.
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	got := r.URL.Query().Get("t")
	s.sec.mu.Lock()
	ok := s.sec.token != "" && same(got, s.sec.token) && s.now().Before(s.sec.expires)
	if ok {
		s.sec.token = ""
	}
	s.sec.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	// A launch the person did not make shows in the terminal.
	s.say("the launch URL was used; press Enter for a new one")
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: s.sec.cookie, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/#k="+s.sec.key, http.StatusSeeOther)
}

// secure wraps every route in the checks of gui.md, Local security. A refusal is a bare
// 403: it says nothing, not even the revision.
func (s *Server) secure(next http.Handler) http.Handler {
	hosts := []string{fmt.Sprintf("127.0.0.1:%d", s.port), fmt.Sprintf("localhost:%d", s.port)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if !s.allowed(r, hosts) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) allowed(r *http.Request, hosts []string) bool {
	// A page of another site that resolves its own name to 127.0.0.1
	// (DNS rebinding) sends that name as Host.
	if r.Host != hosts[0] && r.Host != hosts[1] {
		return false
	}
	if r.Method == http.MethodPost {
		if r.Header.Get("Origin") != "http://"+r.Host {
			return false
		}
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != contentType {
			return false
		}
	}
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		c, err := r.Cookie(s.cookieName())
		if err != nil || !same(c.Value, s.sec.cookie) {
			return false
		}
		if !same(r.Header.Get(keyHeader), s.sec.key) {
			return false
		}
	}
	return true
}
