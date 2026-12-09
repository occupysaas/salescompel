package records

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/soql"
)

// Conversion recounts all affected campaigns together, after marking the lead
// converted. The intermediate opportunity create must not lock a campaign early.
type conversionRecountKey struct{}

func (t *Tx) leadCampaigns(ctx context.Context, lead string) ([]string, error) {
	rows, err := t.db.Query(ctx, `SELECT campaign_id FROM public.campaign_members
 WHERE tenant_id=$1 AND lead_id=$2 ORDER BY created_date DESC,id DESC`, t.principal.Tenant, lead)
	if err != nil {
		return nil, dbError(err)
	}
	campaigns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return campaigns, dbError(err)
}

func (t *Tx) readableConversionCampaign(ctx context.Context, campaigns []string) (string, error) {
	if len(campaigns) == 0 || !Readable(t.principal, "Campaign") {
		return "", nil
	}
	o, err := t.catalog.Object("Campaign")
	if err != nil {
		return "", err
	}
	for _, id := range campaigns {
		read, _, err := recordAccess(ctx, t.db, t.principal, o, id, soql.LevelRead)
		if err != nil {
			return "", err
		}
		if read {
			return id, nil
		}
	}
	return "", nil
}

func (t *Tx) moveConversionMembers(ctx context.Context, lead, contact string) error {
	// Include existing contact members: an overwrite of the contact's lead
	// source can refresh their copies later in this transaction.
	_, err := t.db.Exec(ctx, `SELECT id FROM public.campaign_members
 WHERE tenant_id=$1 AND (contact_id=$2 OR lead_id=$3) ORDER BY id FOR NO KEY UPDATE`, t.principal.Tenant, contact, lead)
	if err != nil {
		return dbError(err)
	}
	_, err = t.db.Exec(ctx, `UPDATE public.campaign_members m SET contact_id=$2,system_modstamp=now(),(`+copyColumns+`)= (`+personCopyQuery("Contact")+`)
 WHERE m.tenant_id=$1 AND m.lead_id=$3 AND NOT EXISTS (
 SELECT FROM public.campaign_members c WHERE c.tenant_id=m.tenant_id AND c.campaign_id=m.campaign_id AND c.contact_id=$2)`, t.principal.Tenant, contact, lead)
	return dbError(err)
}
