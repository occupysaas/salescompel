package platform

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"salescompel/internal/callout"
)

// tokenListener answers the client-credentials grant on 127.0.0.1 and
// keeps the client secret of each token request.
type tokenListener struct {
	mu      sync.Mutex
	secrets []string
}

func (l *tokenListener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.ParseForm() != nil || r.PostForm.Get("grant_type") != "client_credentials" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	l.mu.Lock()
	l.secrets = append(l.secrets, r.PostForm.Get("client_secret"))
	n := len(l.secrets)
	l.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"access_token":"tok-`+strconv.Itoa(n)+`","token_type":"bearer"}`)
}

func (l *tokenListener) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.secrets...)
}

// TestTokenCacheAfterSecretChange: a secret replaced in Setup is used by
// the next callout's token request (Review Focus 13). The seam runs a
// callout after the identity commit and before the records commit: the
// secret row changed, so a new token is fetched with the new secret; after
// the commit the revision changed, so another one is fetched; then the
// token is cached.
func TestTokenCacheAfterSecretChange(t *testing.T) {
	c := newCredFixture(t)
	tokens := &tokenListener{}
	ts := httptest.NewTLSServer(tokens)
	t.Cleanup(ts.Close)
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
	t.Cleanup(api.Close)
	roots := x509.NewCertPool()
	roots.AddCert(ts.Certificate())
	roots.AddCert(api.Certificate())
	policy, err := callout.ParseAllow("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	runtime := &callout.Runtime{
		Client: &callout.Client{Policy: policy, Dialer: &net.Dialer{}, Now: time.Now, Roots: roots, Limits: callout.DefaultLimits()},
		Source: calloutSource{s: c.rt},
	}
	c.want("POST", "externalCredentials", `{"name":"TokExt","label":"TokExt","protocol":"Oauth","parameters":[`+
		`{"type":"AuthProtocolVariant","name":"AuthProtocolVariant","value":"ClientCredentialsClientSecret"},`+
		`{"type":"AuthProviderUrl","name":"AuthProviderUrl","value":"`+ts.URL+`/token"}],"principals":[{"name":"P1","sequence":1}]}`, 201)
	c.want("POST", "namedCredentials", `{"name":"TokApi","label":"TokApi","kind":"SecuredEndpoint","url":"`+api.URL+`","externalCredential":"TokExt"}`, 201)
	// The administrator's profile may use P1.
	if err := scopedExec(c.f.s.pool, c.f.tenant, `INSERT INTO sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id)
 SELECT $1,p.id,r.permission_set_id FROM sc_setup.external_credential_principals p, sc_setup.users u
 JOIN sc_setup.profiles r ON (r.tenant_id,r.id)=(u.tenant_id,u.profile_id)
 WHERE p.tenant_id=$1 AND p.name='P1' AND u.tenant_id=$1 AND u.id=$2`, c.f.tenant, c.f.user); err != nil {
		t.Fatal(err)
	}
	s1, s2 := credMarker+"s1", credMarker+"s2"
	const path = "externalCredentials/TokExt/principals/P1/secrets"
	c.want("PATCH", path, `{"ClientId":"client-1","ClientSecret":"`+s1+`"}`, 200)
	do := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := runtime.Do(ctx, callout.Call{Tenant: c.f.tenant, User: c.f.user, Credential: "TokApi", Method: http.MethodGet})
		defer resp.Release() // safe on nil
		if err == nil && resp.Status != http.StatusOK {
			return fmt.Errorf("callout status %d", resp.Status)
		}
		return err
	}
	check := func(step string, want int, secret string) {
		t.Helper()
		seen := tokens.seen()
		if len(seen) != want || seen[len(seen)-1] != secret {
			t.Errorf("%s: %d token requests, want %d; the last carried the expected secret: %v", step, len(seen), want, len(seen) > 0 && seen[len(seen)-1] == secret)
		}
	}
	if err := do(); err != nil {
		t.Fatalf("first callout: %v", err)
	}
	check("first callout", 1, s1)
	var seamErr error
	seamRan := false
	c.rt.afterCredentialSecrets = func() {
		seamRan = true
		seamErr = do()
	}
	c.want("PATCH", path, `{"ClientSecret":"`+s2+`"}`, 200)
	c.rt.afterCredentialSecrets = nil
	if !seamRan || seamErr != nil {
		t.Fatalf("callout between the commits: ran %v, %v", seamRan, seamErr)
	}
	check("between the commits", 2, s2)
	if err := do(); err != nil {
		t.Fatalf("callout after the PATCH: %v", err)
	}
	check("after the PATCH", 3, s2)
	if err := do(); err != nil {
		t.Fatalf("cached callout: %v", err)
	}
	check("cached", 3, s2)
}
