package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
)

// personEmailFields are the opt-out and bounce fields of Contact and Lead
// (Plan 80, D80-15; x-source: docs/compat/plan-80-email-deliverability.md,
// S13). A Lead's bounce fields can only be set by an update. The opt-out is a
// checkbox, which has no field-level security here, so it follows the object
// permission.
func personEmailFields(object string) []Field {
	date := std("EmailBouncedDate", "Email Bounced Date", "email_bounced_date", fieldtype.DateTime, 0)
	reason := std("EmailBouncedReason", "Email Bounced Reason", "email_bounced_reason", fieldtype.Text, 255)
	date.Createable, reason.Createable = object == "Contact", object == "Contact"
	return []Field{
		Complete(setupField("HasOptedOutOfEmail", "Email Opt Out", "has_opted_out_of_email", fieldtype.Checkbox, 0, false, true)),
		Complete(date), Complete(reason),
	}
}

// seedEmailSettings gives a new tenant the access level "all" and a random
// bounce key (D80-02, D80-08). The migration already gave a tenant that had
// no catalog its row; that row, with a level set since, stays.
func seedEmailSettings(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, e := tx.Exec(ctx, `INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key)
 VALUES($1,'all',left(replace(gen_random_uuid()::text,'-',''),12)) ON CONFLICT (tenant_id) DO NOTHING`, tenant)
	return e
}
