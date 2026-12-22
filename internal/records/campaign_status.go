package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

func init() {
	registerHook("CampaignMemberStatus", Hook{Before: campaignStatusBefore, After: campaignStatusAfter, BeforeDelete: campaignStatusDelete, Load: LoadDefer})
}

// shareCampaignStatuses holds the campaign's status list steady until the
// transaction ends: a member write that resolved a label commits before a
// rename or delete of that status can check whether it is in use.
func shareCampaignStatuses(ctx context.Context, db database, p Principal, campaignID string) error {
	_, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended('campaign statuses:' || $1::text || ':' || $2::text,0))", p.Tenant, campaignID)
	return dbError(err)
}

// campaignDefaultStatus and campaignStatus read with system access and take
// the shared status-list lock first.
func campaignDefaultStatus(ctx context.Context, db database, p Principal, campaignID string) (label string, responded bool, err error) {
	if err = shareCampaignStatuses(ctx, db, p, campaignID); err != nil {
		return "", false, err
	}
	err = db.QueryRow(ctx, "SELECT label,has_responded FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND is_default", p.Tenant, campaignID).Scan(&label, &responded)
	return label, responded, dbError(err)
}

func campaignStatus(ctx context.Context, db database, p Principal, campaignID, label string) (found bool, responded bool, err error) {
	if err = shareCampaignStatuses(ctx, db, p, campaignID); err != nil {
		return false, false, err
	}
	err = db.QueryRow(ctx, "SELECT has_responded FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND label=$3", p.Tenant, campaignID, label).Scan(&responded)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, responded, dbError(err)
}

type storedCampaignStatus struct {
	campaign, label string
	isDefault       bool
}

// Serialize changes to a campaign's status list even when the new row
// doesn't exist yet. Read the current state after acquiring the lock.
func lockCampaignStatus(ctx context.Context, db database, p Principal, id, campaign string) (storedCampaignStatus, error) {
	s := storedCampaignStatus{campaign: campaign}
	if id != "" {
		err := db.QueryRow(ctx, "SELECT campaign_id FROM public.campaign_member_statuses WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&s.campaign)
		if err != nil {
			return s, dbError(err)
		}
	}
	_, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('campaign statuses:' || $1::text || ':' || $2::text,0))", p.Tenant, s.campaign)
	if err == nil && id != "" {
		// Status edits can refresh several members. Lock those members in the
		// same order as person refreshes and cascading deletes, before the status.
		_, err = db.Exec(ctx, "SELECT id FROM public.campaign_members WHERE tenant_id=$1 AND campaign_id=$2 AND status=(SELECT label FROM public.campaign_member_statuses WHERE tenant_id=$1 AND id=$3) ORDER BY id FOR NO KEY UPDATE", p.Tenant, s.campaign, id)
		if err != nil {
			return s, dbError(err)
		}
		err = db.QueryRow(ctx, "SELECT label,is_default FROM public.campaign_member_statuses WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&s.label, &s.isDefault)
	}
	return s, dbError(err)
}

func (s storedCampaignStatus) inUse(ctx context.Context, db database, p Principal) (bool, error) {
	var used bool
	err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM public.campaign_members WHERE tenant_id=$1 AND campaign_id=$2 AND status=$3)", p.Tenant, s.campaign, s.label).Scan(&used)
	return used, dbError(err)
}

func campaignStatusBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	campaign, _ := data["CampaignId"].(string)
	if op == "create" {
		if err := checkLookups(ctx, db, p, "CampaignMemberStatus", map[string]any{"CampaignId": campaign}); err != nil {
			return err
		}
	}
	s, err := lockCampaignStatus(ctx, db, p, id, campaign)
	if err != nil {
		return err
	}
	if label, ok := data["Label"].(string); ok && label != s.label {
		var duplicate bool
		err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND lower(label COLLATE pg_c_utf8)=lower($3 COLLATE pg_c_utf8) AND id<>$4)", p.Tenant, s.campaign, label, id).Scan(&duplicate)
		if err != nil {
			return dbError(err)
		}
		if duplicate {
			return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Name already exists. Enter a unique name.: Member Status", "Label")
		}
		if op == "update" {
			used, err := s.inUse(ctx, db, p)
			if err != nil {
				return err
			}
			if used {
				return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Can’t rename a status assigned to a campaign member. Assign members another status and try again.: Member Status", "Label")
			}
		}
	}
	if value, given := data["IsDefault"]; given {
		if value == true {
			_, err := db.Exec(ctx, "UPDATE public.campaign_member_statuses SET is_default=false,system_modstamp=now() WHERE tenant_id=$1 AND campaign_id=$2 AND id<>$3 AND is_default", p.Tenant, s.campaign, id)
			if err != nil {
				return dbError(err)
			}
		} else if s.isDefault {
			return invalid("FIELD_NOT_UPDATABLE", "You must have a default campaign member status. Set another status as the default and try again.")
		}
	}
	if op == "create" && data["SortOrder"] == nil {
		var next int64
		err := db.QueryRow(ctx, "SELECT coalesce(max(sort_order)::bigint,0)+1 FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2", p.Tenant, s.campaign).Scan(&next)
		if err != nil {
			return dbError(err)
		}
		delete(data, "SortOrder")
		extra["sort_order"] = next
	}
	return nil
}

func campaignStatusDelete(ctx context.Context, db database, p Principal, id string) error {
	s, err := lockCampaignStatus(ctx, db, p, id, "")
	if err != nil {
		return err
	}
	if s.isDefault {
		return invalid("DELETE_FAILED", "We couldn't delete the selected campaign member status because it's the default. Select a new default status first.")
	}
	used, err := s.inUse(ctx, db, p)
	if err != nil {
		return err
	}
	if used {
		return invalid("DELETE_FAILED", "We couldn't delete the selected campaign member status because it's assigned to members of this campaign. Change those members' statuses first.")
	}
	return nil
}

func campaignStatusAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if op != "update" || before["HasResponded"] == data["HasResponded"] {
		return nil
	}
	campaign := data["CampaignId"].(string)
	_, err := db.Exec(ctx, `UPDATE public.campaign_members SET has_responded=$4,system_modstamp=now(),first_responded_date=
 CASE WHEN $4 THEN coalesce(first_responded_date,(now() AT TIME ZONE 'UTC')::date) END
 WHERE tenant_id=$1 AND campaign_id=$2 AND status=$3`, p.Tenant, campaign, data["Label"], data["HasResponded"])
	if err != nil {
		return dbError(err)
	}
	return recountCampaigns(ctx, db, p, campaign)
}
