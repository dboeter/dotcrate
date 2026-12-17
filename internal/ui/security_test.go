package ui

import (
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The rules of docs/architecture/gui.md, Local security, each refused on its own: one request that
// breaks one rule and keeps every other.

// refused checks a security refusal: a bare 403 with no body, so it
// says nothing, not even the revision.
func refused(t *testing.T, what string, a answer) {
	t.Helper()
	if a.status != http.StatusForbidden || len(a.body) != 0 {
		t.Errorf("%s: status %d, body %q; want a bare 403", what, a.status, a.body)
	}
}

// matrix: block
func TestSecurityRefusalIsABare403AndChangesNothing(t *testing.T) {
	f := newFake()
	h := start(t, f)
	save := func(edit func(*http.Request)) answer {
		return h.send(h.request(http.MethodPost, "/api/save", RevisionRequest{Revision: h.rev()}, edit))
	}
	state := func(edit func(*http.Request)) answer {
		return h.send(h.request(http.MethodGet, "/api/state", nil, edit))
	}
	noCookie := func(r *http.Request) { r.Header.Del("Cookie") }

	refused(t, "a Host that is not this server", state(func(r *http.Request) { r.Host = "evil.example" }))
	refused(t, "a Host with another port", state(func(r *http.Request) { r.Host = "127.0.0.1:1" }))
	refused(t, "the key without the cookie", state(noCookie))
	refused(t, "a wrong cookie", state(func(r *http.Request) {
		noCookie(r)
		r.AddCookie(&http.Cookie{Name: h.cookie.Name, Value: "wrong"})
	}))
	refused(t, "the cookie without the key", state(func(r *http.Request) { r.Header.Del(keyHeader) }))
	refused(t, "a wrong key", state(func(r *http.Request) { r.Header.Set(keyHeader, "wrong") }))
	refused(t, "a POST without Origin", save(func(r *http.Request) { r.Header.Del("Origin") }))
	refused(t, "a POST from another origin", save(func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }))
	refused(t, "a POST from another port", save(func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:1") }))
	refused(t, "a POST that is not JSON", save(func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }))
	refused(t, "a POST without a content type", save(func(r *http.Request) { r.Header.Del("Content-Type") }))
	// The event stream needs the key too: the page reads it with fetch,
	// not EventSource, so that it can send the header.
	refused(t, "the event stream without the key",
		h.send(h.request(http.MethodGet, "/api/jobs/x/events", nil, func(r *http.Request) { r.Header.Del(keyHeader) })))

	if n := f.called("Save"); n != 0 {
		t.Errorf("Save ran %d times behind refused requests", n)
	}
	if h.rev() != 1 {
		t.Errorf("revision = %d after refused requests, want 1", h.rev())
	}
	// The same requests with nothing broken pass.
	if a := state(func(*http.Request) {}); a.status != http.StatusOK {
		t.Errorf("an unbroken GET: status %d", a.status)
	}
	if a := save(func(*http.Request) {}); a.status != http.StatusOK {
		t.Errorf("an unbroken POST: status %d, body %q", a.status, a.body)
	}
}

// The server answers under the name localhost too. The cookie belongs
// to the name the launch URL was opened under, so a page works under
// one of the two names.
func TestHostLocalhostIsAccepted(t *testing.T) {
	h := start(t, newFake())
	_, port, _ := net.SplitHostPort(h.host)
	a := h.send(h.request(http.MethodGet, "/api/state", nil, func(r *http.Request) { r.Host = "localhost:" + port }))
	if a.status != http.StatusOK {
		t.Errorf("Host localhost:%s: status %d", port, a.status)
	}
	// A POST's Origin must name the same host as its Host.
	post := func(host, origin string) answer {
		return h.send(h.request(http.MethodPost, "/api/save", RevisionRequest{Revision: h.rev()}, func(r *http.Request) {
			r.Host = host
			r.Header.Set("Origin", origin)
		}))
	}
	if a := post("localhost:"+port, "http://localhost:"+port); a.status != http.StatusOK {
		t.Errorf("POST under localhost: status %d", a.status)
	}
	refused(t, "Host localhost with Origin 127.0.0.1", post("localhost:"+port, "http://127.0.0.1:"+port))
}

func TestLaunchTokenWorksOnceAndForSixtySeconds(t *testing.T) {
	h := start(t, newFake())
	get := func(u string, edit ...func(*http.Request)) answer {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range edit {
			e(req)
		}
		return h.send(req)
	}

	u, _ := h.srv.newLaunchURL()
	refused(t, "a wrong token", get(h.base+"/launch?t=wrong"))
	refused(t, "no token", get(h.base+"/launch"))
	refused(t, "the launch under a foreign Host", get(u, func(r *http.Request) { r.Host = "evil.example" }))
	first := get(u)
	if first.status != http.StatusSeeOther {
		t.Fatalf("launch: status %d", first.status)
	}
	refused(t, "a token used before", get(u))
	// A used token is stored as "", so no token and an empty one must
	// not match it.
	refused(t, "no token after the launch", get(h.base+"/launch"))
	refused(t, "an empty token after the launch", get(h.base+"/launch?t="))
	if !strings.Contains(h.out.String(), "the launch URL was used") {
		t.Errorf("the terminal does not show that the token was used:\n%s", h.out.String())
	}

	// The cookie is named after the port, so two dotcrate-ui processes do
	// not replace each other's cookie, and no script can read it.
	set := first.header.Get("Set-Cookie")
	for _, want := range []string{h.cookie.Name + "=", "Path=/", "HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(set, want) {
			t.Errorf("Set-Cookie %q lacks %q", set, want)
		}
	}
	if _, port, _ := net.SplitHostPort(h.host); h.cookie.Name != "dotcrate_ui_"+port {
		t.Errorf("cookie name = %q, want dotcrate_ui_%s", h.cookie.Name, port)
	}
	// The key travels in the fragment, which no browser sends to a
	// server, and every launch hands out the same two secrets, so a
	// second tab does not break the first.
	if loc := first.header.Get("Location"); !strings.HasPrefix(loc, "/#k=") {
		t.Errorf("Location = %q, want /#k=<key>", loc)
	}
	cookie, key := h.launch()
	if cookie.Value != h.cookie.Value || key != h.key {
		t.Error("a second launch handed out other secrets")
	}

	// A token is dead after 60 seconds.
	now := time.Now()
	h.srv.now = func() time.Time { return now }
	u, _ = h.srv.newLaunchURL()
	h.srv.now = func() time.Time { return now.Add(61 * time.Second) }
	refused(t, "a token older than 60 seconds", get(u))
	h.srv.now = func() time.Time { return now.Add(59 * time.Second) }
	if a := get(u); a.status != http.StatusSeeOther {
		t.Errorf("a token 59 seconds old: status %d", a.status)
	}

	// Only GET launches: a POST or a HEAD with the right token gets no
	// cookie and no key, and does not use the token up.
	u, _ = h.srv.newLaunchURL()
	for _, req := range []*http.Request{
		h.request(http.MethodPost, strings.TrimPrefix(u, h.base), []byte("{}")),
		h.request(http.MethodHead, strings.TrimPrefix(u, h.base), nil),
	} {
		a := h.send(req)
		if a.status == http.StatusSeeOther || a.header.Get("Set-Cookie") != "" || a.header.Get("Location") != "" {
			t.Errorf("%s /launch: status %d, Set-Cookie %q, Location %q", req.Method, a.status, a.header.Get("Set-Cookie"), a.header.Get("Location"))
		}
	}
	if a := get(u); a.status != http.StatusSeeOther {
		t.Errorf("the token a POST and a HEAD tried is no longer good for a GET: status %d", a.status)
	}
}

// Every answer carries the headers that keep the page from running or
// loading anything foreign, a refusal included, and none that would
// let another origin read it.
func TestEveryAnswerCarriesTheSecurityHeaders(t *testing.T) {
	h := start(t, newFake())
	for what, a := range map[string]answer{
		"the page":     h.send(h.request(http.MethodGet, "/", nil)),
		"an API read":  h.get("/api/state"),
		"a refusal":    h.send(h.request(http.MethodGet, "/api/state", nil, func(r *http.Request) { r.Header.Del(keyHeader) })),
		"an API error": h.get("/api/file"),
	} {
		for name, want := range map[string]string{
			"Content-Security-Policy": "default-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"Cache-Control":           "no-store",
		} {
			if got := a.header.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", what, name, got, want)
			}
		}
		for name := range a.header {
			if strings.HasPrefix(name, "Access-Control-") {
				t.Errorf("%s: sends the CORS header %s", what, name)
			}
		}
	}
}

// The page needs no secret, so a tab without the key can load it and
// ask for a fresh launch URL. It holds no inline script or style, and
// every file it names is served with its own content type, which
// nosniff requires.
func TestPageAndItsAssetsWorkUnderThePolicy(t *testing.T) {
	h := start(t, newFake())
	get := func(path string) answer {
		req, _ := http.NewRequest(http.MethodGet, h.base+path, nil)
		return h.send(req)
	}
	a := get("/")
	body := string(a.body)
	if a.status != http.StatusOK || !strings.Contains(body, "<title>DotCrate</title>") {
		t.Fatalf("page: status %d, body %q", a.status, a.body)
	}
	for _, bad := range []string{"<style", "style=", "data:"} {
		if strings.Contains(body, bad) {
			t.Errorf("the page holds %q, which the content security policy forbids", bad)
		}
	}
	refs := regexp.MustCompile(`<script[^>]*>`).FindAllString(body, -1)
	for _, tag := range refs {
		if !strings.Contains(tag, " src=") {
			t.Errorf("inline script %q: the policy runs only scripts from the server", tag)
		}
	}
	assets := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindAllStringSubmatch(body, -1)
	// the same on every platform: Go's mime package reads the Windows
	// registry, which can say application/javascript or text/plain
	want := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8"}
	if len(assets) < 2 {
		t.Fatalf("the page names %d assets, want a script and a style sheet", len(assets))
	}
	for _, m := range assets {
		a := get(m[1])
		ext := m[1][strings.LastIndex(m[1], "."):]
		if a.status != http.StatusOK || a.header.Get("Content-Type") != want[ext] {
			t.Errorf("%s: status %d, Content-Type %q", m[1], a.status, a.header.Get("Content-Type"))
		}
	}
	// the style sheet loads the fonts from the server too: the policy
	// allows no data: URI and no other origin
	var css string
	for _, m := range assets {
		if strings.HasSuffix(m[1], ".css") {
			css = string(get(m[1]).body)
		}
	}
	fonts := regexp.MustCompile(`url\((/assets/[^)]+\.woff2)\)`).FindAllStringSubmatch(css, -1)
	if len(fonts) == 0 {
		t.Errorf("the style sheet names no font file")
	}
	for _, m := range fonts {
		if a := get(m[1]); a.status != http.StatusOK || a.header.Get("Content-Type") != "font/woff2" {
			t.Errorf("%s: status %d, Content-Type %q", m[1], a.status, a.header.Get("Content-Type"))
		}
	}
	for _, path := range []string{"/assets/none.js", "/assets/"} {
		if a := get(path); a.status != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, a.status)
		}
	}
}

// The server serves only on a loopback address: the API can write
// under the home directory and fetch any git URL.
func TestNewRefusesAListenerThatIsNotLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Skip("cannot listen on 0.0.0.0:", err)
	}
	defer func() { _ = ln.Close() }()
	if _, err := New(newFake(), ln, Options{}); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Errorf("New on 0.0.0.0: err = %v, want a refusal that names loopback", err)
	}
}

// Each line of terminal input prints a new launch URL; the end of the
// input stops the reader and not the server.
func TestEnterPrintsANewLaunchURL(t *testing.T) {
	in, feed := io.Pipe()
	h := startWith(t, newFake(), Options{Input: in})
	count := func() int { return strings.Count(h.out.String(), "/launch?t=") }
	eventually(t, "the first launch URL is printed", func() bool { return count() == 1 })
	if _, err := feed.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Enter prints a second launch URL", func() bool { return count() == 2 })
	// the printed URL is the one that works now
	lines := strings.Split(strings.TrimSpace(h.out.String()), "\n")
	last := lines[len(lines)-1]
	u := last[strings.Index(last, "http://"):]
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	if a := h.send(req); a.status != http.StatusSeeOther {
		t.Errorf("the printed launch URL %q: status %d", u, a.status)
	}
	_ = feed.Close()
	if a := h.get("/api/state"); a.status != http.StatusOK {
		t.Errorf("after the input ended: status %d", a.status)
	}
}

// The first launch URL goes to the opener, and a failing opener only
// prints a line: the URL is on the terminal either way.
func TestOpenGetsTheFirstLaunchURL(t *testing.T) {
	opened := make(chan string, 1)
	h := startWith(t, newFake(), Options{Open: func(u string) error {
		opened <- u
		return io.ErrUnexpectedEOF
	}})
	u := within(t, "the opener is called", opened)
	if !strings.HasPrefix(u, h.base+"/launch?t=") {
		t.Errorf("opened %q", u)
	}
	eventually(t, "the failure is printed", func() bool {
		return strings.Contains(h.out.String(), "could not open a browser")
	})
}
