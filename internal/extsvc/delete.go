package extsvc

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Delete deletes the registration named name in any case; its operation rows
// go with it (ON DELETE CASCADE). It reports whether a row was deleted. Like
// Store it bumps no catalog or setup revision: the caller does (D105-16).
func Delete(ctx context.Context, tx pgx.Tx, tenant, name string) (bool, error) {
	tag, err := tx.Exec(ctx, `delete from sc_setup.external_service_registrations where tenant_id=$1 and `+byName, tenant, name)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// UsingNamedCredential lists, in name order, the registrations whose Named
// Credential is named (matched in any case, as a name matches).
func UsingNamedCredential(ctx context.Context, tx pgx.Tx, tenant, named string) ([]string, error) {
	rows, err := tx.Query(ctx, `select name from sc_setup.external_service_registrations
 where tenant_id=$1 and lower(named_credential COLLATE "C")=lower($2::text COLLATE "C") order by name COLLATE "C"`, tenant, named)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
