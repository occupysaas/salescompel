package load

import (
	"strings"
	"unicode/utf8"
)

// freeFederationID is the source user's Federation ID as User stores it, or
// nil without one. An ID that is too long, or that another user of the tenant
// has in any case (docs/compat/plan-124-openid-sign-in.md, G124-01), is left
// out and counted: the user is still created.
func (u *userPhase) freeFederationID(id string) (any, error) {
	if id = strings.TrimSpace(id); id == "" {
		return nil, nil
	}
	taken := utf8.RuneCountInString(id) > 512
	if !taken {
		if err := u.tx.QueryRow(u.ctx, "SELECT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND lower(federation_identifier COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8))", u.l.opts.Tenant, id).Scan(&taken); err != nil {
			return nil, err
		}
	}
	if taken {
		u.counts.code("user-federation-id-dropped")
		return nil, nil
	}
	return id, nil
}
