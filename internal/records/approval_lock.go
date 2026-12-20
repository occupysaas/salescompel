package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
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
