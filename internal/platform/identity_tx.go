package platform

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// errNoIdentityPool is returned by identityWithin on a store that holds no
// identity login, such as a bulk or mail worker's.
var errNoIdentityPool = errors.New("identity database connection required")

// identityWithin runs fn in a transaction of the identity login scoped to
// tenant (D104-07). It never falls back to the records pool.
func (s *Store) identityWithin(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	if s.auth == nil {
		return errNoIdentityPool
	}
	if tenant == "" {
		return errors.New("tenant required")
	}
	return pgx.BeginFunc(ctx, s.auth, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}
