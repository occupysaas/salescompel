package platform

import (
	"context"
	"net/http"
)

// serveEmailSettings tells the web app whether outbound email is on and
// whether the caller may send it; sending still authorizes every request.
func serveEmailSettings(s *Store, ctx context.Context, p Principal, o Options, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	var allowed bool
	err := s.within(ctx, p, func(s *Store, p Principal) error {
		allowed = p.Perms.System().EmailSingle
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"enabled": o.mailer().Enabled(), "sendEmail": allowed})
}
