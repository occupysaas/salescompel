package credentials

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Pending reports a component stored before Plan 104 that the conversion
// has not taken into the tables yet: a metadata_components row of type kind
// (NamedCredential or ExternalCredential) named name in any case. Setup
// (Plan 104 Task 14) is to call it to refuse such a name, and the callout
// runtime (Task 13) to treat such a credential as not usable until the
// conversion has run (spec "Rows stored before this plan").
func Pending(ctx context.Context, tx pgx.Tx, tenant, kind, name string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `select exists(select from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3))`,
		tenant, kind, name).Scan(&ok)
	return ok, err
}
