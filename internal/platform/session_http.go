package platform

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

const sessionPath = "/candidate/session"
const sessionRequestPath = sessionPath + "/callback"

type sessionRequestData struct {
	Verifier, State, Return string
	Expires                 int64
}

type sessionUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Language string `json:"language"`
	Locale   string `json:"locale"`
	TimeZone string `json:"timeZone"`
}

// These are the app's hash routes; a return value never selects an origin.
var sessionRoutes = regexp.MustCompile(`^#/(|signed-out|search|sales|service|marketing|settings|analytics(/(reports|dashboards)(/new|/[A-Za-z0-9]+(/edit)?)?)?|o/[A-Za-z][A-Za-z0-9_]*(/new)?|r/[A-Za-z][A-Za-z0-9_]*/[A-Za-z0-9]+(/edit|/convert|/related/[A-Za-z][A-Za-z0-9_]*)?)(\?[^#]*)?$`)

func sessionReturn(route string) string {
	// URL.Query has already decoded the input once. Check that decoded value.
	if len(route) > 2048 || !strings.HasPrefix(route, "#/") || strings.Contains(route, "//") || strings.ContainsRune(route, '\\') || strings.ContainsFunc(route, unicode.IsControl) || !sessionRoutes.MatchString(route) {
		return "#/"
	}
	return route
}

func sessionSetCookie(w http.ResponseWriter, o Options, name, value, path string, maxAge int) {
	u, e := url.Parse(o.PublicURL)
	secure := e != nil || u.Scheme != "http" || !loopback(u.Hostname())
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

func handleSession(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	path := "/" + strings.TrimLeft(r.URL.Path, "/")
	switch path {
	case sessionPath + "/start":
		if method(w, r, "GET") {
			sessionStartHTTP(o, w, r)
		}
	case sessionRequestPath:
		if method(w, r, "GET") {
			sessionCallbackHTTP(s, o, w, r)
		}
	case sessionPath + "/token", sessionPath + "/logout":
		if !method(w, r, "POST") {
			return
		}
		origin, header := r.Header.Values("Origin"), r.Header.Values("X-SalesCompel-Session")
		if len(origin) != 1 || origin[0] != o.PublicURL || len(header) != 1 || header[0] != "1" {
			writeJSON(w, 403, map[string]string{"error": "forbidden"})
			return
		}
		if path == sessionPath+"/token" {
			sessionTokenHTTP(s, o, w, r)
		} else {
			sessionLogoutHTTP(s, o, w, r)
		}
	}
}

func sessionStartHTTP(o Options, w http.ResponseWriter, r *http.Request) {
	verifier, e := newSecret()
	if e != nil {
		writeError(w, e)
		return
	}
	state, e := newSecret()
	if e != nil {
		writeError(w, e)
		return
	}
	data := sessionRequestData{Verifier: verifier, State: state, Return: sessionReturn(r.URL.Query().Get("return")), Expires: o.now().Add(10 * time.Minute).Unix()}
	b, e := json.Marshal(data)
	if e != nil {
		writeError(w, e)
		return
	}
	mac := hmac.New(sha256.New, o.sessionRequestKey[:])
	_, _ = mac.Write(b)
	value := base64.RawURLEncoding.EncodeToString(b) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	sessionSetCookie(w, o, "sc_session_req", value, sessionRequestPath, 600)
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {WebClientID}, "redirect_uri": {o.PublicURL + sessionRequestPath}, "scope": {"api refresh_token"}, "state": {state}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}}
	http.Redirect(w, r, "/services/oauth2/authorize?"+q.Encode(), 302)
}

func sessionCallbackHTTP(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	sessionSetCookie(w, o, "sc_session_req", "", sessionRequestPath, -1)
	fail := func() { http.Redirect(w, r, o.PublicURL+"/#/signed-out?reason=signInFailed", http.StatusSeeOther) }
	c, e := r.Cookie("sc_session_req")
	if e != nil || len(c.Value) > 4096 {
		fail()
		return
	}
	payload, signature, ok := strings.Cut(c.Value, ".")
	if !ok {
		fail()
		return
	}
	b, e := base64.RawURLEncoding.DecodeString(payload)
	if e != nil {
		fail()
		return
	}
	gotMAC, e := base64.RawURLEncoding.DecodeString(signature)
	mac := hmac.New(sha256.New, o.sessionRequestKey[:])
	_, _ = mac.Write(b)
	// The handler key is ephemeral: a server restart mid-login requires signing in again.
	if e != nil || !hmac.Equal(gotMAC, mac.Sum(nil)) {
		fail()
		return
	}
	var data sessionRequestData
	if json.Unmarshal(b, &data) != nil || data.State == "" || data.Verifier == "" || o.now().Unix() >= data.Expires {
		fail()
		return
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(data.State)) != 1 {
		fail()
		return
	}
	if q.Has("error") {
		fail()
		return
	}
	if len(q["code"]) != 1 || q.Get("code") == "" {
		fail()
		return
	}
	tokens, e := s.RedeemCode(r.Context(), q.Get("code"), WebClientID, o.PublicURL+sessionRequestPath, data.Verifier, o.now(), o.ttl())
	if e != nil || tokens.Refresh == "" {
		fail()
		return
	}
	sessionSetCookie(w, o, "sc_session", tokens.Refresh, sessionPath, 0)
	http.Redirect(w, r, "/"+sessionReturn(data.Return), 302)
}

func sessionNoSession(o Options, w http.ResponseWriter) {
	sessionSetCookie(w, o, "sc_session", "", sessionPath, -1)
	writeJSON(w, 401, map[string]string{"error": "no_session"})
}

func sessionTokenError(o Options, w http.ResponseWriter, err error) {
	var grant *oauthError
	var api *APIError
	if (errors.As(err, &grant) && grant.Code == "invalid_grant") || (errors.As(err, &api) && api.Status == 401) {
		sessionNoSession(o, w)
		return
	}
	writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
}

func sessionTokenHTTP(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	c, e := r.Cookie("sc_session")
	if e != nil || c.Value == "" {
		sessionNoSession(o, w)
		return
	}
	tokens, e := s.RefreshAccess(r.Context(), c.Value, WebClientID, o.now(), o.ttl())
	if e != nil {
		sessionTokenError(o, w, e)
		return
	}
	p, e := s.AuthenticateAt(r.Context(), tokens.Access, o.now())
	if e != nil {
		sessionTokenError(o, w, e)
		return
	}
	var user sessionUser
	e = s.within(r.Context(), p, func(scoped *Store, p Principal) error {
		return scoped.tx.QueryRow(r.Context(), `SELECT id,name,username,language_locale_key,locale_sid_key,time_zone_sid_key FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND is_active`, p.Tenant, p.User).Scan(&user.ID, &user.Name, &user.Username, &user.Language, &user.Locale, &user.TimeZone)
	})
	if errors.Is(e, pgx.ErrNoRows) {
		sessionNoSession(o, w)
		return
	}
	if e != nil {
		sessionTokenError(o, w, e)
		return
	}
	writeJSON(w, 200, struct {
		AccessToken string      `json:"accessToken"`
		ExpiresIn   int64       `json:"expiresIn"`
		User        sessionUser `json:"user"`
	}{tokens.Access, int64(o.ttl().Seconds()), user})
}

func sessionLogoutHTTP(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie("sc_session"); e == nil && c.Value != "" {
		// Scope revocation to this first-party client's refresh tokens.
		i, e := s.Introspect(r.Context(), c.Value, WebClientID, o.now())
		if e != nil {
			writeError(w, e)
			return
		}
		if i.Active && i.TokenType == "refresh_token" {
			if e = s.RevokeToken(r.Context(), c.Value); e != nil && !errors.Is(e, errInvalidToken) {
				writeError(w, e)
				return
			}
		}
	}
	sessionSetCookie(w, o, "sc_session", "", sessionPath, -1)
	w.WriteHeader(204)
}
