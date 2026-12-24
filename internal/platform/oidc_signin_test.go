package platform

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/oidc"
	"salescompel/internal/oidc/oidctest"
)

const signInOrigin = "https://crm.example.com"

// signInFixture is one organization with a provider that matches by email.
type signInFixture struct {
	*testing.T
	writeFixture
	idp            *oidctest.Server
	provider, app  string
	username, mail string
	secret         string
	client         *oidc.Client
	now            time.Time
	runtime        *Store // when set, answers requests in place of the operator's store
}

func newSignInFixture(t *testing.T) *signInFixture {
	t.Helper()
	w := newWriteFixture(t)
	f := &signInFixture{T: t, writeFixture: w, idp: oidctest.New(t), secret: oidctest.Secret, client: oidc.NewClient(nil), now: w.now}
	random, e := newSecret()
	if e != nil {
		t.Fatal(e)
	}
	f.provider, f.mail = "p"+strings.ToLower(random[:16]), "ada."+strings.ToLower(random[:8])+"@example.com"
	if e = w.s.pool.QueryRow(t.Context(), "SELECT username FROM users WHERE id=$1", w.user).Scan(&f.username); e != nil {
		t.Fatal(e)
	}
	f.app = f.newApp(w.tenant)
	f.set("email", true)
	f.link(f.username, strings.ToUpper(f.mail))
	f.idp.Claims["email"], f.idp.Claims["email_verified"] = f.mail, true
	return f
}

func (f *signInFixture) newApp(tenant string) string {
	f.T.Helper()
	id, _, e := f.s.CreateApp(f.Context(), AppInput{Tenant: tenant, Name: "sign-in", Grants: []string{"authorization_code"}, Scopes: []string{"api"}, RedirectURIs: []string{"https://callback.example.com"}}, f.now)
	if e != nil {
		f.Fatal(e)
	}
	return id
}

func (f *signInFixture) set(match string, active bool) {
	f.T.Helper()
	e := f.s.SetAuthProvider(f.Context(), AuthProvider{Name: f.provider, Tenant: f.tenant, Label: "Made <up>", Issuer: f.idp.URL, ClientID: oidctest.ClientID, Match: match})
	if e == nil {
		e = f.s.EnableAuthProvider(f.Context(), f.tenant, f.provider, active)
	}
	if e != nil {
		f.Fatal(e)
	}
}

func (f *signInFixture) link(username, id string) {
	f.T.Helper()
	if e := f.s.SetFederationID(f.Context(), username, id); e != nil {
		f.Fatal(e)
	}
}

func (f *signInFixture) handler() http.Handler {
	s := f.s
	if f.runtime != nil {
		s = f.runtime
	}
	return NewHandlerWithOptions(s, "", Options{PublicURL: signInOrigin, Now: func() time.Time { return f.now }, OIDC: f.client,
		AuthSecret: func(name string) string {
			if strings.HasPrefix(name, f.provider) {
				return f.secret
			}
			return ""
		}})
}

// browser keeps cookies by name and sends them where their path allows.
type browser struct {
	f       *signInFixture
	cookies map[string]*http.Cookie
}

func (f *signInFixture) browser() *browser { return &browser{f, map[string]*http.Cookie{}} }

func (b *browser) do(method, target string, form url.Values) *httptest.ResponseRecorder {
	b.f.T.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", signInOrigin)
	}
	for _, c := range b.cookies {
		if strings.HasPrefix(r.URL.Path, c.Path) {
			r.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	b.f.handler().ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return w
}

func (b *browser) open(app string) (id string, page *httptest.ResponseRecorder) {
	b.f.T.Helper()
	page = b.do("GET", "/services/oauth2/authorize?"+authQuery(app).Encode(), nil)
	return authID(b.f.T, page), page
}

func (b *browser) press(id string) *httptest.ResponseRecorder {
	b.f.T.Helper()
	return b.do("POST", "/services/oauth2/authorize", url.Values{"request_id": {id}, "provider": {b.f.provider}})
}

// away goes to the provider, signs in there and returns the callback.
func (b *browser) away(app string) *url.URL {
	b.f.T.Helper()
	id, _ := b.open(app)
	w := b.press(id)
	if w.Code != 303 {
		b.f.Fatal(w.Code, w.Body.String())
	}
	return b.f.idp.Approve(b.f.T, w.Header().Get("Location"))
}

func (b *browser) back(u *url.URL) *httptest.ResponseRecorder {
	b.f.T.Helper()
	if got := u.Scheme + "://" + u.Host; got != signInOrigin {
		b.f.Fatal(got)
	}
	return b.do("GET", u.RequestURI(), nil)
}

func (f *signInFixture) codes() int {
	f.T.Helper()
	return f.setupCount("SELECT count(*) FROM oauth_codes c JOIN users u ON u.id=c.user_id WHERE u.tenant_id=$1")
}

func (f *signInFixture) wantRefused(w *httptest.ResponseRecorder, before int) {
	f.T.Helper()
	if w.Code != 400 || w.Header().Get("Location") != "" || !strings.Contains(w.Body.String(), `role="alert"`) || f.codes() != before {
		f.Fatalf("%d %v, codes %d before %d\n%s", w.Code, w.Header(), f.codes(), before, w.Body.String())
	}
	if strings.Contains(w.Body.String(), f.mail) || strings.Contains(w.Body.String(), f.username) {
		f.Fatal("the page names the person")
	}
}

func TestProviderSignIn(t *testing.T) {
	f := newSignInFixture(t)
	b := f.browser()
	id, page := b.open(f.app)
	if !strings.Contains(page.Body.String(), "Sign in with Made &lt;up&gt;") {
		t.Fatal(page.Body.String())
	}
	w := b.press(id)
	if w.Code != 303 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Header())
	}
	var c *http.Cookie
	for _, v := range w.Result().Cookies() {
		c = v
	}
	if c == nil || c.SameSite != http.SameSiteLaxMode || !c.HttpOnly || !c.Secure || c.Path != "/services/authcallback/"+f.provider || c.MaxAge != 600 {
		t.Fatalf("callback cookie %+v", c)
	}
	callback := f.idp.Approve(t, w.Header().Get("Location"))
	w = b.back(callback)
	v := location(t, w)
	if w.Code != 302 || v.Get("code") == "" || v.Get("state") != authQuery(f.app).Get("state") {
		t.Fatal(w.Code, v, w.Body.String())
	}
	tokens, e := f.s.RedeemCode(t.Context(), v.Get("code"), f.app, "https://callback.example.com", "", f.now, time.Hour)
	if e != nil || tokens.User.ID != f.user {
		t.Fatalf("%+v %v", tokens.User, e)
	}
	// Back and reload find nothing to use again.
	before := f.codes()
	f.wantRefused(b.back(callback), before)

	// The web app's own Strict cookie is not sent on a redirect that another
	// site began, so its callback is reached from a page of ours.
	web := url.Values{"client_id": {WebClientID}, "redirect_uri": {signInOrigin + sessionRequestPath}, "response_type": {"code"}, "state": {"s"},
		"code_challenge_method": {"S256"}, "code_challenge": {strings.Repeat("A", 43)}, "scope": {"api refresh_token"}}
	page = b.do("GET", "/services/oauth2/authorize?"+web.Encode(), nil)
	w = b.press(authID(t, page))
	w = b.back(f.idp.Approve(t, w.Header().Get("Location")))
	refresh, found := strings.CutPrefix(w.Header().Get("Refresh"), "0; url="+signInOrigin+sessionRequestPath+"?")
	if q, _ := url.ParseQuery(refresh); w.Code != 200 || !found || q.Get("code") == "" || q.Get("state") != "s" || w.Header().Get("Location") != "" || !strings.Contains(w.Body.String(), `href="`+signInOrigin+sessionRequestPath) {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}

	// By sub, which is compared exactly.
	f.set("sub", true)
	f.link(f.username, "Subject-1")
	f.idp.Claims["sub"] = "Subject-1"
	if w = b.back(b.away(f.app)); w.Code != 302 {
		t.Fatal(w.Code, w.Body.String())
	}
	f.idp.Claims["sub"] = "subject-1"
	f.wantRefused(b.back(b.away(f.app)), f.codes())
}

func TestProviderSignInRefused(t *testing.T) {
	f := newSignInFixture(t)
	other := newWriteFixture(t)
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, e := f.s.pool.Exec(context.Background(), statement, args...); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct {
		name string
		away func() // after the person left for the provider
		edit func(u *url.URL, b *browser)
	}{
		{"unknown Federation ID", func() { f.link(f.username, "someone@example.com") }, nil},
		{"no Federation ID", func() { f.link(f.username, "") }, nil},
		{"the user is in another organization", func() {
			f.link(f.username, "")
			exec("UPDATE sc_setup.users SET federation_identifier=$2 WHERE tenant_id=$1 AND id=$3", other.tenant, f.mail, other.user)
		}, nil},
		{"deactivated by the operator", func() { exec("UPDATE users SET active=false WHERE id=$1", f.user) }, nil},
		{"inactive", func() { exec("UPDATE sc_setup.users SET is_active=false WHERE id=$1", f.user) }, nil},
		{"disabled provider", func() { f.set("email", false) }, nil},
		{"provider without a secret", func() { f.secret = "" }, nil},
		{"disabled app", func() { exec("UPDATE oauth_apps SET active=false WHERE client_id=$1", f.app) }, nil},
		{"expired", func() { f.now = f.now.Add(11 * time.Minute) }, nil},
		{"a letter that only looks the same", func() {
			f.link(f.username, "ada@big.example")
			f.idp.Claims["email"] = "ada@b\u0130g.example"
		}, nil},
		{"unverified", func() { f.idp.Claims["email_verified"] = false }, nil},
		{"no cookie", nil, func(_ *url.URL, b *browser) { clear(b.cookies) }},
		{"another browser's cookie", nil, func(_ *url.URL, b *browser) {
			for _, c := range b.cookies {
				c.Value = strings.Repeat("0", len(c.Value))
			}
		}},
		{"wrong state", nil, func(u *url.URL, _ *browser) { q := u.Query(); q.Set("state", "x"); u.RawQuery = q.Encode() }},
		{"no state", nil, func(u *url.URL, _ *browser) { q := u.Query(); q.Del("state"); u.RawQuery = q.Encode() }},
		{"two codes", nil, func(u *url.URL, _ *browser) { u.RawQuery += "&code=x" }},
		{"wrong code", nil, func(u *url.URL, _ *browser) { q := u.Query(); q.Set("code", "x"); u.RawQuery = q.Encode() }},
		{"the provider says no", nil, func(u *url.URL, _ *browser) {
			q := u.Query()
			q.Del("code")
			q.Set("error", "access_denied")
			u.RawQuery = q.Encode()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outer, now := f.T, f.now
			f.T = t
			defer func() {
				f.T, f.now, f.secret = outer, now, oidctest.Secret
				f.idp.Claims["email"], f.idp.Claims["email_verified"] = f.mail, true
				exec("UPDATE users SET active=true WHERE id=$1", f.user)
				exec("UPDATE sc_setup.users SET is_active=true WHERE id=$1", f.user)
				exec("UPDATE oauth_apps SET active=true WHERE client_id=$1", f.app)
				exec("UPDATE sc_setup.users SET federation_identifier=NULL WHERE tenant_id=$1", other.tenant)
				f.set("email", true)
				f.link(f.username, f.mail)
			}()
			b, before := f.browser(), f.codes()
			u := b.away(f.app)
			if tc.away != nil {
				tc.away()
			}
			if tc.edit != nil {
				tc.edit(u, b)
			}
			f.wantRefused(b.back(u), before)
		})
	}
	// Nothing above broke the fixture: a good sign-in still works.
	b := f.browser()
	if w := b.back(b.away(f.app)); w.Code != 302 {
		t.Fatal(w.Code, w.Body.String())
	}
	// An app of another organization offers no button and takes no press.
	app := f.newApp(other.tenant)
	id, page := b.open(app)
	if strings.Contains(page.Body.String(), "Made &lt;up&gt;") {
		t.Fatal("button for another organization's app")
	}
	if w := b.press(id); w.Code == 303 {
		t.Fatal(w.Header())
	}
}

// An answer sent to another provider, or with another state, takes nothing:
// the request it stole from can still be finished.
func TestSignInAnswerMixedUp(t *testing.T) {
	f := newSignInFixture(t)
	second := AuthProvider{Name: f.provider + "b", Tenant: f.tenant, Label: "Second", Issuer: f.idp.URL, ClientID: oidctest.ClientID, Match: "email"}
	if e := f.s.SetAuthProvider(t.Context(), second); e != nil {
		t.Fatal(e)
	}
	for name, edit := range map[string]func(u *url.URL, b *browser){
		"another provider": func(u *url.URL, _ *browser) { u.Path = AuthCallbackPath + second.Name },
		"another state": func(u *url.URL, b *browser) {
			q := u.Query()
			c := *b.cookies[callbackCookie(q.Get("state"))]
			c.Name = callbackCookie("x")
			b.cookies[c.Name] = &c
			q.Set("state", "x")
			u.RawQuery = q.Encode()
		},
	} {
		b := f.browser()
		right := b.away(f.app)
		wrong := *right
		edit(&wrong, b)
		f.wantRefused(b.back(&wrong), f.codes())
		if w := b.back(right); w.Code != 302 || location(t, w).Get("code") == "" {
			t.Fatalf("%s: the request is gone: %d", name, w.Code)
		}
	}
}

func TestSignInTwoTabs(t *testing.T) {
	f := newSignInFixture(t)
	b := f.browser()
	one := b.away(f.app)
	two := b.away(f.app)
	for name, u := range map[string]*url.URL{"one": one, "two": two} {
		if w := b.back(u); w.Code != 302 || location(t, w).Get("code") == "" {
			t.Fatalf("tab %s: %d %s", name, w.Code, w.Body.String())
		}
	}
}

func TestPasswordWithoutProvider(t *testing.T) {
	f := newSignInFixture(t)
	password := func(b *browser, id string) {
		t.Helper()
		w := b.do("POST", "/services/oauth2/authorize", url.Values{"request_id": {id}, "username": {f.username}, "password": {"long-password"}, "decision": {"allow"}})
		if w.Code != 303 || location(t, w).Get("code") == "" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	// The provider is down: the form stays, and the password works.
	f.idp.Handler = func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(503); return true }
	b := f.browser()
	id, _ := b.open(f.app)
	w := b.press(id)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `role="alert"`) || authID(t, w) != id {
		t.Fatal(w.Code, w.Body.String())
	}
	password(b, id)
	// Its secret is missing: no button.
	f.secret = ""
	id, page := b.open(f.app)
	if strings.Contains(page.Body.String(), `name="provider"`) {
		t.Fatal(page.Body.String())
	}
	password(b, id)
}

func TestSignInLog(t *testing.T) {
	f := newSignInFixture(t)
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	b := f.browser()
	f.link(f.username, "")
	u := b.away(f.app)
	b.back(u)
	f.idp.Claims["email_verified"] = false
	v := b.away(f.app)
	b.back(v)
	got := out.String()
	if !strings.Contains(got, "sign-in with "+f.provider+" refused: no active user") || !strings.Contains(got, string(oidc.ReasonUnverified)) {
		t.Fatal(got)
	}
	for _, private := range []string{f.mail, f.username, f.secret, u.Query().Get("code"), v.Query().Get("state")} {
		if strings.Contains(got, private) {
			t.Fatalf("the log holds %q: %s", private, got)
		}
	}
}

// The server has the restricted logins, not the operator's.
func TestProviderSignInWithRuntimeLogins(t *testing.T) {
	f := newSignInFixture(t)
	s, e := OpenRuntime(t.Context(), StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	f.runtime = s
	b := f.browser()
	if w := b.back(b.away(f.app)); w.Code != 302 || location(t, w).Get("code") == "" {
		t.Fatal(w.Code, w.Body.String())
	}
}
