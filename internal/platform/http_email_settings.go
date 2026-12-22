package platform

import (
	"context"
	"errors"
	"net/http"

	"salescompel/internal/mail/gate"
)

// serveEmailSettings tells the web app whether outbound email is on and
// whether the caller may send it: the caller needs the permission, and the
// organization's access level must allow user email. Sending still authorizes
// every request.
func serveEmailSettings(s *Store, ctx context.Context, p Principal, o Options, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	var allowed bool
	err := s.within(ctx, p, func(s *Store, p Principal) error {
		if !p.Perms.System().EmailSingle {
			return nil
		}
		err := gate.Check(ctx, s.tx, p.Tenant, gate.User)
		allowed = err == nil
		if errors.Is(err, gate.ErrBlocked) {
			return nil
		}
		return err
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"enabled": o.mailer().Enabled(), "sendEmail": allowed})
}
