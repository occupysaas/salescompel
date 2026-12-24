// Package oidc signs people in with an OpenID Connect provider: it sends them
// there and checks what comes back. It knows no database and no users; the
// caller keeps the Pending values and finds the user.
package oidc

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	upstream "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Config is one provider. Match names what identifies a person: "sub", the
// provider's own ID, or "email", an address the provider has verified.
type Config struct {
	Name, Label, Issuer, ClientID, Secret, RedirectURL, Match string
}

// Pending is what the caller keeps, away from the browser, until the person
// comes back. The caller compares State.
type Pending struct{ State, Nonce, Verifier string }

// Reason says why a sign-in failed in words that may be logged. It never
// holds an address, a token or a code.
type Reason string

const (
	ReasonConfig       Reason = "the provider's settings are incomplete"
	ReasonDiscovery    Reason = "the provider's settings could not be read"
	ReasonClient       Reason = "the provider did not accept the client ID or secret"
	ReasonExchange     Reason = "the provider did not accept the code"
	ReasonNoToken      Reason = "the provider sent no ID token"
	ReasonToken        Reason = "the ID token is not valid"
	ReasonExpired      Reason = "the ID token has expired"
	ReasonAudience     Reason = "the ID token is for another application"
	ReasonNonce        Reason = "the ID token belongs to another sign-in"
	ReasonUnverified   Reason = "the provider has not verified the email address"
	ReasonNoMatchValue Reason = "the ID token does not say who signed in"
	reasonUnknown      Reason = "unknown"
)

type failure struct {
	reason Reason
	err    error
}

func (f *failure) Error() string {
	if f.err == nil {
		return string(f.reason)
	}
	return string(f.reason) + ": " + f.err.Error()
}
func (f *failure) Unwrap() error { return f.err }

// ReasonOf is the reason in an error from this package, "" for nil.
func ReasonOf(err error) Reason {
	var f *failure
	switch {
	case err == nil:
		return ""
	case errors.As(err, &f):
		return f.reason
	}
	return reasonUnknown
}

// discoveryAge is how long a provider's settings are kept. Its keys have
// their own rule: an unknown one is looked up when a token names it.
const discoveryAge = time.Hour

type provider struct {
	*upstream.Provider
	keysURL string
	read    time.Time
}

// Client talks to providers and remembers their settings and keys. It is safe
// for concurrent use.
type Client struct {
	http *http.Client

	mu        sync.Mutex
	providers map[string]provider
}

// NewClient uses hc for every request; nil is the safe default: HTTPS (or
// loopback), no redirects, and limits on time and size.
func NewClient(hc *http.Client) *Client {
	if hc == nil {
		hc = safeClient()
	}
	return &Client{http: hc, providers: map[string]provider{}}
}

func (c *Client) discover(ctx context.Context, issuer string) (provider, error) {
	c.mu.Lock()
	p, ok := c.providers[issuer]
	c.mu.Unlock()
	if ok && time.Since(p.read) < discoveryAge {
		return p, nil
	}
	found, err := upstream.NewProvider(upstream.ClientContext(ctx, c.http), issuer)
	if err != nil {
		return provider{}, &failure{ReasonDiscovery, err}
	}
	var more struct {
		Keys string `json:"jwks_uri"`
	}
	if err = found.Claims(&more); err != nil {
		return provider{}, &failure{ReasonDiscovery, err}
	}
	// The browser goes to this one, so no request of ours checks it.
	page, err := url.Parse(found.Endpoint().AuthURL)
	if err == nil {
		err = safeURL(page)
	}
	if err != nil {
		return provider{}, &failure{ReasonDiscovery, err}
	}
	p = provider{Provider: found, keysURL: more.Keys, read: time.Now()}
	c.mu.Lock()
	c.providers[issuer] = p
	c.mu.Unlock()
	return p, nil
}

func (p provider) oauth(cfg Config) (*oauth2.Config, error) {
	var more struct {
		Methods []string `json:"token_endpoint_auth_methods_supported"`
	}
	if err := p.Claims(&more); err != nil {
		return nil, &failure{ReasonDiscovery, err}
	}
	endpoint := p.Endpoint()
	// Named here because the library otherwise tries again after any error,
	// also with a used code. A provider that names no method takes Basic;
	// Finish tries the form when the client is refused.
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	if len(more.Methods) > 0 && !slices.Contains(more.Methods, "client_secret_basic") {
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	scopes := []string{upstream.ScopeOpenID}
	if cfg.Match == "email" {
		scopes = append(scopes, "email")
	}
	return &oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.Secret, Endpoint: endpoint, RedirectURL: cfg.RedirectURL, Scopes: scopes}, nil
}

// Start returns the address to send the person to, and what to keep until
// they come back.
func (c *Client) Start(ctx context.Context, cfg Config) (string, Pending, error) {
	p, err := c.discover(ctx, cfg.Issuer)
	if err != nil {
		return "", Pending{}, err
	}
	o, err := p.oauth(cfg)
	if err != nil {
		return "", Pending{}, err
	}
	pending := Pending{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier()}
	return o.AuthCodeURL(pending.State, upstream.Nonce(pending.Nonce), oauth2.S256ChallengeOption(pending.Verifier)), pending, nil
}

// Check reads the provider's settings and keys now, for a person setting it
// up. Its errors may name addresses.
func (c *Client) Check(ctx context.Context, cfg Config) error {
	p, err := c.discover(ctx, cfg.Issuer)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.keysURL, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var set struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the provider's keys: status %d", res.StatusCode)
	}
	if err = json.NewDecoder(res.Body).Decode(&set); err != nil {
		return fmt.Errorf("the provider's keys: %w", err)
	}
	if len(set.Keys) == 0 {
		return errors.New("the provider publishes no keys")
	}
	return nil
}
