package records

import (
	"context"

	"salescompel/internal/recordid"
)

func init() {
	registerHook("Campaign", Hook{Before: campaignTree.before, After: campaignAfter, Load: LoadSkip})
}

// campaignTree is the campaign hierarchy: acyclic and at most five levels.
var campaignTree = hierarchy{object: "Campaign", table: "public.campaigns", lock: "campaign hierarchy", levels: 5,
	cycle: func() error {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Campaign hierarchy cannot contain a cycle", "ParentId")
	},
	deep: campaignDepthError}

func campaignDepthError() error {
	return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Campaign hierarchy cannot exceed five levels", "ParentId")
}

func campaignAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if op != "create" || p.Load {
		return nil // a load brings the source's statuses as data
	}
	sent, err := recordid.New("01Y")
	if err != nil {
		return err
	}
	responded, err := recordid.New("01Y")
	if err != nil {
		return err
	}
	user, err := auditUser(ctx, db, p)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO public.campaign_member_statuses(tenant_id,campaign_id,id,label,sort_order,is_default,has_responded,created_by_id,last_modified_by_id)
 VALUES ($1,$2,$3,'Sent',1,true,false,$5,$5),($1,$2,$4,'Responded',2,false,true,$5,$5)`, p.Tenant, id, sent, responded, user)
	return dbError(err)
}
