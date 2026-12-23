// Package oidctest is a made-up OpenID Connect provider for tests. It checks
// what a client sends as strictly as a real one, and lets a test change one
// thing about its answers.
package oidctest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

const (
	ClientID = "salescompel-test"
	Secret   = "made-up-client-secret-0123456789"
)

type grant struct{ challenge, redirect, nonce string }

// Server is the provider. Set the fields before the request they affect.
type Server struct {
	URL    string
	Issuer string // what discovery and tokens say; URL unless changed

	// Claims are added to every ID token, over the defaults.
	Claims map[string]any
	// SecretInForm makes the client send its secret in the form, and refuses
	// it in the header. Discovery names both, as Auth0 and zeroauthy do.
	SecretInForm bool
	// Edit changes the finished claims of an ID token.
	Edit func(claims map[string]any)
	// Token replaces the signed ID token; "" leaves it out.
	Token func(claims map[string]any) string
	// Handler, when set, may answer a request instead: it reports whether it did.
	Handler func(w http.ResponseWriter, r *http.Request) bool

	mu       sync.Mutex
	key      jose.JSONWebKey
	grants   map[string]grant
	keyReads int
}

// New starts a provider on loopback. It stops with the test.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{grants: map[string]grant{}, Claims: map[string]any{}}
	s.RotateKey(t)
	h := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(h.Close)
	s.URL, s.Issuer = h.URL, h.URL
	return s
}

// NewKey makes a signing key with its own key ID.
func NewKey(t testing.TB) jose.JSONWebKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return jose.JSONWebKey{Key: k, KeyID: rand.Text(), Algorithm: "RS256", Use: "sig"}
}

// RotateKey signs with, and publishes, a new key only.
func (s *Server) RotateKey(t testing.TB) {
	k := NewKey(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = k
}

// Key is the current signing key.
func (s *Server) Key() jose.JSONWebKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

// KeyReads counts the requests for the public keys.
func (s *Server) KeyReads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyReads
}

// Sign makes a compact JWT.
func Sign(alg jose.SignatureAlgorithm, key any, claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key}, nil)
	if err != nil {
		panic(err)
	}
	b, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	signed, err := signer.Sign(b)
	if err != nil {
		panic(err)
	}
	out, err := signed.CompactSerialize()
	if err != nil {
		panic(err)
	}
	return out
}

// Approve plays the person who signs in at authURL and returns the callback
// address the provider sends them to.
func (s *Server) Approve(t testing.TB, authURL string) *url.URL {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme+"://"+u.Host != s.URL || u.Path != "/authorize" || q.Get("client_id") != ClientID || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" || q.Get("nonce") == "" {
		t.Fatalf("authorization request %s", authURL)
	}
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		t.Fatal(err)
	}
	code := rand.Text()
	s.mu.Lock()
	s.grants[code] = grant{q.Get("code_challenge"), q.Get("redirect_uri"), q.Get("nonce")}
	s.mu.Unlock()
	back.RawQuery = url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
	return back
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if s.Handler != nil && s.Handler(w, r) {
		return
	}
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		answer(200, map[string]any{"issuer": s.Issuer, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
			"jwks_uri": s.URL + "/keys", "token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"}, "id_token_signing_alg_values_supported": []string{"RS256", "HS256", "none"}})
	case "/keys":
		s.mu.Lock()
		s.keyReads++
		public := s.key.Public()
		s.mu.Unlock()
		answer(200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{public}})
	case "/token":
		id, secret, header := r.BasicAuth()
		if s.SecretInForm && !header {
			id, secret = r.PostFormValue("client_id"), r.PostFormValue("client_secret")
		}
		if id != ClientID || secret != Secret || header == s.SecretInForm {
			answer(401, map[string]string{"error": "invalid_client"})
			return
		}
		code := r.FormValue("code")
		s.mu.Lock()
		g, known := s.grants[code]
		delete(s.grants, code)
		key := s.key
		s.mu.Unlock()
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if !known || r.FormValue("redirect_uri") != g.redirect || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			answer(400, map[string]string{"error": "invalid_grant"})
			return
		}
		now := time.Now()
		claims := map[string]any{"iss": s.Issuer, "aud": ClientID, "sub": "ada", "nonce": g.nonce, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
		for k, v := range s.Claims {
			claims[k] = v
		}
		if s.Edit != nil {
			s.Edit(claims)
		}
		out := map[string]any{"access_token": rand.Text(), "token_type": "Bearer"}
		token := ""
		if s.Token != nil {
			token = s.Token(claims)
		} else {
			token = Sign(jose.RS256, key, claims)
		}
		if token != "" {
			out["id_token"] = token
		}
		answer(200, out)
	default:
		http.NotFound(w, r)
	}
}
