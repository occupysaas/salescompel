package platform

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const sessionOrigin = "https://crm.example.com"

func sessionRequest(h http.Handler, verb, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(verb, path, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if verb == "POST" {
		r.Header.Set("Origin", sessionOrigin)
		r.Header.Set("X-SalesCompel-Session", "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func sessionHandler(s *Store, n time.Time) http.Handler {
	return NewHandlerWithOptions(s, "", Options{PublicURL: sessionOrigin, Now: func() time.Time { return n }, AccessTokenTTL: time.Hour})
}
func sessionCookie(t *testing.T, w *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("status %d: missing %s cookie", w.Code, name)
	return nil
}
func sessionStart(t *testing.T, h http.Handler, route string) (*http.Cookie, string) {
	t.Helper()
	w := sessionRequest(h, "GET", "/candidate/session/start?"+url.Values{"return": {route}}.Encode(), nil)
	if w.Code != 302 {
		t.Fatalf("start status %d", w.Code)
	}
	return sessionCookie(t, w, "sc_session_req"), w.Header().Get("Location")
}
func sessionCode(t *testing.T, s *Store, n time.Time, authorize string, u User) string {
	t.Helper()
	parsed, e := url.Parse(authorize)
	if e != nil {
		t.Fatal(e)
	}
	w := authGet(s, n, parsed.Query(), "")
	if w.Code != 200 {
		t.Fatalf("authorize status %d", w.Code)
	}
	post := authPost(s, n, authID(t, w), u.Username, "long-password", "allow", sessionCookie(t, w, authCookie), nil)
	if post.Code != 303 {
		t.Fatalf("login status %d", post.Code)
	}
	return post.Header().Get("Location")
}
func sessionLogin(t *testing.T, s *Store, u User, n time.Time, route string) (*http.Cookie, *httptest.ResponseRecorder) {
	t.Helper()
	h := sessionHandler(s, n)
	req, authorize := sessionStart(t, h, route)
	callback := sessionCode(t, s, n, authorize, u)
	w := sessionRequest(h, "GET", callback, req)
	if w.Code != 302 {
		t.Fatalf("callback status %d", w.Code)
	}
	return sessionCookie(t, w, "sc_session"), w
}
func TestSessionStartRedirects(t *testing.T) {
	h := sessionHandler(nil, time.Now())
	c, raw := sessionStart(t, h, "#/o/Account")
	u, e := url.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	if u.Path != "/services/oauth2/authorize" || q.Get("client_id") != "SalesCompelWeb" || q.Get("redirect_uri") != sessionOrigin+"/candidate/session/callback" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || q.Get("state") == "" || q.Get("scope") != "api refresh_token" {
		t.Fatal("invalid authorize redirect")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/candidate/session/callback" || c.MaxAge != 600 {
		t.Fatal("invalid request cookie flags")
	}
	// The state is checked by a real authorization-code round trip below.
}
func TestSessionStartRejectsForeignReturn(t *testing.T) {
	s, g, n := tokenFixture(t)
	for _, route := range []string{"//evil.example", "https://evil.example", "javascript:alert(1)", "%2F%2Fevil.example", "/#/o/Account", "#/o//evil", "#/o/\\evil", "#/o/\nAccount", "#/o/\x7fAccount", "#/o/Account"} {
		t.Run(url.QueryEscape(route), func(t *testing.T) {
			_, w := sessionLogin(t, s, g.User, n, route)
			want := "/#/"
			if route == "#/o/Account" {
				want = "/#/o/Account"
			}
			if w.Header().Get("Location") != want {
				t.Fatalf("redirect %q, want %q", w.Header().Get("Location"), want)
			}
		})
	}
}

// Analytics and search pages are return targets too, so a sign-in from a
// report or dashboard link lands back on it.
func TestSessionStartAcceptsAppReturns(t *testing.T) {
	s, g, n := tokenFixture(t)
	for route, want := range map[string]string{
		"#/r/Lead/00Q000000000001AAA/convert":            "/#/r/Lead/00Q000000000001AAA/convert",
		"#/r/Lead/x/convert/y":                           "/#/",
		"#/analytics":                                    "/#/analytics",
		"#/analytics/reports":                            "/#/analytics/reports",
		"#/analytics/reports/new":                        "/#/analytics/reports/new",
		"#/analytics/reports/00O000000000001AAA":         "/#/analytics/reports/00O000000000001AAA",
		"#/analytics/reports/00O000000000001AAA/edit":    "/#/analytics/reports/00O000000000001AAA/edit",
		"#/analytics/dashboards":                         "/#/analytics/dashboards",
		"#/analytics/dashboards/new":                     "/#/analytics/dashboards/new",
		"#/analytics/dashboards/01Z000000000001AAA":      "/#/analytics/dashboards/01Z000000000001AAA",
		"#/analytics/dashboards/01Z000000000001AAA/edit": "/#/analytics/dashboards/01Z000000000001AAA/edit",
		"#/search?q=acme":                                "/#/search?q=acme",
		"#/sales":                                        "/#/sales",
		"#/service":                                      "/#/service",
		"#/marketing":                                    "/#/marketing",
		"#/settings":                                     "/#/settings",
		"#/sales/x":                                      "/#/",
		"#/salesx":                                       "/#/",
		"#/analytics//evil":                              "/#/",
		"#/analytics/evil":                               "/#/",
		"#/analytics/reports/x/y":                        "/#/",
		"#/searchx":                                      "/#/",
	} {
		t.Run(url.QueryEscape(route), func(t *testing.T) {
			_, w := sessionLogin(t, s, g.User, n, route)
			if w.Header().Get("Location") != want {
				t.Fatalf("redirect %q, want %q", w.Header().Get("Location"), want)
			}
		})
	}
}

func TestSessionCallback(t *testing.T) {
	s, g, n := tokenFixture(t)
	h := sessionHandler(s, n)
	req, authorize := sessionStart(t, h, "#/o/Account")
	callback := sessionCode(t, s, n, authorize, g.User)
	for _, state := range []string{"", "wrong"} {
		u, _ := url.Parse(callback)
		q := u.Query()
		q.Set("state", state)
		u.RawQuery = q.Encode()
		w := sessionRequest(h, "GET", u.String(), req)
		if w.Code != 303 || sessionCookie(t, w, "sc_session_req").MaxAge != -1 {
			t.Fatalf("invalid state: status %d", w.Code)
		}
	}
	for _, c := range []*http.Cookie{nil, {Name: "sc_session_req", Value: "malformed"}} {
		w := sessionRequest(h, "GET", callback, c)
		if w.Code != 303 {
			t.Fatalf("invalid cookie: %d", w.Code)
		}
	}
	expired := sessionRequest(sessionHandler(s, n.Add(10*time.Minute)), "GET", callback, req)
	if expired.Code != 303 {
		t.Fatalf("expired request: %d", expired.Code)
	}
	w := sessionRequest(h, "GET", callback, req)
	if w.Code != 302 || w.Header().Get("Location") != "/#/o/Account" {
		t.Fatalf("valid callback: %d", w.Code)
	}
	c := sessionCookie(t, w, "sc_session")
	if c.Value == "" || !c.HttpOnly || !c.Secure || c.Path != "/candidate/session" || c.SameSite != http.SameSiteStrictMode {
		t.Fatal("invalid session cookie")
	}
	if sessionCookie(t, w, "sc_session_req").MaxAge != -1 {
		t.Fatal("request cookie retained")
	}
	if replay := sessionRequest(h, "GET", callback, req); replay.Code != 303 {
		t.Fatal("replayed callback accepted")
	}
}
func TestSessionToken(t *testing.T) {
	s, g, n := tokenFixture(t)
	_, e := s.pool.Exec(context.Background(), `UPDATE sc_setup.users SET first_name='Session',last_name='Tester',language_locale_key='fr',locale_sid_key='fr_FR',time_zone_sid_key='Europe/Paris' WHERE id=$1`, g.User.ID)
	if e != nil {
		t.Fatal(e)
	}
	c, _ := sessionLogin(t, s, g.User, n, "#/")
	// Run with both restricted database roles, so an owner connection cannot hide missing permissions or tenant context.
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	h := sessionHandler(runtime, n)
	w := sessionRequest(h, "POST", "/candidate/session/token", c)
	var out struct {
		AccessToken string
		ExpiresIn   int
		User        map[string]string
	}
	if e = json.Unmarshal(w.Body.Bytes(), &out); e != nil || w.Code != 200 {
		t.Fatalf("token status %d: %v", w.Code, e)
	}
	if out.AccessToken == "" || out.ExpiresIn != 3600 || out.User["id"] != g.User.ID || out.User["username"] != g.User.Username || out.User["name"] != "Session Tester" || out.User["language"] != "fr" || out.User["locale"] != "fr_FR" || out.User["timeZone"] != "Europe/Paris" {
		t.Fatal("wrong token response")
	}
	if strings.Contains(w.Body.String(), c.Value) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("refresh secret exposed or response cacheable")
	}
	r := httptest.NewRequest("GET", "/services/data/v65.0/sobjects", nil)
	r.Header.Set("Authorization", "Bearer "+out.AccessToken)
	api := httptest.NewRecorder()
	h.ServeHTTP(api, r)
	if api.Code != 200 {
		t.Fatalf("session access token: %d", api.Code)
	}
	for _, path := range []string{"token", "logout"} {
		for _, headers := range []map[string]string{{}, {"Origin": sessionOrigin}, {"X-SalesCompel-Session": "1"}, {"Origin": "https://evil.example", "X-SalesCompel-Session": "1"}, {"Origin": sessionOrigin, "X-SalesCompel-Session": "0"}} {
			r := httptest.NewRequest("POST", "/candidate/session/"+path, nil)
			r.AddCookie(c)
			for k, v := range headers {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatalf("CSRF %s: %d", path, w.Code)
			}
		}
	}
	w = sessionRequest(h, "POST", "/candidate/session/token", nil)
	if w.Code != 401 || strings.TrimSpace(w.Body.String()) != `{"error":"no_session"}` {
		t.Fatalf("missing session: %d", w.Code)
	}
}
func TestSessionTokenAfterDeactivation(t *testing.T) {
	s, g, n := tokenFixture(t)
	c, _ := sessionLogin(t, s, g.User, n, "#/")
	if e := s.DeactivateUser(context.Background(), g.User.Username); e != nil {
		t.Fatal(e)
	}
	w := sessionRequest(sessionHandler(s, n), "POST", "/candidate/session/token", c)
	if w.Code != 401 || sessionCookie(t, w, "sc_session").MaxAge != -1 {
		t.Fatalf("deactivated session: %d", w.Code)
	}
}
func TestSessionLogout(t *testing.T) {
	s, g, n := tokenFixture(t)
	c, _ := sessionLogin(t, s, g.User, n, "#/")
	h := sessionHandler(s, n)
	i, e := s.Introspect(context.Background(), c.Value, "SalesCompelWeb", n)
	if e != nil || !i.Active {
		t.Fatal("session refresh inactive before logout", e)
	}
	w := sessionRequest(h, "POST", "/candidate/session/logout", c)
	if w.Code != 204 || sessionCookie(t, w, "sc_session").MaxAge != -1 || !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout: %d", w.Code)
	}
	i, e = s.Introspect(context.Background(), c.Value, "SalesCompelWeb", n)
	if e != nil || i.Active {
		t.Fatal("refresh active after logout", e)
	}
	w = sessionRequest(h, "POST", "/candidate/session/token", c)
	if w.Code != 401 {
		t.Fatal("revoked session accepted")
	}
	if w = sessionRequest(h, "POST", "/candidate/session/logout", nil); w.Code != 204 {
		t.Fatal("logout not idempotent")
	}
}
func TestSessionCrossTenant(t *testing.T) {
	s, g, n := tokenFixture(t)
	_, other, _ := tokenFixture(t)
	// Use the first store for both tenants (the fixtures share this test database).
	owner := Principal{Tenant: other.User.Tenant, User: other.User.ID, Role: "admin"}
	record, e := s.Create(context.Background(), owner, "Account", map[string]any{"Name": "Foreign session record"})
	if e != nil {
		t.Fatal(e)
	}
	c, _ := sessionLogin(t, s, g.User, n, "#/")
	h := sessionHandler(s, n)
	w := sessionRequest(h, "POST", "/candidate/session/token", c)
	var out map[string]any
	if e = json.Unmarshal(w.Body.Bytes(), &out); e != nil || w.Code != 200 {
		t.Fatalf("token: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/services/data/v65.0/sobjects/Account/"+record, nil)
	r.Header.Set("Authorization", "Bearer "+out["accessToken"].(string))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("cross-tenant record: %d", w.Code)
	}
}
func TestSessionRouteAvailabilityAndMethods(t *testing.T) {
	for _, path := range []string{"start", "callback", "token", "logout"} {
		verb := "GET"
		if path == "token" || path == "logout" {
			verb = "POST"
		}
		w := sessionRequest(NewHandler(nil, ""), verb, "/candidate/session/"+path, nil)
		if w.Code != 404 {
			t.Fatalf("disabled %s: %d", path, w.Code)
		}
		wrong := "POST"
		if verb == "POST" {
			wrong = "GET"
		}
		w = sessionRequest(sessionHandler(nil, time.Now()), wrong, "/candidate/session/"+path, nil)
		if w.Code != 405 || w.Header().Get("Allow") != verb {
			t.Fatalf("method %s: %d", path, w.Code)
		}
	}
	h := NewHandlerWithOptions(nil, "", Options{PublicURL: "http://127.0.0.1:55462"})
	c, _ := sessionStart(t, h, "#/")
	if c.Secure {
		t.Fatal("loopback HTTP cookie marked Secure")
	}
}

func TestOAuthWebClientRedirect(t *testing.T) {
	s, _, n := tokenFixture(t)
	for _, origin := range []string{sessionOrigin, "http://127.0.0.1:55462"} {
		h := NewHandlerWithOptions(s, "", Options{PublicURL: origin, Now: func() time.Time { return n }})
		_, authorize := sessionStart(t, h, "#/")
		u, _ := url.Parse(authorize)
		q := u.Query()
		for _, redirect := range []string{origin + "/candidate/session/callback", sessionOrigin + "/foreign", origin + "/candidate/session/callback?extra=1", "https://evil.example/candidate/session/callback"} {
			q.Set("redirect_uri", redirect)
			w := sessionRequest(h, "GET", "/services/oauth2/authorize?"+q.Encode(), nil)
			want := 400
			if redirect == origin+"/candidate/session/callback" {
				want = 200
			}
			if w.Code != want {
				t.Fatalf("redirect validation: %d, want %d", w.Code, want)
			}
		}
	}
	a, e := s.LookupApp(context.Background(), "SalesCompelWeb")
	if e != nil || !a.Public || !a.Active || a.Tenant != "" {
		t.Fatal("built-in web client unavailable", e)
	}
	if e = s.DisableApp(context.Background(), "SalesCompelWeb"); e == nil {
		t.Fatal("built-in client disabled")
	}
}

func TestSessionNormalizedPath(t *testing.T) {
	h := sessionHandler(nil, time.Now())
	w := sessionRequest(h, "GET", "//candidate/session/start", nil)
	if w.Code != 302 {
		t.Fatalf("normalized session start: %d", w.Code)
	}
}
