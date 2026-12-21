package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

// errEntityLocked is the refusal of a write to a record an approval process
// has locked (D75-11; status and wording assumed).
var errEntityLocked = problem(400, "ENTITY_IS_LOCKED", "The record is locked because it is in an approval process.")

// checkApprovalLock refuses an update or delete of a locked record (Plan 75).
// Users with Modify All Data or Modify All on the object may write it, and so
// do automation saves, which run with Modify All Data (systemPrincipal). A
// process that lets the current approver edit lets a user with a pending
// work item on the request write it as well.
func checkApprovalLock(ctx context.Context, db database, p Principal, o Object, id string) error {
	if metadata.IsSetupObject(o.Name) || p.Perms.Bypass(o.Name, true) {
		return nil
	}
	var editability string
	var approver bool
	err := db.QueryRow(ctx, `SELECT a.record_editability,
  EXISTS(SELECT FROM sc_setup.process_instance_workitem_rows w WHERE w.tenant_id=i.tenant_id AND w.process_instance_id=i.id AND w.actor_id=$3)
 FROM sc_setup.process_instance_rows i JOIN sc_setup.approval_processes a ON a.tenant_id=i.tenant_id AND a.id=i.process_definition_id
 WHERE i.tenant_id=$1 AND i.target_object_id=$2 AND i.locked
 ORDER BY i.status='Pending' DESC, i.created_date DESC LIMIT 1`, p.Tenant, id, p.User).Scan(&editability, &approver)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return dbError(err)
	}
	if editability == "AdminOrCurrentApprover" && approver {
		return nil
	}
	return errEntityLocked
}

// approvalLockOnUpdate is the lock check of an update: the ID is normalized
// first, and an ID that doesn't normalize is left to the existing checks.
func approvalLockOnUpdate(ctx context.Context, db database, p Principal, o Object, id string) error {
	nid, err := normalizeID(p, o.Name, id)
	if err != nil {
		return nil
	}
	return checkApprovalLock(ctx, db, p, o, nid)
}

// checkCascadeLocks refuses a delete whose cascade would take a record that
// is locked in approval: deleting the parent mustn't get round the lock of a
// child that can't be deleted itself.
func checkCascadeLocks(ctx context.Context, db database, p Principal, root string, set binSet) error {
	var ids []string
	for name, rows := range set {
		if metadata.IsSetupObject(name) || p.Perms.Bypass(name, true) {
			continue
		}
		for _, id := range rows {
			if id != root {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var locked bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.process_instance_rows i JOIN sc_setup.approval_processes a ON a.tenant_id=i.tenant_id AND a.id=i.process_definition_id
 WHERE i.tenant_id=$1 AND i.target_object_id=ANY($2) AND i.locked AND NOT (a.record_editability='AdminOrCurrentApprover' AND EXISTS(
  SELECT FROM sc_setup.process_instance_workitem_rows w WHERE w.tenant_id=i.tenant_id AND w.process_instance_id=i.id AND w.actor_id=$3)))`, p.Tenant, ids, p.User).Scan(&locked)
	if err != nil {
		return dbError(err)
	}
	if locked {
		return errEntityLocked
	}
	return nil
}

// Both answer and reassign lock the instance before reading the item in a
// fresh statement. An answer ahead of us may have closed or replaced it.
func lockPendingInstance(ctx context.Context, db database, tenant, item string) error {
	var instance string
	err := db.QueryRow(ctx, `SELECT id FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND status='Pending' AND id=(
SELECT process_instance_id FROM sc_setup.process_instance_workitem_rows WHERE tenant_id=$1 AND id=$2) FOR UPDATE`, tenant, item).Scan(&instance)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "contextId must name a pending approval work item.")
	}
	return dbError(err)
}

func approverRead(ctx context.Context, db database, p Principal, o Object, id, user string) error {
	perms, _, err := policy.LoadPermissions(ctx, db, p.Tenant, user)
	if err != nil {
		return err
	}
	p.User, p.Perms, p.Role = user, perms, ""
	read, _, err := recordAccess(ctx, db, p, o, id, soql.LevelRead)
	if err != nil {
		return err
	}
	if !Readable(p, o.Name) || !read {
		return invalid("INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY", "The assigned approver cannot read this record.")
	}
	return nil
}
