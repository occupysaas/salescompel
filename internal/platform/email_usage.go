package platform

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultDailySingleEmails is a tenant's daily single-email maximum when it
// has not set its own (D52-17).
const DefaultDailySingleEmails = 5000

// emailTx starts a short transaction scoped to the tenant.
func emailTx(ctx context.Context, s *Store, tenant string) (pgx.Tx, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// emailMax reads the tenant's daily single-email maximum in tx.
func emailMax(ctx context.Context, tx pgx.Tx, tenant string) (max int64, err error) {
	err = tx.QueryRow(ctx, "SELECT coalesce((SELECT daily_single_emails FROM sc_catalog.settings WHERE tenant_id=$1),$2)", tenant, int64(DefaultDailySingleEmails)).Scan(&max)
	return max, err
}

// reserveEmails adds n (n >= 1) to the tenant's single-email count of now's
// UTC day, only when the total stays within the tenant's daily maximum, and
// says whether it did. It is one statement in its own short transaction, so
// concurrent reservations never pass the maximum together, and a refused one
// leaves no row behind that is over it.
func reserveEmails(ctx context.Context, s *Store, tenant string, n int, now time.Time) (bool, error) {
	if n < 1 {
		return false, errors.New("email reservation must be positive")
	}
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	max, err := emailMax(ctx, tx, tenant)
	if err != nil {
		return false, err
	}
	var used int
	err = tx.QueryRow(ctx, `INSERT INTO sc_setup.email_usage(tenant_id,day,used) SELECT $1,$2::date,$3::int WHERE $3::bigint<=$4
		ON CONFLICT (tenant_id,day) DO UPDATE SET used=sc_setup.email_usage.used+$3::int WHERE sc_setup.email_usage.used+$3::bigint<=$4
		RETURNING used`, tenant, now.UTC().Format("2006-01-02"), n, max).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, tx.Commit(ctx)
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// refundEmails takes n back from the count of now's UTC day, never below 0.
func refundEmails(ctx context.Context, s *Store, tenant string, n int, now time.Time) error {
	if n < 1 {
		return errors.New("email refund must be positive")
	}
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "UPDATE sc_setup.email_usage SET used=greatest(used-$3::int,0) WHERE tenant_id=$1 AND day=$2::date",
		tenant, now.UTC().Format("2006-01-02"), n); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// emailUsage returns the count of now's UTC day and the tenant's maximum.
func emailUsage(ctx context.Context, s *Store, tenant string, now time.Time) (used, max int64, err error) {
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	if max, err = emailMax(ctx, tx, tenant); err != nil {
		return 0, 0, err
	}
	err = tx.QueryRow(ctx, "SELECT coalesce((SELECT used FROM sc_setup.email_usage WHERE tenant_id=$1 AND day=$2::date),0)::bigint",
		tenant, now.UTC().Format("2006-01-02")).Scan(&used)
	return used, max, err
}
