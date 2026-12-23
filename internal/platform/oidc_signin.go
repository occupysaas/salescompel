package platform

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/oidc"
)

// callbackCookiePrefix starts the name of the cookie that ties a provider's
// answer to the browser that asked. Each request has its own cookie, so two
// tabs don't disturb each other.
const callbackCookiePrefix = "salescompel_idp_"

func callbackCookie(state string) string { return callbackCookiePrefix + digest(state)[:16] }

// signInProviders lists the providers to offer for app: active, with a
// secret, and of the app's organization when it has one. A failure leaves
// only the password form.
func (o Options) signInProviders(ctx context.Context, s *Store, app OAuthApp) []AuthProvider {
	if o.OIDC == nil || o.AuthSecret == nil {
		return nil
	}
	list, e := s.ActiveAuthProviders(ctx)
	if e != nil {
		if ctx.Err() == nil {
			log.Print("sign-in providers could not be read")
		}
		return nil
	}
	return slices.DeleteFunc(list, func(p AuthProvider) bool {
		return app.Tenant != "" && p.Tenant != app.Tenant || o.AuthSecret(p.Name) == ""
	})
}

func (o Options) oidcConfig(p AuthProvider) oidc.Config {
	return oidc.Config{Name: p.Name, Label: p.Label, Issuer: p.Issuer, ClientID: p.ClientID, Secret: o.AuthSecret(p.Name),
		RedirectURL: o.PublicURL + AuthCallbackPath + p.Name, Match: p.Match}
}

func findProvider(list []AuthProvider, name string) (AuthProvider, bool) {
	i := slices.IndexFunc(list, func(p AuthProvider) bool { return p.Name == name })
	if i < 0 {
		return AuthProvider{}, false
	}
	return list[i], true
}

// startProvider sends the person to the provider they chose on the sign-in
// page. When that fails the page comes back, and the password still works.
func startProvider(s *Store, o Options, w http.ResponseWriter, r *http.Request, app OAuthApp, in AuthRequest, id, name string) {
	providers := o.signInProviders(r.Context(), s, app)
	again := func() {
		renderOAuthPage(w, r, 200, app.Name, id, in.Scope, "oauth.providerUnavailable", providers...)
	}
	p, ok := findProvider(providers, name)
	if !ok {
		again()
		return
	}
	to, pending, e := o.OIDC.Start(r.Context(), o.oidcConfig(p))
	if e != nil {
		log.Printf("sign-in with %s failed: %s", p.Name, oidc.ReasonOf(e))
		again()
		return
	}
	binding, e := newSecret()
	if e == nil {
		e = s.sendToProvider(r.Context(), id, p.Name, binding, pending)
	}
	if e != nil {
		again()
		return
	}
	http.SetCookie(w, o.callbackCookie(p.Name, pending.State, binding, 600))
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// callbackCookie is Lax: a Strict cookie isn't sent when the provider sends
// the person back.
func (o Options) callbackCookie(provider, state, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: callbackCookie(state), Value: value, Path: AuthCallbackPath + provider, MaxAge: maxAge, HttpOnly: true,
		Secure: strings.HasPrefix(o.PublicURL, "https://"), SameSite: http.SameSiteLaxMode}
}

// sendToProvider notes on the pending request what the provider's answer must
// match. Pressing the button again replaces it.
func (s *Store) sendToProvider(ctx context.Context, id, provider, binding string, p oidc.Pending) error {
	tag, e := s.authPool().Exec(ctx, `UPDATE oauth_requests SET provider=$2,provider_state_hash=$3,provider_nonce=$4,provider_verifier=$5,provider_cookie_hash=$6
		WHERE request_hash=$1`, digest(id), provider, digest(p.State), p.Nonce, p.Verifier, digest(binding))
	if e == nil && tag.RowsAffected() != 1 {
		e = grantError("invalid_request")
	}
	return e
}

// claimProviderRequest takes the pending request that a callback answers. It
// can be taken once, so a repeated callback finds nothing.
func (s *Store) claimProviderRequest(ctx context.Context, provider, state, binding string, now time.Time) (in AuthRequest, p oidc.Pending, e error) {
	p.State = state
	e = s.authPool().QueryRow(ctx, `DELETE FROM oauth_requests WHERE provider_state_hash=$1 AND provider=$2 AND provider_cookie_hash=$3 AND expires_at>$4
		RETURNING client_id,redirect_uri,scope,state,code_challenge,provider_nonce,provider_verifier`, digest(state), provider, digest(binding), now).
		Scan(&in.ClientID, &in.RedirectURI, &in.Scope, &in.State, &in.Challenge, &p.Nonce, &p.Verifier)
	return in, p, e
}

// federatedUser finds the active user of the provider's organization with
// this Federation ID. Email addresses are compared in any case, but only for
// the letters A to Z: the first condition, which the index serves, also takes
// some other letters, such as a dotted capital I, for plain ones.
func (s *Store) federatedUser(ctx context.Context, p AuthProvider, id string) (User, error) {
	var u User
	tx, e := s.authPool().Begin(ctx)
	if e != nil {
		return u, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", p.Tenant); e != nil {
		return u, e
	}
	e = tx.QueryRow(ctx, `SELECT u.id,u.tenant_id,u.username,u.role,u.active,u.auth_version FROM sc_setup.users f JOIN public.users u ON u.id=f.id AND u.tenant_id=f.tenant_id
		WHERE f.tenant_id=$1 AND lower(f.federation_identifier COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8) 
		AND CASE WHEN $3 THEN lower(f.federation_identifier COLLATE "C")=lower($2 COLLATE "C") ELSE f.federation_identifier=$2 END
		AND f.is_active AND u.active`, p.Tenant, id, p.Match == "email").Scan(&u.ID, &u.Tenant, &u.Username, &u.Role, &u.Active, &u.authVersion)
	return u, e
}

// handleAuthCallback answers a person whom a provider sent back. It issues
// the same one-time code as a password sign-in, or shows one page that
// doesn't say why it failed; the log does.
func handleAuthCallback(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	fail := func() { renderOAuthPage(w, r, 400, "", "", "", "oauth.providerFailed") }
	name := strings.TrimPrefix(r.URL.Path, AuthCallbackPath)
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil || !authProviderName.MatchString(name) || len(q["state"]) != 1 || len(q["code"]) > 1 {
		fail()
		return
	}
	state := q.Get("state")
	cookie, e := r.Cookie(callbackCookie(state))
	if e != nil {
		fail()
		return
	}
	in, pending, e := s.claimProviderRequest(r.Context(), name, state, cookie.Value, o.now())
	if e != nil {
		fail()
		return
	}
	http.SetCookie(w, o.callbackCookie(name, state, "", -1))
	refuse := func(reason string) {
		log.Printf("sign-in with %s refused: %s", name, reason)
		fail()
	}
	app, e := o.lookupApp(r.Context(), s, in.ClientID)
	if e != nil || !app.Active || !slices.Contains(app.RedirectURIs, in.RedirectURI) || !slices.Contains(app.Grants, "authorization_code") {
		refuse("the application may no longer sign people in")
		return
	}
	p, ok := findProvider(o.signInProviders(r.Context(), s, app), name)
	if !ok {
		refuse("the provider is not available")
		return
	}
	if q.Has("error") || q.Get("code") == "" {
		refuse("the provider did not sign the person in")
		return
	}
	who, e := o.OIDC.Finish(r.Context(), o.oidcConfig(p), pending, q.Get("code"))
	if e != nil {
		refuse(string(oidc.ReasonOf(e)))
		return
	}
	u, e := s.federatedUser(r.Context(), p, who)
	if e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			refuse("no active user has this Federation ID")
		} else {
			refuse("the user could not be read")
		}
		return
	}
	code, e := s.IssueCode(r.Context(), CodeInput{ClientID: in.ClientID, UserID: u.ID, RedirectURI: in.RedirectURI, Scope: in.Scope, Challenge: in.Challenge, loginVersion: &u.authVersion}, o.now())
	if e != nil {
		refuse("no code could be issued")
		return
	}
	to, e := oauthTarget(in, "code", code)
	if e != nil {
		fail()
		return
	}
	if !strings.HasPrefix(in.RedirectURI, o.PublicURL+"/") {
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	// The web app's own cookie is Strict, and a browser doesn't send it on a
	// redirect that began at another site. From a page of ours it does.
	w.Header().Set("Refresh", "0; url="+to)
	renderSignedIn(w, r, to)
}
