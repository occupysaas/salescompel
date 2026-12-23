package platform

import (
	"net/http"
	"strings"
)

// servePreAuth serves the routes that need no bearer token: the web app's
// session, the OAuth endpoints and discovery. It reports whether it
// answered the request.
func servePreAuth(s *Store, o Options, w http.ResponseWriter, r *http.Request, requestPath string) bool {
	if o.PublicURL != "" {
		var oauth func(*Store, Options, http.ResponseWriter, *http.Request)
		switch requestPath {
		case "/candidate/session/start", "/candidate/session/callback", "/candidate/session/token", "/candidate/session/logout":
			oauth = handleSession
		case "/.well-known/openid-configuration":
			oauth = handleDiscovery
		case "/services/oauth2/authorize":
			oauth = handleAuthorize
		case "/services/oauth2/authorize.css":
			oauth = handleAuthorizeCSS
		case "/services/oauth2/token":
			oauth = handleToken
		case "/services/oauth2/revoke":
			oauth = handleRevoke
		case "/services/oauth2/introspect":
			oauth = handleIntrospect
		}
		if strings.HasPrefix(requestPath, AuthCallbackPath) {
			oauth = handleAuthCallback
		}
		if oauth != nil {
			ctx, cancel := timeBound(r)
			defer cancel()
			r = r.WithContext(ctx)
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			if o.refuseAuth(w, r, requestPath) {
				return true
			}
			oauth(s, o, w, r)
			return true
		}
	}
	return false
}
