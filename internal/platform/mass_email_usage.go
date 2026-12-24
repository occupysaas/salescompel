package platform

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultDailyMassEmails is a tenant's daily list email maximum when it has
// not set its own (Plan 80, D80-18). It is counted apart from single email.
const DefaultDailyMassEmails = 5000

// massEmailMax reads the tenant's daily list email maximum in tx.
func massEmailMax(ctx context.Context, tx pgx.Tx, tenant string) (max int64, err error) {
	err = tx.QueryRow(ctx, "SELECT coalesce((SELECT daily_mass_emails FROM sc_catalog.settings WHERE tenant_id=$1),$2)", tenant, int64(DefaultDailyMassEmails)).Scan(&max)
	return max, err
}

// emailDayOf is the UTC day that a charge made at now belongs to (D80-18).
func emailDayOf(now time.Time) string { return now.UTC().Format("2006-01-02") }

// reserveMassEmails adds n to the tenant's list email count of now's UTC day,
// only when the total stays within the tenant's daily maximum, and says
// whether it did. It runs in the caller's transaction, which must be scoped
// to the tenant, so a rollback gives the charge back. It is one statement:
// concurrent reservations never pass the maximum together, and a refused one
// leaves no row behind. A new day's row starts single email's count at 0.
// The day's usage row, shared with single email, stays locked until the
// caller's transaction ends, also after a refusal: make the charge the last
// write before the commit, so no flow's single email waits on it.
// Zero is a valid charge (a list whose people were all skipped) and writes
// nothing.
func reserveMassEmails(ctx context.Context, tx pgx.Tx, tenant string, n int, now time.Time) (bool, error) {
	if n < 0 {
		return false, errors.New("list email reservation must not be negative")
	}
	if n == 0 {
		return true, nil
	}
	max, err := massEmailMax(ctx, tx, tenant)
	if err != nil {
		return false, err
	}
	var used int
	err = tx.QueryRow(ctx, `INSERT INTO sc_setup.email_usage(tenant_id,day,used,mass_used) SELECT $1,$2::date,0,$3::int WHERE $3::bigint<=$4
		ON CONFLICT (tenant_id,day) DO UPDATE SET mass_used=sc_setup.email_usage.mass_used+$3::int WHERE sc_setup.email_usage.mass_used+$3::bigint<=$4
		RETURNING mass_used`, tenant, emailDayOf(now), n, max).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// refundMassEmails takes n back from the list email count of the day that was
// charged (day is any time within it), never below 0, in the caller's
// transaction.
func refundMassEmails(ctx context.Context, tx pgx.Tx, tenant string, n int, day time.Time) error {
	if n < 1 {
		return errors.New("list email refund must be positive")
	}
	_, err := tx.Exec(ctx, "UPDATE sc_setup.email_usage SET mass_used=greatest(mass_used-$3::int,0) WHERE tenant_id=$1 AND day=$2::date",
		tenant, emailDayOf(day), n)
	return err
}

// massEmailUsage returns the list email count of now's UTC day and the
// tenant's maximum.
func massEmailUsage(ctx context.Context, s *Store, tenant string, now time.Time) (used, max int64, err error) {
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	if max, err = massEmailMax(ctx, tx, tenant); err != nil {
		return 0, 0, err
	}
	err = tx.QueryRow(ctx, "SELECT coalesce((SELECT mass_used FROM sc_setup.email_usage WHERE tenant_id=$1 AND day=$2::date),0)::bigint",
		tenant, emailDayOf(now)).Scan(&used)
	return used, max, err
}
