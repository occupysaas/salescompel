package platform

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrTenantExists means that a rehearsal was asked to use a tenant that is
// already there.
var ErrTenantExists = errors.New("the tenant already exists; a rehearsal needs a new one")

// CreateRehearsalTenant creates tenant for a cutover rehearsal, marked so
// that its flows and mail stay paused, with one System Administrator, whose
// username it returns. That user's password is random and never shown.
func (s *Store) CreateRehearsalTenant(ctx context.Context, tenant string) (string, error) {
	password, err := newSecret()
	if err != nil {
		return "", err
	}
	username := "rehearsal-admin@" + tenant + ".invalid"
	_, err = s.createUser(ctx, tenant, username, password, RoleProfiles["admin"], func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO public.tenants(id,rehearsal) VALUES($1,true)", tenant)
		var duplicate *pgconn.PgError
		if errors.As(err, &duplicate) && duplicate.Code == "23505" {
			return ErrTenantExists
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return username, nil
}
