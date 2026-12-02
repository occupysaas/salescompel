package platform

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func assertRequestCleared(t *testing.T, w interface{ Result() *http.Response }) {
	t.Helper()
	var cleared bool
	for _, c := range w.Result().Cookies() {
		if c.Name == "sc_session" {
			t.Fatal("failed callback set session cookie")
		}
		if c.Name == "sc_session_req" {
			cleared = c.MaxAge == -1 && c.Path == "/candidate/session/callback" && c.HttpOnly && c.Secure && c.SameSite == http.SameSiteStrictMode
		}
	}
	if !cleared {
		t.Error("callback did not clear request cookie")
	}
}

func TestSessionCallbackRejectsForgedCookie(t *testing.T) {
	s, g, n := tokenFixture(t)
	h := sessionHandler(s, n)
	req, authorize := sessionStart(t, h, "#/")
	callback := sessionCode(t, s, n, authorize, g.User)
	// An attacker knows their own verifier and state and can plant plain JSON.
	// Also change an authentic payload while preserving its original MAC.
	parts := strings.SplitN(req.Value, ".", 2)
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	var data sessionRequestData
	if err = json.Unmarshal(payload, &data); err != nil {
		t.Fatal(err)
	}
	forged, _ := json.Marshal(data)
	data.Return = "#/signed-out"
	altered, _ := json.Marshal(data)
	tampered := base64.RawURLEncoding.EncodeToString(altered)
	if len(parts) == 2 {
		tampered += "." + parts[1]
	}
	for _, value := range []string{base64.RawURLEncoding.EncodeToString(forged), tampered, req.Value + ".extra"} {
		w := sessionRequest(h, "GET", callback, &http.Cookie{Name: "sc_session_req", Value: value})
		if w.Code != 303 {
			t.Errorf("forged cookie: status %d, want 303", w.Code)
		}
		assertRequestCleared(t, w)
	}
	// An untouched cookie must still redeem the code after all failed attempts.
	if w := sessionRequest(h, "GET", callback, req); w.Code != 302 || w.Header().Get("Location") != "/#/" {
		t.Fatalf("authentic callback: %d", w.Code)
	}
}

func TestSessionCallbackClearsEveryFailure(t *testing.T) {
	s, _, n := tokenFixture(t)
	clock := n
	h := NewHandlerWithOptions(s, "", Options{PublicURL: sessionOrigin, Now: func() time.Time { return clock }})
	req, authorize := sessionStart(t, h, "#/")
	u, _ := url.Parse(authorize)
	state := url.QueryEscape(u.Query().Get("state"))
	for _, tc := range []struct {
		name, query string
		cookie      *http.Cookie
		expired     bool
		status      int
	}{
		{"missing cookie", "state=x&code=x", nil, false, 303},
		{"malformed cookie", "state=x&code=x", &http.Cookie{Name: "sc_session_req", Value: "malformed"}, false, 303},
		{"oversized cookie", "state=x&code=x", &http.Cookie{Name: "sc_session_req", Value: strings.Repeat("x", 4097)}, false, 303},
		{"wrong state", "state=wrong&code=x", req, false, 303},
		{"duplicate state", "state=" + state + "&state=" + state + "&code=x", req, false, 303},
		{"missing code", "state=" + state, req, false, 303},
		{"bad query", "state=%zz&code=x", req, false, 303},
		{"bad code", "state=" + state + "&code=invalid", req, false, 303},
		{"expired", "state=" + state + "&code=x", req, true, 303},
		{"denied", "state=" + state + "&error=access_denied", req, false, 303},
		{"denied wrong state", "state=wrong&error=access_denied", req, false, 303},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock = n
			if tc.expired {
				clock = n.Add(10 * time.Minute)
			}
			w := sessionRequest(h, "GET", "/candidate/session/callback?"+tc.query, tc.cookie)
			if w.Code != tc.status {
				t.Errorf("status %d, want %d", w.Code, tc.status)
			}
			if tc.status == 303 && w.Header().Get("Location") != sessionOrigin+"/#/signed-out?reason=signInFailed" {
				t.Errorf("redirect %q", w.Header().Get("Location"))
			}
			assertRequestCleared(t, w)
		})
	}
}

func TestSessionCallbackRejectsOtherHandlerKey(t *testing.T) {
	n := time.Now()
	req, authorize := sessionStart(t, sessionHandler(nil, n), "#/")
	u, _ := url.Parse(authorize)
	w := sessionRequest(sessionHandler(nil, n), "GET", "/candidate/session/callback?state="+url.QueryEscape(u.Query().Get("state"))+"&error=access_denied", req)
	if w.Code != 303 {
		t.Fatalf("foreign handler cookie: %d", w.Code)
	}
	assertRequestCleared(t, w)
}

func TestSessionTokenDatabaseFailurePreservesCookie(t *testing.T) {
	s, g, n := tokenFixture(t)
	c, _ := sessionLogin(t, s, g.User, n, "#/")
	s.Close()
	w := sessionRequest(sessionHandler(s, n), "POST", "/candidate/session/token", c)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SERVER_UNAVAILABLE") {
		t.Errorf("database failure: %d %s", w.Code, w.Body.String())
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("database failure changed session cookie")
	}
}

func TestSessionTokenInvalidRefreshClearsCookie(t *testing.T) {
	s, _, n := tokenFixture(t)
	w := sessionRequest(sessionHandler(s, n), "POST", "/candidate/session/token", &http.Cookie{Name: "sc_session", Value: "invalid-refresh"})
	if w.Code != 401 || strings.TrimSpace(w.Body.String()) != `{"error":"no_session"}` || sessionCookie(t, w, "sc_session").MaxAge != -1 {
		t.Fatalf("invalid refresh: %d %s", w.Code, w.Body.String())
	}
}
