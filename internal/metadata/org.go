package metadata

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// OrgDefaults are the tenant's default time zone, locale and language, the
// values a new CLI user starts from. An empty value is left unchanged.
// DailyAPIRequests, when positive, is the tenant's daily API request maximum
// reported by /limits; requests over it are refused (D48-23). Zero leaves it
// unchanged.
// DailyBulkBatches and DailyBulkQueryJobs, when positive, are the tenant's
// daily Bulk maxima reported by /limits; new jobs over them are refused
// (D48-25). Zero leaves one unchanged, and DefaultLimit takes the tenant's
// own value away, so the built-in default holds again.
type OrgDefaults struct {
	TimeZone, Locale, Language           string
	DailyAPIRequests                     int
	DailyBulkBatches, DailyBulkQueryJobs int
	// DailySingleEmails is the tenant's daily single-email maximum, with the
	// same rules as the Bulk maxima (D52-17).
	DailySingleEmails int
	// DailyMassEmails is the tenant's daily list email maximum, with the
	// same rules (Plan 80, D80-18).
	DailyMassEmails int
	// EmailAccess is the tenant's email access level: none, system or all
	// (Plan 80, D80-06).
	EmailAccess string
}

// EmailAccessLevels are the values of OrgDefaults.EmailAccess.
var EmailAccessLevels = []string{"none", "system", "all"}

// DefaultLimit, as a daily Bulk maximum of OrgDefaults, stands for "no value
// of the tenant's own".
const DefaultLimit = -1

// SetOrgDefaults changes the org defaults shown on Organization. Existing
// users keep their own settings (spec "Time zone, locale and language").
func SetOrgDefaults(ctx context.Context, p *pgxpool.Pool, tenant string, d OrgDefaults) error {
	for _, c := range []struct {
		value, name string
		allowed     []string
	}{{d.TimeZone, "time zone", TimeZoneSidKeys}, {d.Locale, "locale", LocaleSidKeys}, {d.Language, "language", LanguageLocaleKeys}, {d.EmailAccess, "email access level", EmailAccessLevels}} {
		if c.value != "" && !slices.Contains(c.allowed, c.value) {
			return errors.New("unsupported " + c.name + ": " + c.value)
		}
	}
	if d.DailyAPIRequests < 0 || d.DailyBulkBatches < DefaultLimit || d.DailyBulkQueryJobs < DefaultLimit || d.DailySingleEmails < DefaultLimit || d.DailyMassEmails < DefaultLimit {
		return errors.New("a daily limit must be a positive integer")
	}
	if d == (OrgDefaults{}) {
		return errors.New("no org defaults given")
	}
	return ownerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE sc_catalog.settings SET time_zone_sid_key=coalesce(nullif($2,''),time_zone_sid_key),
			default_locale_sid_key=coalesce(nullif($3,''),default_locale_sid_key),language_locale_key=coalesce(nullif($4,''),language_locale_key),
			daily_api_requests=coalesce(nullif($5::int,0),daily_api_requests),
			daily_bulk_batches=CASE WHEN $6::int=$8 THEN NULL ELSE coalesce(nullif($6::int,0),daily_bulk_batches) END,
			daily_bulk_query_jobs=CASE WHEN $7::int=$8 THEN NULL ELSE coalesce(nullif($7::int,0),daily_bulk_query_jobs) END,
			daily_single_emails=CASE WHEN $9::int=$8 THEN NULL ELSE coalesce(nullif($9::int,0),daily_single_emails) END,
			daily_mass_emails=CASE WHEN $10::int=$8 THEN NULL ELSE coalesce(nullif($10::int,0),daily_mass_emails) END
			WHERE tenant_id=$1`, tenant, d.TimeZone, d.Locale, d.Language, d.DailyAPIRequests, d.DailyBulkBatches, d.DailyBulkQueryJobs, DefaultLimit, d.DailySingleEmails, d.DailyMassEmails)
		if e == nil && tag.RowsAffected() == 1 && d.EmailAccess != "" {
			tag, e = tx.Exec(ctx, "UPDATE sc_flow.email_settings SET access_level=$2 WHERE tenant_id=$1", tenant, d.EmailAccess)
		}
		if e == nil && tag.RowsAffected() != 1 {
			e = errors.New("tenant is not provisioned")
		}
		return e
	})
}
