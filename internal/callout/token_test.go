// Tests of OAuth client-credentials tokens: both variants against a token
// endpoint on 127.0.0.1, the cache (Review Focus 8 and 13), expiry with an
// injected clock, refresh on 401 and on an AdditionalRefreshStatusCode, and
// token failures that never echo the response or a secret. No database, no
// sleeps.
package callout

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	variantBody  = "ClientCredentialsClientSecret"
	variantBasic = "ClientCredentialsClientSecretBasic"
	// bodyMarker stands for a token endpoint's answer.
	bodyMarker = "TokenBody-marker-9F"
	// clientSecret holds characters that the Basic variant must form-encode.
	clientSecret = "s:e c+r%t/" + secretMarker
)

// tokenServer answers the client-credentials grant. Each grant gets the
// token "tok-<label>-<n>", label naming the client secret it received;
// a request that breaks the variant's rules counts as bad.
type tokenServer struct {
	*testServer
	mu      sync.Mutex
	hits    int
	bad     int
	labels  map[string]string // client secret → label
	expires string            // raw JSON of expires_in, "" for none
}

func startTokenServer(t *testing.T, labels map[string]string) *tokenServer {
	t.Helper()
	ts := &tokenServer{labels: labels}
	ts.testServer = startServer(t, http.HandlerFunc(ts.serve), true)
	return ts
}

func (ts *tokenServer) serve(w http.ResponseWriter, r *http.Request) {
	ts.mu.Lock()
	ts.hits++
	n, expires := ts.hits, ts.expires
	ts.mu.Unlock()
	switch r.URL.Path {
	case "/big":
		big := `{"access_token":"` + bodyMarker + strings.Repeat("x", tokenResponseLimit) + `"}`
		w.Write([]byte(big))
		return
	case "/500":
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"` + bodyMarker + `"}`))
		return
	case "/badjson":
		w.Write([]byte(bodyMarker))
		return
	case "/mac":
		w.Write([]byte(`{"access_token":"` + bodyMarker + `","token_type":"mac"}`))
		return
	case "/crlf":
		w.Write([]byte(`{"access_token":"` + bodyMarker + `\r\nX-Evil: 1"}`))
		return
	case "/space":
		w.Write([]byte(`{"access_token":"` + bodyMarker + ` x"}`))
		return
	case "/empty":
		w.Write([]byte(`{"access_token":"","note":"` + bodyMarker + `"}`))
		return
	case "/badexpiry":
		w.Write([]byte(`{"access_token":"` + bodyMarker + `","expires_in":"soon"}`))
		return
	}
	variant := r.URL.Query().Get("variant")
	ok := r.Method == http.MethodPost && r.Header.Get("Content-Type") == "application/x-www-form-urlencoded" && r.ParseForm() == nil &&
		r.PostForm.Get("grant_type") == "client_credentials"
	var id, secret string
	switch variant {
	case variantBody:
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		ok = ok && r.Header.Get("Authorization") == ""
	case variantBasic:
		user, pass, basicOK := r.BasicAuth()
		var err1, err2 error
		id, err1 = url.QueryUnescape(user)
		secret, err2 = url.QueryUnescape(pass)
		ok = ok && basicOK && err1 == nil && err2 == nil && !r.PostForm.Has("client_secret") && !r.PostForm.Has("client_id")
	default:
		ok = false
	}
	label, known := ts.labels[secret]
	if !ok || !known || id != "client-1" {
		ts.mu.Lock()
		ts.bad++
		ts.mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	answer := `{"access_token":"tok-` + label + "-" + strconv.Itoa(n) + `","token_type":"bearer"`
	if expires != "" {
		answer += `,"expires_in":` + expires
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(answer + "}"))
}

func (ts *tokenServer) counts() (hits, bad int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.hits, ts.bad
}

// oauthCred is the Oauth credential Api with generation on, its token URL on
// ts with the variant in the query so the server knows what to check.
func oauthCred(api string, ts *tokenServer, path, variant, secret string) *Loaded {
	l := secured(api, protoOauth, sec("ClientId", "client-1"), sec("ClientSecret", secret))
	l.Secrets[1].ID = "0XS000000000002AAA"
	l.Named.GenerateAuthorizationHeader = true
	l.External.Parameters = []Parameter{
		{Type: paramProviderURL, Name: "AuthProviderUrl", Value: ts.URL + path + "?variant=" + variant},
		{Type: paramVariant, Name: "AuthProtocolVariant", Value: variant},
	}
	return l
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func bearer(e *echoServer) string { return e.last().header.Get("Authorization") }

func TestOauthVariants(t *testing.T) {
	t.Parallel()
	for _, variant := range []string{variantBody, variantBasic} {
		api := startEcho(t)
		ts := startTokenServer(t, map[string]string{clientSecret: "A"})
		src := newSource("t1", oauthCred(api.URL, ts, "/token", variant, clientSecret))
		r := newRuntime(t, src, api.testServer, ts.testServer)
		for i := 0; i < 2; i++ {
			if _, err := doCall(t, r, Call{}); err != nil || markerIn(err, secretMarker) {
				t.Fatalf("%s call %d: %s", variant, i, kindOf(err))
			}
			if bearer(api) != "Bearer tok-A-1" {
				t.Errorf("%s call %d: Authorization differs from the first token", variant, i)
			}
		}
		if hits, bad := ts.counts(); hits != 1 || bad != 0 {
			t.Errorf("%s: token endpoint hit %d times, %d bad requests; want 1 and 0", variant, hits, bad)
		}
		if !src.allCleared() {
			t.Errorf("%s: a secret was not cleared", variant)
		}
	}
}

// TestTokenCacheKeyedByTenant: two tenants with the same credential and
// principal ids and names but different secrets get different tokens
// (Review Focus 8).
func TestTokenCacheKeyedByTenant(t *testing.T) {
	t.Parallel()
	api := startEcho(t)
	secretB := "other-" + secretMarker
	ts := startTokenServer(t, map[string]string{clientSecret: "A", secretB: "B"})
	src := &fakeSource{tenants: map[string]*Loaded{
		"t1": oauthCred(api.URL, ts, "/token", variantBody, clientSecret),
		"t2": oauthCred(api.URL, ts, "/token", variantBody, secretB),
	}}
	r := newRuntime(t, src, api.testServer, ts.testServer)
	for _, step := range []struct{ tenant, want string }{{"t1", "Bearer tok-A-1"}, {"t2", "Bearer tok-B-2"}, {"t1", "Bearer tok-A-1"}, {"t2", "Bearer tok-B-2"}} {
		if _, err := doCall(t, r, Call{Tenant: step.tenant}); err != nil {
			t.Fatalf("%s: %s", step.tenant, kindOf(err))
		}
		if bearer(api) != step.want {
			t.Errorf("%s: Authorization differs from the tenant's token", step.tenant)
		}
	}
	if hits, _ := ts.counts(); hits != 2 {
		t.Errorf("token endpoint hit %d times, want 2", hits)
	}
}

// TestTokenCacheAfterSecretRowChange: a changed secret row, or a changed
// revision, makes the next callout fetch a new token (Review Focus 13).
func TestTokenCacheAfterSecretRowChange(t *testing.T) {
	t.Parallel()
	api := startEcho(t)
	ts := startTokenServer(t, map[string]string{clientSecret: "A"})
	src := newSource("t1", oauthCred(api.URL, ts, "/token", variantBody, clientSecret))
	r := newRuntime(t, src, api.testServer, ts.testServer)
	steps := []struct {
		what   string
		change func(*Loaded)
		hits   int
	}{
		{"first callout", func(*Loaded) {}, 1},
		{"nothing changed", func(*Loaded) {}, 1},
		{"secret changed_at", func(l *Loaded) { l.Secrets[1].ChangedAt = l.Secrets[1].ChangedAt.Add(time.Microsecond) }, 2},
		{"nothing changed again", func(*Loaded) {}, 2},
		{"secret row replaced", func(l *Loaded) { l.Secrets[1].ID = "0XS000000000003AAA" }, 3},
		{"External Credential revision", func(l *Loaded) { l.External.Revision++ }, 4},
		{"Named Credential revision", func(l *Loaded) { l.Named.Revision++ }, 5},
		{"a secret added", func(l *Loaded) { l.Secrets = append(l.Secrets, sec("Extra", "x")) }, 6},
		{"unchanged at last", func(*Loaded) {}, 6},
	}
	for _, s := range steps {
		src.change("t1", s.change)
		if _, err := doCall(t, r, Call{}); err != nil {
			t.Fatalf("%s: %s", s.what, kindOf(err))
		}
		if hits, _ := ts.counts(); hits != s.hits {
			t.Errorf("%s: token endpoint hit %d times, want %d", s.what, hits, s.hits)
		}
		if bearer(api) != "Bearer tok-A-"+strconv.Itoa(s.hits) {
			t.Errorf("%s: Authorization differs from the latest token", s.what)
		}
	}
}

func TestTokenExpiry(t *testing.T) {
	t.Parallel()
	api := startEcho(t)
	ts := startTokenServer(t, map[string]string{clientSecret: "A"})
	ts.mu.Lock()
	ts.expires = "120"
	ts.mu.Unlock()
	src := newSource("t1", oauthCred(api.URL, ts, "/token", variantBasic, clientSecret))
	clock := &fakeClock{now: time.Unix(1800000000, 0)}
	r := newRuntime(t, src, api.testServer, ts.testServer)
	r.Now = clock.Now
	for _, s := range []struct {
		advance time.Duration
		hits    int
	}{{0, 1}, {89 * time.Second, 1}, {2 * time.Second, 2}, {88 * time.Second, 2}, {time.Second, 2}, {time.Second, 3}} {
		clock.advance(s.advance)
		if _, err := doCall(t, r, Call{}); err != nil {
			t.Fatalf("callout: %s", kindOf(err))
		}
		if hits, _ := ts.counts(); hits != s.hits {
			t.Errorf("after %v: token endpoint hit %d times, want %d", s.advance, hits, s.hits)
		}
	}
	// A token that lives 30 seconds or less is used once.
	ts.mu.Lock()
	ts.expires = "30"
	ts.mu.Unlock()
	src.change("t1", func(l *Loaded) { l.External.Revision++ })
	for want := 4; want <= 5; want++ {
		if _, err := doCall(t, r, Call{}); err != nil {
			t.Fatalf("callout: %s", kindOf(err))
		}
		if hits, _ := ts.counts(); hits != want {
			t.Errorf("short-lived token: token endpoint hit %d times, want %d", hits, want)
		}
	}
	// Zero or a negative expires_in is used once and never cached, however
	// large the negative value.
	for _, expires := range []string{"0", "-1e10"} {
		ts.mu.Lock()
		ts.expires = expires
		ts.mu.Unlock()
		src.change("t1", func(l *Loaded) { l.External.Revision++ })
		before, _ := ts.counts()
		for n := 1; n <= 2; n++ {
			if _, err := doCall(t, r, Call{}); err != nil {
				t.Fatalf("expires_in %s: callout: %s", expires, kindOf(err))
			}
			if hits, _ := ts.counts(); hits != before+n {
				t.Errorf("expires_in %s, callout %d: token endpoint hit %d times, want %d", expires, n, hits-before, n)
			}
		}
	}
}

func TestTokenRefresh(t *testing.T) {
	t.Parallel()
	ts := startTokenServer(t, map[string]string{clientSecret: "A"})
	run := func(status func(int) int, codes ...string) (*Response, *echoServer) {
		t.Helper()
		api := startEcho(t)
		api.setStatus(status)
		l := oauthCred(api.URL, ts, "/token", variantBody, clientSecret)
		for _, c := range codes {
			l.External.Parameters = append(l.External.Parameters, Parameter{Type: paramRefreshStatus, Name: "Code" + c, Value: c})
		}
		src := newSource("t1", l)
		resp, err := doCall(t, newRuntime(t, src, api.testServer, ts.testServer), Call{Method: http.MethodPost, Body: []byte("b")})
		if err != nil {
			t.Fatalf("callout: %s", kindOf(err))
		}
		if !src.allCleared() {
			t.Error("a secret was not cleared")
		}
		return resp, api
	}
	tokenHits := func() int { h, _ := ts.counts(); return h }

	before := tokenHits()
	resp, api := run(func(int) int { return http.StatusUnauthorized })
	if resp.Status != http.StatusUnauthorized || api.hits() != 2 || tokenHits()-before != 2 {
		t.Errorf("always 401: status %d, %d callouts, %d tokens; want 401, 2, 2", resp.Status, api.hits(), tokenHits()-before)
	}
	api.mu.Lock()
	first, second := api.reqs[0].header.Get("Authorization"), api.reqs[1].header.Get("Authorization")
	repeatedBody := string(api.reqs[1].body)
	api.mu.Unlock()
	if first == second || repeatedBody != "b" {
		t.Error("the repeat did not use the new token or lost its body")
	}

	before = tokenHits()
	forbiddenFirst := func(n int) int {
		if n == 1 {
			return http.StatusForbidden
		}
		return http.StatusOK
	}
	resp, api = run(forbiddenFirst, "403", "x")
	if resp.Status != http.StatusOK || api.hits() != 2 || tokenHits()-before != 2 {
		t.Errorf("additional status: status %d, %d callouts, %d tokens; want 200, 2, 2", resp.Status, api.hits(), tokenHits()-before)
	}
	before = tokenHits()
	resp, api = run(func(int) int { return http.StatusForbidden })
	if resp.Status != http.StatusForbidden || api.hits() != 1 || tokenHits()-before != 1 {
		t.Errorf("unlisted status: status %d, %d callouts, %d tokens; want 403, 1, 1", resp.Status, api.hits(), tokenHits()-before)
	}

	// A Basic credential is never repeated.
	api = startEcho(t)
	api.setStatus(func(int) int { return http.StatusUnauthorized })
	b := secured(api.URL, protoBasic, sec("Username", "u"), sec("Password", "p"))
	b.Named.GenerateAuthorizationHeader = true
	if resp, err := doCall(t, newRuntime(t, newSource("t1", b), api.testServer), Call{}); err != nil || resp.Status != 401 || api.hits() != 1 {
		t.Errorf("Basic 401: %s, %d callouts", kindOf(err), api.hits())
	}
}

func TestOauthTokenFailures(t *testing.T) {
	t.Parallel()
	ts := startTokenServer(t, map[string]string{clientSecret: "A"})
	api := startEcho(t)
	for _, path := range []string{"/big", "/500", "/badjson", "/mac", "/crlf", "/space", "/empty", "/badexpiry", "/unknown-secret"} {
		secret := clientSecret
		if path == "/unknown-secret" {
			secret = "wrong-" + secretMarker
		}
		src := newSource("t1", oauthCred(api.URL, ts, path, variantBody, secret))
		_, err := doCall(t, newRuntime(t, src, api.testServer, ts.testServer), Call{})
		if kindOf(err) != KindToken {
			t.Errorf("%s: want token, got %s", path, kindOf(err))
		}
		if markerIn(err, secretMarker, bodyMarker, "X-Evil", "client-1") {
			t.Errorf("%s: a secret or the response is in the error text", path)
		}
		if !src.allCleared() {
			t.Errorf("%s: a secret was not cleared", path)
		}
	}
	refused := map[string]func(*Loaded){
		"token URL with userinfo": func(l *Loaded) {
			l.External.Parameters[0].Value = strings.Replace(ts.URL, "https://", "https://u:p@", 1) + "/token"
		},
		"unknown variant":   func(l *Loaded) { l.External.Parameters[1].Value = "JwtBearer" },
		"no token URL":      func(l *Loaded) { l.External.Parameters = l.External.Parameters[1:] },
		"no client secret":  func(l *Loaded) { l.Secrets = l.Secrets[:1] },
		"empty client id":   func(l *Loaded) { l.Secrets[0].Value = nil },
		"token URL private": nil,
	}
	for what, edit := range refused {
		l := oauthCred(api.URL, ts, "/token", variantBody, clientSecret)
		want := KindConfig
		if edit == nil {
			l.External.Parameters[0].Value = "https://10.11.12.13:8443/token"
			want = KindToken
		} else {
			edit(l)
		}
		_, err := doCall(t, newRuntime(t, newSource("t1", l), api.testServer, ts.testServer), Call{})
		if kindOf(err) != want || markerIn(err, secretMarker, "10.11.12.13") {
			t.Errorf("%s: want %s, got %s", what, want, kindOf(err))
		}
	}
	if api.hits() != 0 {
		t.Errorf("the endpoint was reached %d times after a failed token request", api.hits())
	}
}

// TestTokenCountsTowardBudget: the token request is one of the callouts of
// the budget, so with room for one the callout itself is refused.
func TestTokenCountsTowardBudget(t *testing.T) {
	t.Parallel()
	api := startEcho(t)
	ts := startTokenServer(t, map[string]string{clientSecret: "A"})
	r := newRuntime(t, newSource("t1", oauthCred(api.URL, ts, "/token", variantBody, clientSecret)), api.testServer, ts.testServer)
	r.Client.Limits.MaxCallouts = 1
	if _, err := doCall(t, r, Call{}); kindOf(err) != KindLimit {
		t.Errorf("want limit, got %s", kindOf(err))
	}
	if hits, _ := ts.counts(); hits != 1 || api.hits() != 0 {
		t.Errorf("token endpoint hit %d times, endpoint %d times; want 1 and 0", hits, api.hits())
	}
}
