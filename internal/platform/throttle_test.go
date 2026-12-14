package platform

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/ratelimit"
)

const throttledOAuthBody = `{"error":"temporarily_unavailable","error_description":"Too many requests. Wait and try again."}` + "\n"

// throttleClock is moved by the test; the limiter and the handler read it.
type throttleClock struct{ at time.Time }

func (c *throttleClock) now() time.Time { return c.at }

func formRequest(path, remote string, v url.Values) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = remote
	return r
}

func answer(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuthThrottleByAddress(t *testing.T) {
	s, _, id, n := authFixture(t)
	clock := &throttleClock{at: n}
	h := NewHandlerWithOptions(s, "", Options{PublicURL: sessionOrigin, Now: clock.now, AuthLimiter: ratelimit.New(1.0/60, 2, 100, clock.now)})
	const first, second = "203.0.113.7:5000", "203.0.113.8:5000"
	refresh := func(remote string) *httptest.ResponseRecorder {
		return answer(h, formRequest("/services/oauth2/token", remote, url.Values{"grant_type": {"refresh_token"}, "client_id": {PlatformCLIClientID}, "refresh_token": {"unknown"}}))
	}
	served := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_grant"`) || w.Header().Get("Retry-After") != "" {
			t.Fatalf("served request: %d %v %s", w.Code, w.Header(), w.Body)
		}
	}
	served(refresh(first))
	served(refresh(first))
	w := refresh(first)
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != throttledOAuthBody {
		t.Fatalf("third request: %d %v %s", w.Code, w.Header(), w.Body)
	}

	// Every other credential route of that address is refused as well, and
	// authorize stores nothing.
	var before, after int
	count := func(dst *int) {
		t.Helper()
		if err := s.pool.QueryRow(context.Background(), "SELECT count(*) FROM oauth_requests WHERE client_id=$1", id).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	count(&before)
	get := httptest.NewRequest("GET", "/services/oauth2/authorize?"+authQuery(id).Encode(), nil)
	get.RemoteAddr = first
	if w = answer(h, get); w.Code != 429 || w.Header().Get("Retry-After") != "60" || !strings.Contains(w.Body.String(), "Too many sign-in requests") {
		t.Fatalf("authorize: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if count(&after); after != before {
		t.Fatalf("oauth_requests rows: %d, then %d", before, after)
	}

	served(refresh(second))
	clock.at = n.Add(time.Minute)
	served(refresh(first))
	if w = refresh(first); w.Code != 429 {
		t.Fatalf("one token per minute: %d", w.Code)
	}

	// The refused GET is served once its address may call again.
	get.RemoteAddr = second
	if w = answer(h, get); w.Code != 200 {
		t.Fatalf("authorize within the limit: %d", w.Code)
	}
	if count(&after); after != before+1 {
		t.Fatalf("oauth_requests rows: %d, then %d", before, after)
	}
}

// drainedHandler has no database: a refused request that touches it panics.
func drainedHandler(t *testing.T) http.Handler {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) }
	l := ratelimit.New(1.0/60, 1, 100, now)
	if ok, _ := l.Allow("203.0.113.7"); !ok {
		t.Fatal("a new bucket is not full")
	}
	return NewHandlerWithOptions(&Store{}, "", Options{PublicURL: sessionOrigin, Now: now, AuthLimiter: l})
}

func TestAuthThrottleRefusesBeforeTheDatabase(t *testing.T) {
	h := drainedHandler(t)
	for _, tc := range []struct{ verb, path, body string }{
		{"GET", "/services/oauth2/authorize", ""},
		{"POST", "/services/oauth2/authorize", ""},
		{"GET", "/candidate/session/callback", ""},
		{"POST", "/services/oauth2/token", throttledOAuthBody},
		{"POST", "//services/oauth2/token", throttledOAuthBody},
		{"POST", "/services/oauth2/revoke", throttledOAuthBody},
		{"POST", "/services/oauth2/introspect", throttledOAuthBody},
		{"POST", "/candidate/session/token", `{"error":"temporarily_unavailable"}` + "\n"},
		{"POST", "/candidate/session/logout", `{"error":"temporarily_unavailable"}` + "\n"},
	} {
		r := httptest.NewRequest(tc.verb, "https://crm.example.com/", nil)
		r.URL.Path = tc.path
		r.RemoteAddr = "203.0.113.7:5000"
		r.Header.Set("Origin", sessionOrigin)
		r.Header.Set("X-SalesCompel-Session", "1")
		r.AddCookie(&http.Cookie{Name: "sc_session", Value: "some-refresh-token"})
		w := answer(h, r)
		if w.Code != 429 || w.Header().Get("Retry-After") != "60" || tc.body != "" && w.Body.String() != tc.body {
			t.Errorf("%s %s: %d %v %s", tc.verb, tc.path, w.Code, w.Header(), w.Body)
		}
		if w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s %s: a refusal changed a cookie", tc.verb, tc.path)
		}
	}
	for _, path := range []string{"/.well-known/openid-configuration", "/services/oauth2/authorize.css", "/candidate/session/start"} {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "203.0.113.7:5000"
		if w := answer(h, r); w.Code == 429 {
			t.Errorf("%s was refused", path)
		}
	}
}

func TestAuthThrottleNeverTellsWhoExists(t *testing.T) {
	s, u, id, n := authFixture(t)
	page := authGet(s, n, authQuery(id), "")
	cookie, request := page.Result().Cookies()[0], authID(t, page)
	now := func() time.Time { return n }
	l := ratelimit.New(1.0/60, 1, 100, now)
	l.Allow("203.0.113.7")
	h := NewHandlerWithOptions(s, "", Options{PublicURL: sessionOrigin, Now: now, AuthLimiter: l})
	refused := func(username string) string {
		r := formRequest("/services/oauth2/authorize", "203.0.113.7:5000", url.Values{"request_id": {request}, "username": {username}, "password": {"wrong-password"}, "decision": {"allow"}})
		r.AddCookie(cookie)
		w := answer(h, r)
		if w.Code != 429 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return fmt.Sprint(w.Header(), w.Body)
	}
	if existing, missing := refused(u.Username), refused("nobody@example.invalid"); existing != missing {
		t.Fatalf("answers differ:\n%s\n%s", existing, missing)
	}
}

func TestAuthThrottleBehindTrustedProxy(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) }
	h := NewHandlerWithOptions(&Store{}, "", Options{PublicURL: sessionOrigin, Now: now,
		AuthLimiter: ratelimit.New(1, 1, 100, now), TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}})
	call := func(forwarded string) int {
		// No form type: refused as invalid_request before any lookup.
		r := httptest.NewRequest("POST", "/services/oauth2/token", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("X-Forwarded-For", forwarded)
		return answer(h, r).Code
	}
	for i, tc := range []struct {
		forwarded string
		want      int
	}{{"198.51.100.1", 400}, {"198.51.100.1", 429}, {"198.51.100.2", 400}, {"198.51.100.77, 198.51.100.1", 429}} {
		if got := call(tc.forwarded); got != tc.want {
			t.Fatalf("call %d from %s: %d, want %d", i, tc.forwarded, got, tc.want)
		}
	}
}

func TestThrottleLogNamesNoClient(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	h := drainedHandler(t)
	for range 500 {
		if w := answer(h, formRequest("/services/oauth2/token", "203.0.113.7:5000", nil)); w.Code != 429 {
			t.Fatal(w.Code)
		}
	}
	// The clock stands still, so only the first ten lines are written.
	if got := strings.Count(out.String(), "throttle: auth\n"); got != 10 || strings.Contains(out.String(), "203.0.113") {
		t.Fatalf("%d lines:\n%s", got, out.String())
	}
}

func TestIgnoredForwardedHeaderIsLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	now := func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) }
	h := NewHandlerWithOptions(&Store{}, "", Options{PublicURL: sessionOrigin, Now: now,
		AuthLimiter: ratelimit.New(1, 100, 100, now), TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}})
	call := func(remote, forwarded string) {
		r := httptest.NewRequest("POST", "/services/oauth2/token", nil)
		r.RemoteAddr = remote
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		answer(h, r)
	}
	lines := func() int { return strings.Count(out.String(), "ignored X-Forwarded-For") }
	call("203.0.113.7:5000", "")
	call("127.0.0.1:5000", "198.51.100.1")
	if lines() != 0 {
		t.Fatalf("logged without an ignored header:\n%s", out.String())
	}
	for range 3 {
		call("203.0.113.7:5000", "198.51.100.1")
		call("203.0.113.8:5000", "198.51.100.2")
	}
	// The line is no refusal: "throttle:" marks those.
	if lines() != 1 || !strings.Contains(out.String(), "--trusted-proxy") || strings.Contains(out.String(), "throttle:") {
		t.Fatalf("%d lines:\n%s", lines(), out.String())
	}
	for _, addr := range []string{"203.0.113", "198.51.100"} {
		if strings.Contains(out.String(), addr) {
			t.Fatalf("the line names an address:\n%s", out.String())
		}
	}
}
