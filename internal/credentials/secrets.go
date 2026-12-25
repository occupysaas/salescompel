package credentials

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/credkeys"
	"salescompel/internal/recordid"
)

// Secrets live only in sc_setup.credential_secrets, sealed with the ring
// (D104-02, D104-04). These functions run in a transaction the caller opened
// and scoped to the tenant: the identity login's, or an owner process's.
// Every statement also names the tenant.
//
// A database error from this table is never passed on: a CHECK violation's
// detail holds the failing row, ciphertext included. The caller gets a fixed
// text with the SQLSTATE code only.

// ErrSecretOwner refuses a secret whose owner is not a Legacy Named
// Credential or a principal of this tenant. The database checks only that
// the owner row exists.
var ErrSecretOwner = errors.New("a credential secret belongs to a Legacy Named Credential or an External Credential principal")

var (
	errSecretRead   = errors.New("credential secret could not be read")
	errSecretWrite  = errors.New("credential secret could not be saved")
	errSecretDelete = errors.New("credential secrets could not be removed")
)

// dbFailure returns base with err's SQLSTATE code, never err's message,
// detail or the values it quotes.
func dbFailure(base, err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && len(pg.Code) == 5 {
		for i := 0; i < len(pg.Code); i++ {
			if c := pg.Code[i]; (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
				return base
			}
		}
		return fmt.Errorf("%w (SQLSTATE %s)", base, pg.Code)
	}
	return base
}

func ownerColumn(k credkeys.OwnerKind) (string, error) {
	switch k {
	case credkeys.OwnerNamedCredential:
		return "named_credential_id", nil
	case credkeys.OwnerPrincipal:
		return "principal_id", nil
	}
	return "", ErrSecretOwner
}

// changedBy keeps a user id; a name or anything else is not one (the
// column holds an 18-character id).
func changedBy(user string) any {
	if len(user) == 18 {
		return user
	}
	return nil
}

// checkOwner refuses an owner that is not a Legacy Named Credential or a
// principal of o.Tenant, or that has no valid additional data.
func checkOwner(ctx context.Context, tx pgx.Tx, o credkeys.Owner) error {
	if _, err := credkeys.AdditionalData(o); err != nil {
		return ErrSecretOwner
	}
	var query string
	switch o.Kind {
	case credkeys.OwnerNamedCredential:
		query = "select exists(select from sc_setup.named_credentials where tenant_id=$1 and id=$2 and kind='Legacy')"
	case credkeys.OwnerPrincipal:
		query = "select exists(select from sc_setup.external_credential_principals where tenant_id=$1 and id=$2)"
	default:
		return ErrSecretOwner
	}
	var ok bool
	if err := tx.QueryRow(ctx, query, o.Tenant, o.ID).Scan(&ok); err != nil {
		return dbFailure(errSecretWrite, err)
	}
	if !ok {
		return ErrSecretOwner
	}
	return nil
}

// readSealed returns the row id and the sealed value of o's secret.
func readSealed(ctx context.Context, tx pgx.Tx, o credkeys.Owner) (string, credkeys.Sealed, bool, error) {
	col, err := ownerColumn(o.Kind)
	if err != nil {
		return "", credkeys.Sealed{}, false, err
	}
	var id string
	var s credkeys.Sealed
	err = tx.QueryRow(ctx, `select id,key_id,nonce,ciphertext from sc_setup.credential_secrets where tenant_id=$1 and `+col+`=$2
 and lower(name COLLATE "C")=lower($3::text COLLATE "C")`, o.Tenant, o.ID, o.Name).Scan(&id, &s.KeyID, &s.Nonce, &s.Ciphertext)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", credkeys.Sealed{}, false, nil
	}
	if err != nil {
		return "", credkeys.Sealed{}, false, dbFailure(errSecretRead, err)
	}
	return id, s, true, nil
}

// ReadSecret opens o's secret. found is false when there is none. The
// caller clears the value once it is used.
func ReadSecret(ctx context.Context, tx pgx.Tx, ring *credkeys.Ring, o credkeys.Owner) (value []byte, found bool, err error) {
	_, sealed, found, err := readSealed(ctx, tx, o)
	if err != nil || !found {
		return nil, found, err
	}
	value, err = ring.Open(o, sealed)
	return value, err == nil, err
}

// OpenedSecret is one opened secret of an owner. The caller clears Value
// once it is used.
type OpenedSecret struct {
	ID, Name  string
	ChangedAt time.Time
	Value     []byte
}

// String keeps the value out of formatted output.
func (OpenedSecret) String() string { return "credentials.OpenedSecret(redacted)" }

// GoString keeps the value out of %#v output.
func (OpenedSecret) GoString() string { return "credentials.OpenedSecret(redacted)" }

// OpenSecrets opens every secret of one owner, ordered by id, for a callout
// (Plan 104 Task 13). An owner without secrets gives none, with or without
// a ring; one with secrets and no ring gives credkeys.ErrNoKey. On any
// error the values already opened are cleared and none is returned.
func OpenSecrets(ctx context.Context, tx pgx.Tx, ring *credkeys.Ring, kind credkeys.OwnerKind, tenant, ownerID string) ([]OpenedSecret, error) {
	col, err := ownerColumn(kind)
	if err != nil {
		return nil, err
	}
	type sealedRow struct {
		id, name string
		changed  time.Time
		sealed   credkeys.Sealed
	}
	rows, err := tx.Query(ctx, "select id,name,key_id,nonce,ciphertext,changed_at from sc_setup.credential_secrets where tenant_id=$1 and "+col+"=$2 order by id",
		tenant, ownerID)
	if err != nil {
		return nil, dbFailure(errSecretRead, err)
	}
	sealed, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sealedRow, error) {
		var s sealedRow
		err := r.Scan(&s.id, &s.name, &s.sealed.KeyID, &s.sealed.Nonce, &s.sealed.Ciphertext, &s.changed)
		return s, err
	})
	if err != nil {
		return nil, dbFailure(errSecretRead, err)
	}
	if len(sealed) == 0 {
		return nil, nil
	}
	if ring == nil {
		return nil, credkeys.ErrNoKey
	}
	out := make([]OpenedSecret, 0, len(sealed))
	for _, s := range sealed {
		value, err := ring.Open(credkeys.Owner{Tenant: tenant, Kind: kind, ID: ownerID, Name: s.name}, s.sealed)
		if err != nil {
			for i := range out {
				clear(out[i].Value)
			}
			return nil, err
		}
		out = append(out, OpenedSecret{ID: s.id, Name: s.name, ChangedAt: s.changed, Value: value})
	}
	return out, nil
}

// PutSecret seals value for o and stores it. It reports false and writes
// nothing when the stored secret opens to the same value.
func PutSecret(ctx context.Context, tx pgx.Tx, ring *credkeys.Ring, o credkeys.Owner, user string, value []byte) (bool, error) {
	if ring == nil {
		return false, credkeys.ErrNoKey
	}
	if err := checkOwner(ctx, tx, o); err != nil {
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

// writeSealed updates row id, or inserts a new row when id is "".
func writeSealed(ctx context.Context, tx pgx.Tx, o credkeys.Owner, id, user string, s credkeys.Sealed) error {
	col, err := ownerColumn(o.Kind)
	if err != nil {
		return err
	}
	if id != "" {
		_, err = tx.Exec(ctx, `update sc_setup.credential_secrets set name=$3,key_id=$4,nonce=$5,ciphertext=$6,changed_by=$7,changed_at=now()
 where tenant_id=$1 and id=$2`, o.Tenant, id, o.Name, s.KeyID, s.Nonce, s.Ciphertext, changedBy(user))
	} else {
		if id, err = recordid.New(PrefixSecret); err != nil {
			return errSecretWrite
		}
		_, err = tx.Exec(ctx, `insert into sc_setup.credential_secrets(id,tenant_id,`+col+`,name,key_id,nonce,ciphertext,changed_by)
 values($1,$2,$3,$4,$5,$6,$7,$8)`, id, o.Tenant, o.ID, o.Name, s.KeyID, s.Nonce, s.Ciphertext, changedBy(user))
	}
	if err != nil {
		return dbFailure(errSecretWrite, err)
	}
	return nil
}

// DeleteSecrets deletes every secret of one owner and counts them.
func DeleteSecrets(ctx context.Context, tx pgx.Tx, tenant string, kind credkeys.OwnerKind, ownerID string) (int64, error) {
	col, err := ownerColumn(kind)
	if err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, "delete from sc_setup.credential_secrets where tenant_id=$1 and "+col+"=$2", tenant, ownerID)
	if err != nil {
		return 0, dbFailure(errSecretDelete, err)
	}
	return tag.RowsAffected(), nil
}

// DeletePrincipalSecrets deletes the secrets of every principal of the
// External Credential row credentialID and counts them.
func DeletePrincipalSecrets(ctx context.Context, tx pgx.Tx, tenant, credentialID string) (int64, error) {
	tag, err := tx.Exec(ctx, `delete from sc_setup.credential_secrets where tenant_id=$1 and principal_id in
 (select id from sc_setup.external_credential_principals where tenant_id=$1 and credential_id=$2)`, tenant, credentialID)
	if err != nil {
		return 0, dbFailure(errSecretDelete, err)
	}
	return tag.RowsAffected(), nil
}
