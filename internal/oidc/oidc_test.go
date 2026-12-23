package oidc

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"salescompel/internal/oidc/oidctest"
)

func config(p *oidctest.Server, match string) Config {
	return Config{Name: "idp", Label: "IdP", Issuer: p.Issuer, ClientID: oidctest.ClientID, Secret: oidctest.Secret,
		RedirectURL: "https://sales.example.com/services/authcallback/idp", Match: match}
}

// signIn goes to the provider and back once.
func signIn(t *testing.T, c *Client, p *oidctest.Server, cfg Config) (string, error) {
	t.Helper()
	to, pending, err := c.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	back := p.Approve(t, to)
	if back.Query().Get("state") != pending.State {
		t.Fatal("state is not the pending one")
	}
	return c.Finish(t.Context(), cfg, pending, back.Query().Get("code"))
}

// Each case is a good answer but for one thing.
func TestFinish(t *testing.T) {
	const email = "Ada@Example.com"
	for _, tc := range []struct {
		name, match string
		change      func(t *testing.T, p *oidctest.Server)
		want        string
		reason      Reason
	}{
		{"good sub", "sub", nil, "ada", ""},
		{"good email", "email", nil, email, ""},
		{"two audiences and our azp", "sub", func(t *testing.T, p *oidctest.Server) {
			p.Claims["aud"], p.Claims["azp"] = []string{"other", oidctest.ClientID}, oidctest.ClientID
		}, "ada", ""},
		{"wrong key", "sub", func(t *testing.T, p *oidctest.Server) {
			k := oidctest.NewKey(t)
			k.KeyID = p.Key().KeyID
			p.Token = func(c map[string]any) string { return oidctest.Sign(jose.RS256, k, c) }
		}, "", ReasonToken},
		{"alg none", "sub", func(t *testing.T, p *oidctest.Server) {
			p.Token = func(c map[string]any) string {
				b, _ := json.Marshal(c)
				e := base64.RawURLEncoding.EncodeToString
				return e([]byte(`{"alg":"none"}`)) + "." + e(b) + "."
			}
		}, "", ReasonToken},
		{"signed with the client secret", "sub", func(t *testing.T, p *oidctest.Server) {
			p.Token = func(c map[string]any) string { return oidctest.Sign(jose.HS256, []byte(oidctest.Secret), c) }
		}, "", ReasonToken},
		{"wrong issuer", "sub", func(t *testing.T, p *oidctest.Server) { p.Claims["iss"] = "https://other.example.com" }, "", ReasonToken},
		{"wrong audience", "sub", func(t *testing.T, p *oidctest.Server) { p.Claims["aud"] = "other" }, "", ReasonToken},
		{"two audiences, no azp", "sub", func(t *testing.T, p *oidctest.Server) { p.Claims["aud"] = []string{oidctest.ClientID, "other"} }, "", ReasonAudience},
		{"another azp", "sub", func(t *testing.T, p *oidctest.Server) { p.Claims["azp"] = "other" }, "", ReasonAudience},
		{"expired", "sub", func(t *testing.T, p *oidctest.Server) { p.Claims["exp"] = time.Now().Add(-time.Hour).Unix() }, "", ReasonExpired},
		{"wrong nonce", "sub", func(t *testing.T, p *oidctest.Server) { p.Claims["nonce"] = "other" }, "", ReasonNonce},
		{"no nonce", "sub", func(t *testing.T, p *oidctest.Server) { p.Edit = func(c map[string]any) { delete(c, "nonce") } }, "", ReasonNonce},
		{"no sub", "sub", func(t *testing.T, p *oidctest.Server) { p.Edit = func(c map[string]any) { delete(c, "sub") } }, "", ReasonNoMatchValue},
		{"email not verified", "email", func(t *testing.T, p *oidctest.Server) { p.Claims["email_verified"] = false }, "", ReasonUnverified},
		{"email_verified missing", "email", func(t *testing.T, p *oidctest.Server) {
			p.Edit = func(c map[string]any) { delete(c, "email_verified") }
		}, "", ReasonUnverified},
		{"email_verified as text", "email", func(t *testing.T, p *oidctest.Server) { p.Claims["email_verified"] = "true" }, "", ReasonUnverified},
		{"no email", "email", func(t *testing.T, p *oidctest.Server) { p.Edit = func(c map[string]any) { delete(c, "email") } }, "", ReasonNoMatchValue},
		{"no ID token", "sub", func(t *testing.T, p *oidctest.Server) { p.Token = func(map[string]any) string { return "" } }, "", ReasonNoToken},
		{"unknown match rule", "name", nil, "", ReasonConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := oidctest.New(t)
			p.Claims["email"], p.Claims["email_verified"] = email, true
			if tc.change != nil {
				tc.change(t, p)
			}
			got, err := signIn(t, NewClient(nil), p, config(p, tc.match))
			if got != tc.want || (err == nil) != (tc.reason == "") || ReasonOf(err) != tc.reason {
				t.Fatalf("%q, %v (reason %q); want %q, reason %q", got, err, ReasonOf(err), tc.want, tc.reason)
			}
		})
	}
}

func TestFinishExchangeRefused(t *testing.T) {
	p := oidctest.New(t)
	cfg, c := config(p, "sub"), NewClient(nil)
	to, pending, err := c.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	code := p.Approve(t, to).Query().Get("code")
	stolen := pending
	stolen.Verifier = "another-verifier-another-verifier-another-verifier"
	if _, err = c.Finish(t.Context(), cfg, stolen, code); ReasonOf(err) != ReasonExchange {
		t.Fatalf("wrong verifier: %v", err)
	}
	if _, err = c.Finish(t.Context(), cfg, pending, code); ReasonOf(err) != ReasonExchange {
		t.Fatalf("used code: %v", err)
	}
	cfg.Secret = "wrong-secret-value"
	to, pending, _ = c.Start(t.Context(), cfg)
	_, err = c.Finish(t.Context(), cfg, pending, p.Approve(t, to).Query().Get("code"))
	if ReasonOf(err) != ReasonClient || strings.Contains(err.Error(), cfg.Secret) {
		t.Fatalf("wrong secret: %v", err)
	}
}

// Discovery names every way to send the secret that a provider knows, but
// one client may take only one of them.
func TestFinishSecretInForm(t *testing.T) {
	p := oidctest.New(t)
	p.SecretInForm = true
	cfg, c := config(p, "sub"), NewClient(nil)
	if who, err := signIn(t, c, p, cfg); err != nil || who != "ada" {
		t.Fatal(who, err)
	}
	cfg.Secret = "wrong-secret-value"
	if _, err := signIn(t, c, p, cfg); ReasonOf(err) != ReasonClient {
		t.Fatalf("wrong secret: %v", err)
	}
}

func TestStart(t *testing.T) {
	p := oidctest.New(t)
	c, cfg := NewClient(nil), config(p, "email")
	seen := map[string]bool{}
	for range 2 {
		to, pending, err := c.Start(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(to)
		q := u.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == pending.Verifier || q.Get("state") != pending.State ||
			q.Get("nonce") != pending.Nonce || q.Get("redirect_uri") != cfg.RedirectURL || q.Get("scope") != "openid email" || strings.Contains(to, cfg.Secret) {
			t.Fatal(to)
		}
		for _, v := range []string{pending.State, pending.Nonce, pending.Verifier} {
			if len(v) < 26 || seen[v] {
				t.Fatalf("weak or repeated value %q", v)
			}
			seen[v] = true
		}
	}
}

func TestKeyChange(t *testing.T) {
	p := oidctest.New(t)
	c, cfg := NewClient(nil), config(p, "sub")
	for i, want := range []int{1, 1, 2, 2} {
		if i == 2 {
			p.RotateKey(t)
		}
		if _, err := signIn(t, c, p, cfg); err != nil {
			t.Fatal(err)
		}
		if got := p.KeyReads(); got != want {
			t.Fatalf("sign-in %d: keys read %d times, want %d", i+1, got, want)
		}
	}
}

func TestSafeHTTP(t *testing.T) {
	c := NewClient(nil)
	for _, issuer := range []string{"http://idp.example.com", "ftp://127.0.0.1", "http://127.0.0.1.example.com", "://"} {
		if _, _, err := c.Start(t.Context(), Config{Issuer: issuer, Match: "sub"}); ReasonOf(err) != ReasonDiscovery {
			t.Errorf("%s: %v", issuer, err)
		}
	}
	for name, h := range map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", http.StatusFound) },
		"too long": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"issuer":"http://` + r.Host + `","authorization_endpoint":"http://` + r.Host + `/authorize","token_endpoint":"http://` + r.Host + `/token","jwks_uri":"http://` + r.Host + `/keys","x":"` + strings.Repeat("x", 1<<20) + `"}`))
		},
		"page over plain HTTP": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"issuer":"http://` + r.Host + `","authorization_endpoint":"http://idp.example.com/authorize","token_endpoint":"http://` + r.Host + `/token","jwks_uri":"http://` + r.Host + `/keys"}`))
		},
	} {
		p := oidctest.New(t)
		followed := false
		p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
			followed = followed || r.URL.Path == "/elsewhere"
			h(w, r)
			return true
		}
		if _, _, err := NewClient(nil).Start(t.Context(), config(p, "sub")); ReasonOf(err) != ReasonDiscovery || followed {
			t.Errorf("%s: %v, followed %v", name, err, followed)
		}
	}
}

func TestCheckProvider(t *testing.T) {
	p := oidctest.New(t)
	if err := NewClient(nil).Check(t.Context(), config(p, "sub")); err != nil {
		t.Fatal(err)
	}
	// An issuer is compared exactly; the error shows both spellings.
	cfg := config(p, "sub")
	p.Issuer = p.URL + "/"
	err := NewClient(nil).Check(t.Context(), cfg)
	if err == nil || !strings.Contains(err.Error(), `"`+p.URL+`"`) || !strings.Contains(err.Error(), `"`+p.URL+`/"`) {
		t.Fatalf("slash: %v", err)
	}
	cfg.Issuer = p.Issuer
	if err = NewClient(nil).Check(t.Context(), cfg); err != nil {
		t.Fatal("as the provider spells it:", err)
	}
	if _, err = signIn(t, NewClient(nil), p, cfg); err != nil {
		t.Fatal(err)
	}
	p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/keys" {
			w.Write([]byte(`{"keys":[]}`))
		}
		return r.URL.Path == "/keys"
	}
	if err = NewClient(nil).Check(t.Context(), cfg); err == nil {
		t.Fatal("a provider without keys passed")
	}
}
