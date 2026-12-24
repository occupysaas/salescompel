package platform

import (
	"context"
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// rehearsalName keeps the administrator's username valid and the printed
// commands free of quoting.
var rehearsalName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,49}$`)

// ErrTenantExists means that a rehearsal was asked to use a tenant that is
// already there.
var ErrTenantExists = errors.New("the tenant already exists; a rehearsal needs a new one")

// CreateRehearsalTenant creates tenant for a cutover rehearsal, marked so
// that its flows and mail stay paused, with one System Administrator, whose
// username it returns. That user's password is random and never shown.
func (s *Store) CreateRehearsalTenant(ctx context.Context, tenant string) (string, error) {
	username := "rehearsal-admin@" + tenant + ".invalid"
	if !rehearsalName.MatchString(tenant) {
		return "", errors.New("this tenant name can't be used for a rehearsal: choose up to 50 letters, digits, hyphens and underscores")
	}
	password, err := newSecret()
	if err != nil {
		return "", err
	}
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
