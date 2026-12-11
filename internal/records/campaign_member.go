package records

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func init() {
	registerHook("CampaignMember", Hook{Before: campaignMemberBefore, After: campaignMemberAfter, AfterDelete: recountCampaignDelete, Load: LoadDefer})
}
func campaignMemberBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	campaign, _ := data["CampaignId"].(string)
	if op == "create" {
		if err := checkLookups(ctx, db, p, "CampaignMember", data); err != nil {
			return err
		}
		lead, _ := data["LeadId"].(string)
		contact, _ := data["ContactId"].(string)
		if lead == "" && contact == "" {
			return invalid("REQUIRED_FIELD_MISSING", "Attempted to add a campaign member where either the member id 'null' or the campaign id '"+campaign[:min(15, len(campaign))]+"' is null.")
		}
		if contact == "" {
			var converted bool
			if err := db.QueryRow(ctx, "SELECT is_converted FROM public.leads WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, lead).Scan(&converted); err != nil {
				return dbError(err)
			}
			if converted {
				return invalid("CANNOT_UPDATE_CONVERTED_LEAD", "cannot reference converted lead")
			}
		}
		if lead != "" && contact != "" {
			var matches bool
			err := db.QueryRow(ctx, "SELECT converted_contact_id IS NOT DISTINCT FROM $3 FROM public.leads WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, lead, contact).Scan(&matches)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return dbError(err)
			}
			if !matches {
				return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Contact must be the lead's converted contact", "ContactId")
			}
		}
		person, personID := "Lead", lead
		if contact != "" {
			person, personID = "Contact", contact
		}
		if err := loadCampaignCopies(ctx, db, p, person, personID, extra); err != nil {
			return err
		}
	} else {
		if _, sent := data["Status"]; !sent {
			return nil
		}
		if err := db.QueryRow(ctx, "SELECT campaign_id FROM public.campaign_members WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&campaign); err != nil {
			return dbError(err)
		}
	}
	label, _ := data["Status"].(string)
	found, responded, err := campaignStatus(ctx, db, p, campaign, label)
	if err != nil {
		return err
	}
	if !found {
		label, responded, err = campaignDefaultStatus(ctx, db, p, campaign)
		if err != nil {
			return err
		}
	}
	data["Status"] = label
	extra["has_responded"] = responded
	var date *time.Time
	if responded && op == "update" {
		if err := db.QueryRow(ctx, "SELECT first_responded_date FROM public.campaign_members WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&date); err != nil {
			return dbError(err)
		}
	}
	if responded && date == nil {
		today := time.Now().UTC()
		date = &today
	}
	extra["first_responded_date"] = date
	return nil
}

func campaignMemberAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if campaign, _ := data["CampaignId"].(string); deferDerived(ctx, p, "Campaign", campaign) {
		return nil
	}
	return recountCampaignDelete(ctx, db, p, id, data)
}
