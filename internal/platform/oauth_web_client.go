package platform

import "context"

const WebClientID = "SalesCompelWeb"

var builtInClientIDs = []string{PlatformCLIClientID, WebClientID}

// Built-in public clients have no oauth_apps row and are available in every tenant.
func builtInClient(id string) (OAuthApp, bool) {
	a := OAuthApp{ClientID: id, Name: id, Public: true, Active: true, Grants: []string{"authorization_code", "refresh_token"}}
	switch id {
	case PlatformCLIClientID:
		a.RedirectURIs = []string{"http://localhost:1717/OauthRedirect"}
		a.Scopes = []string{"api", "web", "refresh_token"}
	case WebClientID:
		a.Scopes = []string{"api", "refresh_token"}
	default:
		return OAuthApp{}, false
	}
	return a, true
}

// The web redirect belongs to the configured origin, never to Host or forwarding headers.
func (o Options) lookupApp(ctx context.Context, s *Store, id string) (OAuthApp, error) {
	a, e := s.LookupApp(ctx, id)
	if e == nil && id == WebClientID && o.PublicURL != "" {
		a.RedirectURIs = []string{o.PublicURL + "/candidate/session/callback"}
	}
	return a, e
}
