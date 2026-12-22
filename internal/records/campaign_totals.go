package records

import "context"

// Direct writes and cascades share the load's collector. The derived
// phase calls recountCampaignsNow so it does not defer its own work.
func recountCampaigns(ctx context.Context, db database, p Principal, ids ...string) error {
	if deferDerived(ctx, p, "Campaign", ids...) {
		return nil
	}
	return recountCampaignsNow(ctx, db, p, ids...)
}

// Opportunity amounts are converted into each campaign's currency in a
// multi-currency tenant (D54-15); without currencies the factor is 1.
// Acquire all campaign locks last, in id order. The separate UPDATE takes a
// fresh READ COMMITTED snapshot after any competing writer commits.
func recountCampaignsNow(ctx context.Context, db database, p Principal, ids ...string) error {
	var campaigns []string
	for _, id := range ids {
		if id != "" {
			campaigns = append(campaigns, id)
		}
	}
	if len(campaigns) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, "SELECT id FROM public.campaigns WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id FOR NO KEY UPDATE", p.Tenant, campaigns)
	if err != nil {
		return dbError(err)
	}
	_, err = db.Exec(ctx, `UPDATE public.campaigns c SET
 (number_of_leads, number_of_converted_leads, number_of_contacts, number_of_responses)=
 (SELECT count(m.lead_id),count(*) FILTER (WHERE l.is_converted),count(m.contact_id),count(*) FILTER (WHERE m.has_responded)
 FROM public.campaign_members m LEFT JOIN public.leads l ON l.tenant_id=m.tenant_id AND l.id=m.lead_id
 WHERE m.tenant_id=c.tenant_id AND m.campaign_id=c.id),
 (number_of_opportunities, number_of_won_opportunities, amount_all_opportunities, amount_won_opportunities)=
 (SELECT count(*),count(*) FILTER (WHERE o.is_won),coalesce(sum(o.amount*coalesce(cr.conversion_rate,1)/coalesce(r.conversion_rate,1)),0),
  coalesce(sum(o.amount*coalesce(cr.conversion_rate,1)/coalesce(r.conversion_rate,1)) FILTER (WHERE o.is_won),0)
 FROM public.opportunities o
 LEFT JOIN sc_setup.currency_types r ON r.tenant_id=o.tenant_id AND r.iso_code=o.currency_iso_code
 LEFT JOIN sc_setup.currency_types cr ON cr.tenant_id=c.tenant_id AND cr.iso_code=c.currency_iso_code
 WHERE o.tenant_id=c.tenant_id AND o.campaign_id=c.id),
 system_modstamp=now()
 WHERE c.tenant_id=$1 AND c.id=ANY($2)`, p.Tenant, campaigns)
	return dbError(err)
}

func recountCampaignDelete(ctx context.Context, db database, p Principal, id string, before map[string]any) error {
	campaign, _ := before["CampaignId"].(string)
	return recountCampaigns(ctx, db, p, campaign)
}
