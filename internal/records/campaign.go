package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

func init() {
	registerHook("Campaign", Hook{Before: campaignHierarchy, After: campaignAfter, Load: LoadSkip})
}

func campaignHierarchy(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	parent, _ := data["ParentId"].(string)
	if parent == "" {
		return nil
	}
	if err := checkLookups(ctx, db, p, "Campaign", map[string]any{"ParentId": parent}); err != nil {
		return err
	}
	// Reparents exclude other hierarchy walks. Concurrent child inserts may
	// collect the same stable path and share its row locks.
	hierarchyLock := "pg_advisory_xact_lock_shared"
	rowLock := "FOR SHARE"
	var ancestors []string
	if op == "update" {
		hierarchyLock = "pg_advisory_xact_lock"
		rowLock = "FOR NO KEY UPDATE"
		ancestors = append(ancestors, id)
	}
	if _, err := db.Exec(ctx, "SELECT "+hierarchyLock+"(hashtextextended('campaign hierarchy:' || $1, 0))", p.Tenant); err != nil {
		return dbError(err)
	}
	depth := 1
	for parent != "" {
		if parent == id {
			return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Campaign hierarchy cannot contain a cycle", "ParentId")
		}
		ancestors = append(ancestors, parent)
		depth++
		if depth > 5 {
			return campaignDepthError()
		}
		var next *string
		err := db.QueryRow(ctx, "SELECT parent_id FROM public.campaigns WHERE tenant_id=$1 AND id=$2", p.Tenant, parent).Scan(&next)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
		}
		if err != nil {
			return dbError(err)
		}
		if next == nil {
			break
		}
		parent = *next
	}
	locked, err := db.Exec(ctx, "SELECT id FROM public.campaigns WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id "+rowLock, p.Tenant, ancestors)
	if err != nil {
		return dbError(err)
	}
	if locked.RowsAffected() != int64(len(ancestors)) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	}
	if op == "update" {
		var deepest int
		err := db.QueryRow(ctx, `WITH RECURSIVE descendants(id,depth) AS (
 SELECT id,1 FROM public.campaigns WHERE tenant_id=$1 AND parent_id=$2
 UNION ALL SELECT c.id,d.depth+1 FROM descendants d JOIN public.campaigns c ON c.tenant_id=$1 AND c.parent_id=d.id
 ) SELECT coalesce(max(depth),0) FROM descendants`, p.Tenant, id).Scan(&deepest)
		if err != nil {
			return dbError(err)
		}
		if depth+deepest > 5 {
			return campaignDepthError()
		}
	}
	return nil
}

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
