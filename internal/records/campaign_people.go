package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"sort"
	"strings"
)

func init() {
	h := campaignPersonHook("Contact")
	h.Before = personContactGuard
	h.Load = LoadDefer
	registerHook("Contact", h)
}

// The select and target columns are shared by the initial insert and person updates.
const copyColumns = "name,first_name,last_name,salutation,title,email,phone,description,lead_or_contact_id,lead_or_contact_owner_id,type,street,city,state,postal_code,country,company_or_account,lead_source,mobile_phone"

func personCopyQuery(person string) string {
	common := "SELECT p.name,p.first_name,p.last_name,p.salutation,p.title,p.email,p.phone,p.description,p.id,p.owner_id,"
	source := "'Lead',p.street,p.city,p.state,p.postal_code,p.country,p.company,p.lead_source,NULL FROM public.leads p"
	if person == "Contact" {
		source = "'Contact',p.mailing_street,p.mailing_city,p.mailing_state,p.mailing_postal_code,p.mailing_country,a.name,NULL,p.mobile_phone FROM public.contacts p LEFT JOIN public.accounts a ON a.tenant_id=p.tenant_id AND a.id=p.account_id"
	}
	return common + source + " WHERE p.tenant_id=$1 AND p.id=$2"
}

func loadCampaignCopies(ctx context.Context, db database, p Principal, person, id string, extra map[string]any) error {
	columns := strings.Split(copyColumns, ",")
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	err := db.QueryRow(ctx, personCopyQuery(person)+" FOR SHARE OF p", p.Tenant, id).Scan(targets...)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	}
	if err != nil {
		return dbError(err)
	}
	for i, column := range columns {
		extra[column] = values[i]
	}
	return nil
}
func refreshCampaignCopies(ctx context.Context, db database, p Principal, person, id string) error {
	match := "lead_id=$2 AND contact_id IS NULL"
	if person == "Contact" {
		match = "contact_id=$2"
	}
	where := " WHERE tenant_id=$1 AND " + match
	_, err := db.Exec(ctx, "SELECT id FROM public.campaign_members"+where+" ORDER BY id FOR NO KEY UPDATE", p.Tenant, id)
	if err != nil {
		return dbError(err)
	}
	_, err = db.Exec(ctx, "UPDATE public.campaign_members SET ("+copyColumns+")=("+personCopyQuery(person)+"),system_modstamp=now()"+where, p.Tenant, id)
	return dbError(err)
}

func campaignPersonHook(person string) Hook {
	fields := []string{"Name", "FirstName", "LastName", "Salutation", "Title", "Email", "Phone", "Description", "OwnerId"}
	if person == "Contact" {
		fields = append(fields, "MailingStreet", "MailingCity", "MailingState", "MailingPostalCode", "MailingCountry", "AccountId", "MobilePhone")
	} else {
		fields = append(fields, "Street", "City", "State", "PostalCode", "Country", "Company", "LeadSource")
	}
	return Hook{After: func(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
		if op == "create" {
			return nil
		}
		if person == "Contact" && before["AccountId"] != data["AccountId"] {
			if err := syncActivityAccounts(ctx, db, p, id); err != nil {
				return err
			}
		}
		for _, field := range fields {
			if before[field] != data[field] {
				return refreshCampaignCopies(ctx, db, p, person, id)
			}
		}
		return nil
	}, PrepareDelete: func(ctx context.Context, db database, p Principal, id string) (func() error, error) {
		table, col := "public.leads", "lead_id"
		if person == "Contact" {
			table, col = "public.contacts", "contact_id"
			if err := lockContactAccounts(ctx, db, p, id); err != nil {
				return nil, err
			}
			// Opportunity before Contact, as an Opportunity or Account delete
			// takes them: this serializes with Opportunity deletes before
			// either side locks a shared child or rechecks a shared FK.
			if err := lockContactOpportunities(ctx, db, p, id); err != nil {
				return nil, err
			}
		}
		var locked string
		if err := db.QueryRow(ctx, "SELECT id FROM "+table+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&locked); err != nil {
			return nil, dbError(err)
		}
		if person == "Contact" {
			// Again for links created while the Contact lock was awaited.
			if err := lockContactOpportunities(ctx, db, p, id); err != nil {
				return nil, err
			}
			// restoreLinks will revisit these SetNull rows after the activity cascade.
			if _, err := db.Exec(ctx, "SELECT id FROM public.quotes WHERE tenant_id=$1 AND contact_id=$2 ORDER BY id FOR NO KEY UPDATE", p.Tenant, id); err != nil {
				return nil, dbError(err)
			}
		}
		rows, err := db.Query(ctx, "SELECT campaign_id FROM public.campaign_members WHERE tenant_id=$1 AND "+col+"=$2 ORDER BY id FOR UPDATE", p.Tenant, id)
		if err != nil {
			return nil, dbError(err)
		}
		defer rows.Close()
		var campaigns []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				return nil, dbError(err)
			}
			campaigns = append(campaigns, c)
		}
		if err := rows.Err(); err != nil {
			return nil, dbError(err)
		}
		if person == "Lead" {
			// Both-id memberships already carry the contact's type, owner and copies.
			rows, err := db.Query(ctx, "UPDATE public.campaign_members SET lead_id=NULL,system_modstamp=now() WHERE tenant_id=$1 AND lead_id=$2 AND contact_id IS NOT NULL RETURNING id", p.Tenant, id)
			if err != nil {
				return nil, dbError(err)
			}
			members, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return nil, dbError(err)
			}
			sort.Strings(members)
			for _, m := range members {
				// Undelete puts LeadId back (restore_links).
				clearedByHook(ctx, Link{Object: "CampaignMember", ID: m, Field: "LeadId", Value: id})
			}
		}
		// Email Tasks stay with WhoId null (Plan 52); the rest cascade.
		// Events, then Tasks, are locked here.
		if err := keepEmailTasks(ctx, db, p, id); err != nil {
			return nil, err
		}
		return func() error { return recountCampaigns(ctx, db, p, campaigns...) }, nil
	}}
}
