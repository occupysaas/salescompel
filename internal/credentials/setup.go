package credentials

import (
	"context"
	"crypto/subtle"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credkeys"
)

// Helpers of the Setup endpoints (Plan 104 Task 14). Setup writes a
// credential in the records transaction and its secrets in an identity
// transaction that runs while the records transaction is still open and
// holds Lock (the identity login may touch credential_secrets only).

// SaveExternalSetup is SaveExternal without clearing the principals'
// secrets on a protocol change: Setup clears them in the identity
// transaction. It still reports ProtocolChanged.
func SaveExternalSetup(ctx context.Context, tx pgx.Tx, tenant string, ec *ExternalCredential) (SaveResult, error) {
	return saveExternal(ctx, tx, tenant, ec, false)
}

// ValidParameterName reports whether name follows the parser's name rule
// for a principal's Custom secret: a letter, then letters, digits and
// underscores, at most 255 characters.
func ValidParameterName(name string) bool {
	return len(name) <= 255 && nameRule.MatchString(name)
}

// CheckOwner refuses an owner that is not a Legacy Named Credential or a
// principal of o.Tenant (ErrSecretOwner). It runs on the records
// transaction, which holds Lock, before PutSecretChecked runs.
func CheckOwner(ctx context.Context, tx pgx.Tx, o credkeys.Owner) error {
	return checkOwner(ctx, tx, o)
}

// PutSecretChecked is PutSecret without the owner query, for the identity
// transaction, whose login cannot read the owner tables. Precondition: an
// open records transaction of the same tenant holds Lock, and CheckOwner
// passed for o in it; this holds only while every write that changes an
// owner's kind or deletes an owner takes Lock (D104-46). The additional data
// of o is still checked, and the foreign key checks the owner row and
// tenant again.
func PutSecretChecked(ctx context.Context, tx pgx.Tx, ring *credkeys.Ring, o credkeys.Owner, user string, value []byte) (bool, error) {
	if ring == nil {
		return false, credkeys.ErrNoKey
	}
	if _, err := credkeys.AdditionalData(o); err != nil {
		return false, ErrSecretOwner
	}
	if _, err := ownerColumn(o.Kind); err != nil {
		return false, err
	}
	id, old, found, err := readSealed(ctx, tx, o)
	if err != nil {
		return false, err
	}
	if found {
		if plain, err := ring.Open(o, old); err == nil {
			same := subtle.ConstantTimeCompare(plain, value) == 1
			clear(plain)
			if same {
				return false, nil
			}
		}
	}
	sealed, err := ring.Seal(o, value)
	if err != nil {
		return false, err
	}
	return true, writeSealed(ctx, tx, o, id, user, sealed)
}

// SecretNames lists the names of the secrets of the owners ownerIDs, by
// owner id and sorted. It reads the owner column and the name only.
func SecretNames(ctx context.Context, tx pgx.Tx, tenant string, kind credkeys.OwnerKind, ownerIDs []string) (map[string][]string, error) {
	col, err := ownerColumn(kind)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	if len(ownerIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, "select "+col+",name from sc_setup.credential_secrets where tenant_id=$1 and "+col+`=any($2) order by name COLLATE "C"`, tenant, ownerIDs)
	if err != nil {
		return nil, dbFailure(errSecretRead, err)
	}
	defer rows.Close()
	for rows.Next() {
		var owner, name string
		if err := rows.Scan(&owner, &name); err != nil {
			return nil, dbFailure(errSecretRead, err)
		}
		out[owner] = append(out[owner], name)
	}
	if err := rows.Err(); err != nil {
		return nil, dbFailure(errSecretRead, err)
	}
	return out, nil
}

// DeleteSecret deletes o's secret, its name matched in any case, and
// reports whether there was one.
func DeleteSecret(ctx context.Context, tx pgx.Tx, o credkeys.Owner) (bool, error) {
	col, err := ownerColumn(o.Kind)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `delete from sc_setup.credential_secrets where tenant_id=$1 and `+col+`=$2
 and lower(name COLLATE "C")=lower($3::text COLLATE "C")`, o.Tenant, o.ID, o.Name)
	if err != nil {
		return false, dbFailure(errSecretDelete, err)
	}
	return tag.RowsAffected() > 0, nil
}

// BumpRevision raises the revision of one Named or External Credential row.
func BumpRevision(ctx context.Context, tx pgx.Tx, table, tenant, id string) error {
	switch table {
	case "named_credentials", "external_credentials":
	default:
		return fmt.Errorf("credentials: no revision on table %q", table)
	}
	_, err := tx.Exec(ctx, "update sc_setup."+table+" set revision=revision+1 where tenant_id=$1 and id=$2", tenant, id)
	return err
}

// PrincipalIDs lists the principal row ids of the External Credential row
// credentialID.
func PrincipalIDs(ctx context.Context, tx pgx.Tx, tenant, credentialID string) ([]string, error) {
	rows, err := tx.Query(ctx, "select id from sc_setup.external_credential_principals where tenant_id=$1 and credential_id=$2 order by id", tenant, credentialID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
