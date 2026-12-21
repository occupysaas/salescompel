package records

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// approvalWrite is the one API write to the approval objects: an update of a
// work item's ActorId reassigns it (D75-12). An admin (Modify All Data or
// Modify All on the record's object) or the current approver may reassign;
// the old approver gets a Reassigned step and OriginalActorId stays.
func approvalWrite(ctx context.Context, db database, p Principal, op, object, id string, data map[string]any) (string, error) {
	if op != "update" || !metadata.IsApprovalWorkitem(object) {
		return "", errInsufficientAccess
	}
	nid, err := normalizeID(p, object, id)
	if err != nil {
		return "", dbError(pgx.ErrNoRows)
	}
	var actor any
	for k, v := range data {
		if !strings.EqualFold(k, "ActorId") {
			return "", fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Only ActorId can be changed on an approval work item.", k)
		}
		actor = v
	}
	if actor == nil {
		return nid, nil
	}
	if err = lockPendingInstance(ctx, db, p.Tenant, nid); err != nil {
		return "", err
	}
	var current, original, inst, target string
	var index int
	var started time.Time
	err = db.QueryRow(ctx, `SELECT w.actor_id,w.original_actor_id,w.process_instance_id,w.step_index,w.created_date,i.target_object_id
 FROM sc_setup.process_instance_workitem_rows w JOIN sc_setup.process_instance_rows i ON i.tenant_id=w.tenant_id AND i.id=w.process_instance_id
 WHERE w.tenant_id=$1 AND w.id=$2 FOR UPDATE OF w`, p.Tenant, nid).Scan(&current, &original, &inst, &index, &started, &target)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", dbError(err)
	}
	if err != nil {
		return "", dbError(err)
	}
	o, ok := p.Catalog.ObjectByPrefix(target[:3])
	admin := p.Perms.System().ModifyAllData || ok && p.Perms.Bypass(o.Name, true)
	if !admin && current != p.User {
		return "", errInsufficientAccess
	}
	name, _ := actor.(string)
	var next string
	err = db.QueryRow(ctx, `SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND is_active AND (id=$2 OR length($2)=15 AND left(id,15)=$2)`, p.Tenant, name).Scan(&next)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fieldProblem("INVALID_CROSS_REFERENCE_KEY", "ActorId must name an active user.", "ActorId")
	}
	if err != nil {
		return "", dbError(err)
	}
	if !ok {
		return "", errObjectNotFound
	}
	if err = approverRead(ctx, db, p, o, target, next); err != nil {
		return "", err
	}
	if next == current {
		return nid, nil
	}
	now := requestTime(ctx)
	sid, err := recordid.New("04h")
	if err != nil {
		return "", err
	}
	if _, err = db.Exec(ctx, `INSERT INTO sc_setup.process_instance_step_rows(tenant_id,id,process_instance_id,actor_id,original_actor_id,step_status,step_index,started_date,created_date,created_by_id)
 VALUES($1,$2,$3,$4,$5,'Reassigned',$6,$7,$8,$9)`, p.Tenant, sid, inst, current, original, index, started, now, p.User); err != nil {
		return "", dbError(err)
	}
	if _, err = db.Exec(ctx, `UPDATE sc_setup.process_instance_workitem_rows SET actor_id=$3,last_modified_date=$4,last_modified_by_id=$5 WHERE tenant_id=$1 AND id=$2`,
		p.Tenant, nid, next, now, p.User); err != nil {
		return "", dbError(err)
	}
	return nid, nil
}
