package credentials

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/credkeys"
)

// Key rotation (D104-28; spec "Secrets", Rotation) re-seals every secret that
// a key other than the ring's first one sealed. It runs as the owner, one
// tenant at a time in tenant-scoped transactions, since forced row-level
// security hides other tenants' rows. A row is updated only when it still
// holds what was read, so a secret written meanwhile (by Setup or a deploy)
// is never overwritten with the older value.

// DefaultRotateBatch is the number of secrets one rotation transaction reads
// and re-seals.
const DefaultRotateBatch = 100

// ErrRotateIncomplete reports that secrets remain under a key other than the
// first after the run: they could not be opened, or were written meanwhile
// by a process that still seals with an older key. The counts say which keys.
var ErrRotateIncomplete = errors.New("some credential secrets are still sealed with a key other than the first; the old key cannot be removed yet")

// Rotation holds the options of RotateKeys.
type Rotation struct {
	// Batch is the number of rows per transaction; 0 or less means
	// DefaultRotateBatch.
	Batch int
	// only, set by tests, limits the run to these tenants; nil means every
	// tenant.
	only []string
	// beforeUpdate, set by tests, runs in each batch after its rows are read
	// and before they are updated.
	beforeUpdate func(ctx context.Context, tenant string)
}

// RotateReport counts what a rotation did. Keys counts the secrets per key
// id after the run, over every tenant; Counted is false when the run stopped
// before that count, and then Keys and the other counts cover only the
// batches committed so far.
type RotateReport struct {
	Resealed   int64
	Changed    int64
	Unreadable int64
	Keys       map[string]int64
	Counted    bool
}

type storedSecret struct {
	id, name  string
	named     *string
	principal *string
	sealed    credkeys.Sealed
}

func (s storedSecret) owner(tenant string) credkeys.Owner {
	if s.named != nil {
		return credkeys.Owner{Tenant: tenant, Kind: credkeys.OwnerNamedCredential, ID: *s.named, Name: s.name}
	}
	if s.principal != nil {
		return credkeys.Owner{Tenant: tenant, Kind: credkeys.OwnerPrincipal, ID: *s.principal, Name: s.name}
	}
	return credkeys.Owner{}
}

// RotateKeys re-seals every secret of every tenant with ring's first key.
// pool is the owner's. Without a key it changes nothing and returns
// credkeys.ErrNoKey. It returns ErrRotateIncomplete, with the report, when a
// secret is left under another key.
func RotateKeys(ctx context.Context, pool *pgxpool.Pool, ring *credkeys.Ring, opt Rotation) (RotateReport, error) {
	rep := RotateReport{Keys: map[string]int64{}}
	primary := ring.Primary()
	if primary == "" {
		return rep, credkeys.ErrNoKey
	}
	batch := opt.Batch
	if batch <= 0 {
		batch = DefaultRotateBatch
	}
	tenants := opt.only
	if tenants == nil {
		var err error
		if tenants, err = listTenants(ctx, pool); err != nil {
			return rep, err
		}
	}
	for _, tenant := range tenants {
		if err := rotateTenant(ctx, pool, ring, tenant, batch, opt.beforeUpdate, &rep); err != nil {
			return rep, fmt.Errorf("tenant %s: %w", tenant, err)
		}
	}
	counts := map[string]int64{}
	for _, tenant := range tenants {
		if err := countKeys(ctx, pool, tenant, counts); err != nil {
			return rep, fmt.Errorf("tenant %s: %w", tenant, err)
		}
	}
	rep.Keys, rep.Counted = counts, true
	for id, n := range rep.Keys {
		if id != primary && n > 0 {
			return rep, ErrRotateIncomplete
		}
	}
	return rep, nil
}

func listTenants(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `select id from public.tenants order by id COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// scopedTx runs fn in a READ COMMITTED transaction scoped to tenant: the
// update-if-unchanged check relies on a re-read of a row written meanwhile.
func scopedTx(ctx context.Context, pool *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}

// rotateTenant re-seals one tenant's secrets, batch rows per transaction,
// in id order. A row that can't be opened is counted and left; paging by id
// moves past it. Each batch takes the tenant's credential lock (35104)
// first, as deploys, deletes and the conversion do after their own earlier
// locks, so a batch never holds secret rows that such a writer locks in
// another order.
func rotateTenant(ctx context.Context, pool *pgxpool.Pool, ring *credkeys.Ring, tenant string, batch int,
	hook func(context.Context, string), rep *RotateReport) error {
	primary := ring.Primary()
	last := ""
	for {
		var read int
		var resealed, changed, unreadable int64
		err := scopedTx(ctx, pool, tenant, func(tx pgx.Tx) error {
			if err := Lock(ctx, tx, tenant); err != nil {
				return err
			}
			rows, err := readBatch(ctx, tx, tenant, primary, last, batch)
			if err != nil {
				return err
			}
			read = len(rows)
			if read == 0 {
				return nil
			}
			last = rows[read-1].id
			next := make([]credkeys.Sealed, len(rows))
			ok := make([]bool, len(rows))
			for i, r := range rows {
				o := r.owner(tenant)
				plain, err := ring.Open(o, r.sealed)
				if err != nil {
					unreadable++
					continue
				}
				next[i], err = ring.Seal(o, plain)
				clear(plain)
				if err != nil {
					return err
				}
				ok[i] = true
			}
			if hook != nil {
				hook(ctx, tenant)
			}
			for i, r := range rows {
				if !ok[i] {
					continue
				}
				done, err := updateIfUnchanged(ctx, tx, tenant, r, next[i])
				if err != nil {
					return err
				}
				if done {
					resealed++
				} else {
					changed++
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		rep.Resealed += resealed
		rep.Changed += changed
		rep.Unreadable += unreadable
		if read < batch {
			return nil
		}
	}
}

func readBatch(ctx context.Context, tx pgx.Tx, tenant, primary, after string, batch int) ([]storedSecret, error) {
	rows, err := tx.Query(ctx, `select id,name,named_credential_id,principal_id,key_id,nonce,ciphertext from sc_setup.credential_secrets
 where tenant_id=$1 and key_id<>$2 and id COLLATE "C">$3 order by id COLLATE "C" limit $4`, tenant, primary, after, batch)
	if err != nil {
		return nil, dbFailure(errSecretRead, err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (storedSecret, error) {
		var s storedSecret
		err := row.Scan(&s.id, &s.name, &s.named, &s.principal, &s.sealed.KeyID, &s.sealed.Nonce, &s.sealed.Ciphertext)
		return s, err
	})
	if err != nil {
		return nil, dbFailure(errSecretRead, err)
	}
	return out, nil
}

// updateIfUnchanged writes the new seal only when the row still holds what
// was read: the same owner, name, key id, nonce and ciphertext. changed_at
// and changed_by stay: the value is the same, so a token cached under the
// row's (id, changed_at) stays valid (D104-03).
func updateIfUnchanged(ctx context.Context, tx pgx.Tx, tenant string, r storedSecret, s credkeys.Sealed) (bool, error) {
	tag, err := tx.Exec(ctx, `update sc_setup.credential_secrets set key_id=$3,nonce=$4,ciphertext=$5
 where tenant_id=$1 and id=$2 and name=$6 and named_credential_id is not distinct from $7 and principal_id is not distinct from $8
 and key_id=$9 and nonce=$10 and ciphertext=$11`,
		tenant, r.id, s.KeyID, s.Nonce, s.Ciphertext, r.name, r.named, r.principal, r.sealed.KeyID, r.sealed.Nonce, r.sealed.Ciphertext)
	if err != nil {
		return false, dbFailure(errSecretWrite, err)
	}
	return tag.RowsAffected() == 1, nil
}

func countKeys(ctx context.Context, pool *pgxpool.Pool, tenant string, keys map[string]int64) error {
	return scopedTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "select key_id,count(*) from sc_setup.credential_secrets where tenant_id=$1 group by key_id", tenant)
		if err != nil {
			return dbFailure(errSecretRead, err)
		}
		var id string
		var n int64
		_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error {
			keys[id] += n
			return nil
		})
		if err != nil {
			return dbFailure(errSecretRead, err)
		}
		return nil
	})
}
