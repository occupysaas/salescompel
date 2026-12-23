package platform

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/language"
	"salescompel/locales"
)

//go:embed oauth_page.html
var oauthPageHTML string

//go:embed oauth_page.css
var oauthPageCSS string
var oauthPageTemplate = template.Must(template.New("oauth").Parse(oauthPageHTML))

const authCookie = "salescompel_oauth_request"

// maxAuthState is the longest state, in characters, that authorize takes:
// it is stored for ten minutes for a caller who has not signed in.
const maxAuthState = 2048

type AuthRequest struct{ ClientID, RedirectURI, Scope, State, Challenge string }

func (s *Store) SaveAuthRequest(ctx context.Context, in AuthRequest, now time.Time) (id, binding string, err error) {
	id, err = newSecret()
	if err != nil {
		return
	}
	binding, err = newSecret()
	if err != nil {
		return
	}
	tx, e := s.authPool().Begin(ctx)
	if e != nil {
		return "", "", e
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "DELETE FROM oauth_requests WHERE expires_at<=$1", now); err != nil {
		return
	}
	_, err = tx.Exec(ctx, "INSERT INTO oauth_requests AS r (request_hash,client_id,redirect_uri,scope,state,code_challenge,cookie_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", digest(id), in.ClientID, in.RedirectURI, in.Scope, in.State, in.Challenge, digest(binding), now.Add(10*time.Minute))
	if err != nil {
		return
	}
	err = tx.Commit(ctx)
	return
}
func (s *Store) LoadAuthRequest(ctx context.Context, id, binding string, now time.Time) (AuthRequest, error) {
	var in AuthRequest
	if id == "" || binding == "" {
		return in, grantError("invalid_request")
	}
	err := s.authPool().QueryRow(ctx, "SELECT client_id,redirect_uri,scope,state,code_challenge FROM oauth_requests WHERE request_hash=$1 AND cookie_hash=$2 AND expires_at>$3", digest(id), digest(binding), now).Scan(&in.ClientID, &in.RedirectURI, &in.Scope, &in.State, &in.Challenge)
	if err != nil {
		return AuthRequest{}, grantError("invalid_request")
	}
	return in, nil
}
func (s *Store) DeleteAuthRequest(ctx context.Context, id string) error {
	tag, err := s.authPool().Exec(ctx, "DELETE FROM oauth_requests WHERE request_hash=$1", digest(id))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return grantError("invalid_request")
	}
	return nil
}

var oauthCatalogs = sync.OnceValues(func() (language.Matcher, []oauthCatalog) {
	var registry struct{ Languages []oauthCatalog }
	if err := json.Unmarshal(locales.Registry, &registry); err != nil {
		panic(err)
	}
	tags := make([]language.Tag, len(registry.Languages))
	for i, c := range registry.Languages {
		tags[i] = language.MustParse(c.BCP47)
		data, err := locales.Messages.ReadFile("messages/" + c.Code + ".json")
		if err != nil {
			panic(err)
		}
		if err := json.Unmarshal(data, &registry.Languages[i].messages); err != nil {
			panic(err)
		}
	}
	return language.NewMatcher(tags), registry.Languages
})

type oauthCatalog struct {
	Code, BCP47, Direction string
	messages               map[string]string
}

func oauthMessages(header string) (map[string]string, string, string) {
	matcher, catalogs := oauthCatalogs()
	tags, _, err := language.ParseAcceptLanguage(header)
	if err != nil {
		tags = nil
	}
	_, i, confidence := matcher.Match(tags...)
	if confidence == language.No {
		i = slices.IndexFunc(catalogs, func(c oauthCatalog) bool { return c.Code == "en_US" })
	}
	c := catalogs[i]
	return c.messages, c.BCP47, c.Direction
}

type oauthPageData struct {
	M                         map[string]string
	Lang, Dir, App, ID, Error string
	Scopes                    []string
	Providers                 []providerButton
	Next                      string // where a finished sign-in goes on
}

type providerButton struct{ Name, Text string }

func renderOAuthPage(w http.ResponseWriter, r *http.Request, status int, app, id, scope, errKey string, providers ...AuthProvider) {
	m, lang, dir := oauthMessages(r.Header.Get("Accept-Language"))
	d := oauthPageData{M: m, Lang: lang, Dir: dir, App: app, ID: id}
	if errKey != "" {
		d.Error = m[errKey]
	}
	for _, s := range strings.Fields(scope) {
		d.Scopes = append(d.Scopes, m["oauth.scope."+s])
	}
	for _, p := range providers {
		d.Providers = append(d.Providers, providerButton{p.Name, strings.ReplaceAll(m["oauth.provider"], "{provider}", p.Label)})
	}
	writeOAuthPage(w, status, d)
}

// renderSignedIn is the page between a provider's answer and the web app.
func renderSignedIn(w http.ResponseWriter, r *http.Request, next string) {
	m, lang, dir := oauthMessages(r.Header.Get("Accept-Language"))
	writeOAuthPage(w, 200, oauthPageData{M: m, Lang: lang, Dir: dir, Next: next})
}

func writeOAuthPage(w http.ResponseWriter, status int, d oauthPageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", d.Lang)
	w.Header().Set("Referrer-Policy", "same-origin")
	w.WriteHeader(status)
	_ = oauthPageTemplate.Execute(w, d)
}

// oauthTarget is the application's address with the answer to its request.
func oauthTarget(in AuthRequest, key, value string) (string, error) {
	u, e := url.Parse(in.RedirectURI)
	if e != nil {
		return "", e
	}
	q := u.Query()
	q.Set(key, value)
	q.Set("state", in.State)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
func oauthRedirect(w http.ResponseWriter, r *http.Request, in AuthRequest, key, value string) {
	to, e := oauthTarget(in, key, value)
	if e != nil {
		renderOAuthPage(w, r, 400, "", "", "", "oauth.invalid")
		return
	}
	status := 302
	if r.Method == "POST" {
		status = 303
	}
	http.Redirect(w, r, to, status)
}
func handleAuthorizeCSS(_ *Store, _ Options, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET", "HEAD") {
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	if r.Method != "HEAD" {
		if _, wErr := w.Write([]byte(oauthPageCSS)); wErr != nil {
			return
		}
	}
}
func handleAuthorize(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	fail := func() { renderOAuthPage(w, r, 400, "", "", "", "oauth.invalid") }
	if r.Method == "POST" {
		if origin, ok := r.Header["Origin"]; ok && (len(origin) != 1 || origin[0] != o.PublicURL) {
			fail()
			return
		}
		if site, ok := r.Header["Sec-Fetch-Site"]; ok && (len(site) != 1 || site[0] != "same-origin") {
			fail()
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		v, ok := parseOAuthForm(w, r)
		if !ok {
			fail()
			return
		}
		cookie, e := r.Cookie(authCookie)
		if e != nil {
			fail()
			return
		}
		in, e := s.LoadAuthRequest(r.Context(), v.Get("request_id"), cookie.Value, o.now())
		if e != nil {
			fail()
			return
		}
		app, e := o.lookupApp(r.Context(), s, in.ClientID)
		if e != nil || !app.Active || !slices.Contains(app.RedirectURIs, in.RedirectURI) || !slices.Contains(app.Grants, "authorization_code") {
			fail()
			return
		}
		if v.Has("provider") {
			startProvider(s, o, w, r, app, in, v.Get("request_id"), v.Get("provider"))
			return
		}
		if v.Get("decision") == "deny" {
			if s.DeleteAuthRequest(r.Context(), v.Get("request_id")) != nil {
				fail()
				return
			}
			oauthRedirect(w, r, in, "error", "access_denied")
			return
		}
		if v.Get("decision") != "allow" {
			fail()
			return
		}
		u, e := s.VerifyLogin(r.Context(), v.Get("username"), v.Get("password"), o.now())
		if e != nil || (app.Tenant != "" && u.Tenant != app.Tenant) {
			renderOAuthPage(w, r, 200, app.Name, v.Get("request_id"), in.Scope, "oauth.failure", o.signInProviders(r.Context(), s, app)...)
			return
		}
		// Claim the pending request atomically. Losing concurrent POSTs cannot issue a code.
		if s.DeleteAuthRequest(r.Context(), v.Get("request_id")) != nil {
			fail()
			return
		}
		code, e := s.IssueCode(r.Context(), CodeInput{ClientID: in.ClientID, UserID: u.ID, RedirectURI: in.RedirectURI, Scope: in.Scope, Challenge: in.Challenge, loginVersion: &u.authVersion}, o.now())
		if e != nil {
			renderOAuthPage(w, r, 400, app.Name, "", "", "oauth.issueFailed")
			return
		}
		oauthRedirect(w, r, in, "code", code)
		return
	}
	if r.Method != "GET" {
		method(w, r, "GET", "POST")
		return
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		fail()
		return
	}
	for _, v := range q {
		if len(v) != 1 {
			fail()
			return
		}
	}
	app, e := o.lookupApp(r.Context(), s, q.Get("client_id"))
	if e != nil || !app.Active || !slices.Contains(app.RedirectURIs, q.Get("redirect_uri")) {
		fail()
		return
	}
	in := AuthRequest{ClientID: app.ClientID, RedirectURI: q.Get("redirect_uri"), State: q.Get("state"), Challenge: q.Get("code_challenge"), Scope: strings.Join(app.Scopes, " ")}
	reject := func(code string) { oauthRedirect(w, r, in, "error", code) }
	if utf8.RuneCountInString(in.State) > maxAuthState {
		reject("invalid_request")
		return
	}
	if q.Get("response_type") != "code" {
		reject("unsupported_response_type")
		return
	}
	if !slices.Contains(app.Grants, "authorization_code") {
		reject("unauthorized_client")
		return
	}
	if q.Get("code_challenge_method") != "" && q.Get("code_challenge_method") != "S256" {
		reject("invalid_request")
		return
	}
	if in.Challenge != "" {
		b, err := base64.RawURLEncoding.DecodeString(in.Challenge)
		if err != nil || len(b) != 32 || base64.RawURLEncoding.EncodeToString(b) != in.Challenge {
			reject("invalid_request")
			return
		}
	} else if app.Public || q.Get("code_challenge_method") != "" {
		reject("invalid_request")
		return
	}
	if q.Has("scope") {
		var scopes []string // each once: a repeated scope adds nothing but length
		for _, scope := range strings.Fields(q.Get("scope")) {
			if !slices.Contains(app.Scopes, scope) {
				reject("invalid_scope")
				return
			}
			if !slices.Contains(scopes, scope) {
				scopes = append(scopes, scope)
			}
		}
		in.Scope = strings.Join(scopes, " ")
	}
	if slices.Contains(strings.Fields(q.Get("prompt")), "none") {
		reject("login_required")
		return
	}
	id, binding, e := s.SaveAuthRequest(r.Context(), in, o.now())
	if e != nil {
		if !errors.Is(e, context.Canceled) {
			fail()
		}
		return
	}
	http.SetCookie(w, &http.Cookie{Name: authCookie, Value: binding, Path: "/services/oauth2/authorize", MaxAge: 600, HttpOnly: true, Secure: strings.HasPrefix(o.PublicURL, "https://"), SameSite: http.SameSiteStrictMode})
	renderOAuthPage(w, r, 200, app.Name, id, in.Scope, "", o.signInProviders(r.Context(), s, app)...)
}
