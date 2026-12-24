package oidc

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"

	upstream "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// algorithms are the signatures accepted, whatever a provider announces. HMAC
// is left out: its key would be the client secret.
var algorithms = []string{upstream.RS256, upstream.PS256, upstream.ES256}

// Finish exchanges the code and checks the ID token. It returns the value
// that identifies the person, as cfg.Match says. Every error has a Reason.
func (c *Client) Finish(ctx context.Context, cfg Config, pending Pending, code string) (string, error) {
	if cfg.Match != "sub" && cfg.Match != "email" || pending.Nonce == "" || pending.Verifier == "" {
		return "", &failure{ReasonConfig, nil}
	}
	p, err := c.discover(ctx, cfg.Issuer)
	if err != nil {
		return "", err
	}
	o, err := p.oauth(cfg)
	if err != nil {
		return "", err
	}
	exchange := func() (*oauth2.Token, error) {
		return o.Exchange(context.WithValue(ctx, oauth2.HTTPClient, c.http), code, oauth2.VerifierOption(pending.Verifier))
	}
	token, err := exchange()
	// Discovery says what the provider can do, not what this client is set
	// to: Auth0 and zeroauthy name Basic, and by default refuse it. A refused
	// client has not used the code.
	if clientRefused(err) && o.Endpoint.AuthStyle == oauth2.AuthStyleInHeader {
		o.Endpoint.AuthStyle = oauth2.AuthStyleInParams
		token, err = exchange()
	}
	if clientRefused(err) {
		return "", &failure{ReasonClient, err}
	}
	if err != nil {
		return "", &failure{ReasonExchange, err}
	}
	raw, _ := token.Extra("id_token").(string)
	if raw == "" {
		return "", &failure{ReasonNoToken, nil}
	}
	// This checks the signature, issuer, audience and times.
	id, err := p.Verifier(&upstream.Config{ClientID: cfg.ClientID, SupportedSigningAlgs: algorithms}).Verify(upstream.ClientContext(ctx, c.http), raw)
	var expired *upstream.TokenExpiredError
	if errors.As(err, &expired) {
		return "", &failure{ReasonExpired, err}
	}
	if err != nil {
		return "", &failure{ReasonToken, err}
	}
	// The library leaves the rest to its caller.
	var claims struct {
		Party    string `json:"azp"`
		Email    string `json:"email"`
		Verified any    `json:"email_verified"`
	}
	if err = id.Claims(&claims); err != nil {
		return "", &failure{ReasonToken, err}
	}
	if claims.Party != "" && claims.Party != cfg.ClientID || claims.Party == "" && len(id.Audience) > 1 {
		return "", &failure{ReasonAudience, nil}
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(pending.Nonce)) != 1 {
		return "", &failure{ReasonNonce, nil}
	}
	who := id.Subject
	if cfg.Match == "email" {
		if who = claims.Email; who != "" && claims.Verified != true {
			return "", &failure{ReasonUnverified, nil}
		}
	}
	if who == "" {
		return "", &failure{ReasonNoMatchValue, nil}
	}
	return who, nil
}

func clientRefused(err error) bool {
	var refused *oauth2.RetrieveError
	return errors.As(err, &refused) && refused.Response != nil && refused.Response.StatusCode == http.StatusUnauthorized
}
