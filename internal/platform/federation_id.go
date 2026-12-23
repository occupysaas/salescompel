package platform

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

// SetFederationID links the user to their account at an identity provider,
// or removes the link when id is blank (Plan 124).
func (s *Store) SetFederationID(ctx context.Context, username, id string) error {
	id = strings.TrimSpace(id)
	if !utf8.ValidString(id) || utf8.RuneCountInString(id) > 512 {
		return errors.New("the Federation ID must be at most 512 characters")
	}
	tx, e := s.authPool().Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var user, tenant string
	if e = tx.QueryRow(ctx, "SELECT id,tenant_id FROM users WHERE username_canonical=$1", strings.ToLower(username)).Scan(&user, &tenant); e != nil {
		return errors.New("user could not be updated")
	}
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, "UPDATE sc_setup.users SET federation_identifier=nullif($3,'') WHERE tenant_id=$1 AND id=$2", tenant, user, id)
	var pe *pgconn.PgError
	if errors.As(e, &pe) && pe.ConstraintName == "users_federation_identifier" {
		return errors.New("another user of this organization already has this Federation ID")
	}
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errors.New("user could not be updated")
	}
	return tx.Commit(ctx)
}
