package records

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/approval"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/soql"
	"salescompel/internal/workflow"
)

// ApprovalRequest is one request of POST process/approvals (Plan 75).
// ActionType is Submit, Approve, Reject or Removed. ContextID is the record
// for Submit and the work item otherwise.
type ApprovalRequest struct {
	ActionType        string
	ContextID         string
	ContextActorID    string
	Comments          string
	NextApproverIDs   []string
	Process           string
	SkipEntryCriteria bool
}

// ApprovalResult is the outcome of one request.
type ApprovalResult struct {
	ActorIDs       []string
	EntityID       string
	InstanceID     string
	InstanceStatus string
	NewWorkitemIDs []string
}

// Error codes of the process call (SOAP API process()).
func errAlreadyInProcess() error {
	return invalid("ALREADY_IN_PROCESS", "This record is already in an approval process.")
}
func errNoApplicableProcess() error {
	return invalid("NO_APPLICABLE_PROCESS", "No applicable approval process was found.")
}

// ProcessApproval runs one request in a savepoint: a refused request rolls
// back alone, as a failed request of the REST resource does. A refusal is
// returned as an *APIError.
func (t *Tx) ProcessApproval(ctx context.Context, r ApprovalRequest, now time.Time) (ApprovalResult, error) {
	ctx = UnitContext(WithRequestTime(ctx, now), t.db)
	u := unit(ctx)
	masters, entries, checks := maps.Clone(u.masters), maps.Clone(u.entries), u.postCommitChecks
	restoreCredit := emailRollbackCredit(t.db)
	var out ApprovalResult
	err := pgx.BeginFunc(ctx, t.db, func(sp pgx.Tx) error {
		attempt := *t
		attempt.db = sp
		run := &approvalRun{t: &attempt, now: now, caller: t.principal}
		var err error
		if out, err = run.do(ctx, r); err != nil {
			return err
		}
		return attempt.EndChunk(ctx)
	})
	if err != nil {
		restoreCredit()
		u.masters, u.entries, u.postCommitChecks = masters, entries, checks
		var chunk *ChunkError
		if errors.As(err, &chunk) && len(chunk.Failures) > 0 {
			err = chunk.Failures[0].Err
		}
		return ApprovalResult{}, err
	}
	return out, nil
}

// approvalRun is one request's work.
type approvalRun struct {
	t       *Tx
	now     time.Time
	caller  Principal
	process approval.Process
	object  Object
	target  string
	inst    string
	created []string
	status  string
	entered bool // a step has had approvers in this request or before
}

func (a *approvalRun) db() pgx.Tx { return a.t.db }

func (a *approvalRun) do(ctx context.Context, r ApprovalRequest) (ApprovalResult, error) {
	var err error
	if utf8.RuneCountInString(r.Comments) > 4000 {
		return ApprovalResult{}, fieldProblem("STRING_TOO_LONG", "Comments cannot exceed 4000 characters.", "comments")
	}
	switch r.ActionType {
	case "Submit":
		err = a.submit(ctx, r)
	case "Approve", "Reject", "Removed":
		err = a.answer(ctx, r)
	default:
		return ApprovalResult{}, invalid("INVALID_OPERATION", "actionType must be Submit, Approve, Reject or Removed.")
	}
	if err != nil {
		return ApprovalResult{}, err
	}
	res := ApprovalResult{EntityID: a.target, InstanceID: a.inst, InstanceStatus: a.status, NewWorkitemIDs: a.created}
	if res.NewWorkitemIDs == nil {
		res.NewWorkitemIDs = []string{}
	}
	rows, err := a.db().Query(ctx, `SELECT actor_id FROM sc_setup.process_instance_workitem_rows
 WHERE tenant_id=$1 AND process_instance_id=$2 ORDER BY created_date,id`, a.caller.Tenant, a.inst)
	if err != nil {
		return ApprovalResult{}, dbError(err)
	}
	res.ActorIDs, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return res, dbError(err)
}

// recordOf finds the object of a record ID the caller can read.
func (a *approvalRun) recordOf(ctx context.Context, id string) (Object, string, error) {
	if len(id) < 15 {
		return Object{}, "", dbError(pgx.ErrNoRows)
	}
	o, ok := a.t.catalog.ObjectByPrefix(id[:3])
	if !ok || metadata.IsSetupObject(o.Name) {
		return Object{}, "", invalid("INVALID_CROSS_REFERENCE_KEY", "The record can't be submitted for approval.")
	}
	nid, err := recordid.Normalize(o.Prefix, id)
	if err != nil {
		return Object{}, "", dbError(pgx.ErrNoRows)
	}
	if !Readable(a.caller, o.Name) {
		return Object{}, "", errObjectNotFound
	}
	if err = requireAccess(ctx, a.db(), a.caller, o, nid, soql.LevelRead); err != nil {
		return Object{}, "", err
	}
	return o, nid, nil
}

// lockMasters locks, before the record, every master an approval action of
// processes can write to: those of every roll-up over the object, since the
// actions can change any summarized field, those the active workflow rules
// reach, and those the processes' own field updates target, with the masters
// above them that the fields set there reach.
func (a *approvalRun) lockMasters(ctx context.Context, processes []approval.Process) error {
	keys, err := rollupKeys(a.object, a.caller.Catalog.RollupsOver(a.object.Name))
	if err != nil {
		return err
	}
	var refs []workflow.ActionRef
	for _, p := range processes {
		for _, placed := range p.Actions() {
			refs = append(refs, placed.Ref)
		}
	}
	fields := masterFields{}
	if slices.ContainsFunc(refs, func(r workflow.ActionRef) bool { return r.Type == "FieldUpdate" }) {
		set, _, err := workflowSet(ctx, a.db(), a.caller, a.object)
		if err != nil {
			return err
		}
		updates := workflowUpdates(set, workflow.Rule{Actions: refs})
		keys = updateReach(a.caller, a.object, updates, keys, map[string]any{}, fields)
	}
	_, err = lockUpdateMasters(ctx, a.db(), a.caller, a.object, a.target, nil, true, keys, fields)
	return err
}

func (a *approvalRun) submit(ctx context.Context, r ApprovalRequest) error {
	var err error
	if a.object, a.target, err = a.recordOf(ctx, r.ContextID); err != nil {
		return err
	}
	active, err := approval.Load(ctx, a.db(), a.object.Name, true)
	if err != nil {
		return err
	}
	if err = a.lockMasters(ctx, active); err != nil {
		return err
	}
	// Serialize with other submissions and with UPDATE before checking pending.
	personColumn := "false"
	if a.object.Name == "Contact" && a.t.catalog.PersonAccounts {
		personColumn = "is_person_account"
	}
	var person bool
	if err = a.db().QueryRow(ctx, "SELECT id, "+personColumn+" FROM "+a.object.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", a.caller.Tenant, a.target).Scan(&a.target, &person); err != nil {
		return dbError(err)
	}
	if person {
		return invalid("FIELD_INTEGRITY_EXCEPTION", "Submit the person account for approval instead of its person contact.")
	}
	var pending bool
	if err = a.db().QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND target_object_id=$2 AND status='Pending')`,
		a.caller.Tenant, a.target).Scan(&pending); err != nil {
		return dbError(err)
	}
	if pending {
		return errAlreadyInProcess()
	}
	submitter := a.caller.User
	if r.ContextActorID != "" && r.ContextActorID != a.caller.User {
		// Submitting for someone else is an admin's (assumed, G75-07).
		if !a.caller.Perms.System().ModifyAllData {
			return errInsufficientAccess
		}
		if submitter, err = a.activeUser(ctx, r.ContextActorID); err != nil {
			return err
		}
	}
	ev, err := a.evaluator(ctx)
	if err != nil {
		return err
	}
	candidates := active
	if r.Process != "" {
		id, err := recordid.Normalize(approval.Prefix, r.Process)
		i := slices.IndexFunc(active, func(p approval.Process) bool {
			if err == nil {
				return p.ID == id
			}
			return strings.EqualFold(p.Name, r.Process)
		})
		if i < 0 {
			return errNoApplicableProcess()
		}
		candidates = active[i : i+1]
	} else if r.SkipEntryCriteria {
		return invalid("INVALID_OPERATION", "skipEntryCriteria needs processDefinitionNameOrId.")
	}
	found := false
	for _, p := range candidates {
		ok := r.SkipEntryCriteria && r.Process != ""
		if !ok {
			if ok, err = ev.meets(ctx, p.Entry, p.Name); err != nil {
				return err
			}
		}
		if !ok {
			continue
		}
		if ok, err = a.allowedSubmitter(ctx, p, submitter, ev.row()); err != nil {
			return err
		}
		if ok {
			a.process, found = p, true
			break
		}
	}
	if !found {
		return errNoApplicableProcess()
	}
	if a.inst, err = recordid.New("04g"); err != nil {
		return err
	}
	if _, err = a.db().Exec(ctx, `UPDATE sc_setup.process_instance_rows SET locked=false WHERE tenant_id=$1 AND target_object_id=$2 AND locked`, a.caller.Tenant, a.target); err != nil {
		return dbError(err)
	}
	if _, err = a.db().Exec(ctx, `INSERT INTO sc_setup.process_instance_rows(tenant_id,id,process_definition_id,target_object_id,status,submitted_by_id,step_index,locked,
  created_date,created_by_id,last_modified_date,last_modified_by_id,system_modstamp)
 VALUES($1,$2,$3,$4,'Pending',$5,0,true,$6,$7,$6,$7,$6)`, a.caller.Tenant, a.inst, a.process.ID, a.target, submitter, a.now, a.caller.User); err != nil {
		return dbError(err)
	}
	if err = a.step(ctx, submitter, submitter, "Started", r.Comments, 0, a.now); err != nil {
		return err
	}
	a.status = "Pending"
	if err = a.actions(ctx, a.process.Initial); err != nil {
		return err
	}
	return a.enter(ctx, 0, r.NextApproverIDs)
}

// answer approves, rejects or recalls through a work item.
func (a *approvalRun) answer(ctx context.Context, r ApprovalRequest) error {
	id, err := recordid.Normalize("04i", r.ContextID)
	if err != nil {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "contextId must name a pending approval work item.")
	}
	if err = lockPendingInstance(ctx, a.db(), a.caller.Tenant, id); err != nil {
		return err
	}
	var actor, original, submitter, def string
	var index int
	err = a.db().QueryRow(ctx, `SELECT w.actor_id,w.original_actor_id,w.step_index,i.id,i.target_object_id,coalesce(i.submitted_by_id,''),i.process_definition_id
 FROM sc_setup.process_instance_workitem_rows w JOIN sc_setup.process_instance_rows i ON i.tenant_id=w.tenant_id AND i.id=w.process_instance_id
 WHERE w.tenant_id=$1 AND w.id=$2 AND i.status='Pending' FOR UPDATE OF w`, a.caller.Tenant, id).Scan(&actor, &original, &index, &a.inst, &a.target, &submitter, &def)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "contextId must name a pending approval work item.")
	}
	if err != nil {
		return dbError(err)
	}
	if a.object, a.target, err = a.recordOf(ctx, a.target); err != nil {
		return err
	}
	if a.process, err = approval.ByID(ctx, a.db(), def); err != nil {
		return err
	}
	admin := a.caller.Perms.System().ModifyAllData || a.caller.Perms.Bypass(a.object.Name, true)
	a.status, a.entered = "Pending", true
	if r.ActionType == "Removed" {
		if !admin && !(a.process.AllowRecall && submitter == a.caller.User) {
			return errInsufficientAccess
		}
	} else if actor != a.caller.User && !a.caller.Perms.System().ModifyAllData {
		return errInsufficientAccess
	} else if index < 0 || index >= len(a.process.Steps) {
		return invalid("INVALID_OPERATION", "The approval process changed since the request was submitted.")
	}
	// After the instance, as a submit does before the record.
	if err = a.lockMasters(ctx, []approval.Process{a.process}); err != nil {
		return err
	}
	if r.ActionType == "Removed" {
		return a.recall(ctx, r.Comments)
	}
	st := a.process.Steps[index]
	started, err := a.workitemStart(ctx, id)
	if err != nil {
		return err
	}
	if _, err = a.db().Exec(ctx, `DELETE FROM sc_setup.process_instance_workitem_rows WHERE tenant_id=$1 AND id=$2`, a.caller.Tenant, id); err != nil {
		return dbError(err)
	}
	status := "Approved"
	if r.ActionType == "Reject" {
		status = "Rejected"
	}
	if err = a.step(ctx, a.caller.User, original, status, r.Comments, index, started); err != nil {
		return err
	}
	if err = a.touch(ctx, a.caller.User); err != nil {
		return err
	}
	if r.ActionType == "Approve" {
		if st.FirstResponse() {
			if err = a.closeOthers(ctx, index); err != nil {
				return err
			}
		}
		var left bool
		if err = a.db().QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.process_instance_workitem_rows WHERE tenant_id=$1 AND process_instance_id=$2)`,
			a.caller.Tenant, a.inst).Scan(&left); err != nil || left {
			return dbError(err)
		}
		if err = a.actions(ctx, st.ApprovalActions); err != nil {
			return err
		}
		return a.enter(ctx, index+1, r.NextApproverIDs)
	}
	if err = a.closeOthers(ctx, index); err != nil {
		return err
	}
	if err = a.actions(ctx, st.RejectionActions); err != nil {
		return err
	}
	if index == 0 || st.RejectBehavior != "BackToPrevious" {
		return a.finish(ctx, "Rejected")
	}
	return a.back(ctx, index-1)
}

// recall removes the request (actionType Removed): every work item goes,
// one Removed step is written, the recall actions run and the record is
// unlocked.
func (a *approvalRun) recall(ctx context.Context, comments string) error {
	if _, err := a.db().Exec(ctx, `DELETE FROM sc_setup.process_instance_workitem_rows WHERE tenant_id=$1 AND process_instance_id=$2`, a.caller.Tenant, a.inst); err != nil {
		return dbError(err)
	}
	if err := a.step(ctx, a.caller.User, a.caller.User, "Removed", comments, -1, a.now); err != nil {
		return err
	}
	if err := a.close(ctx, "Removed", false); err != nil {
		return err
	}
	return a.actions(ctx, a.process.Recall)
}

// ApprovalDefinitions lists the stored approval processes (GET
// process/approvals lists the active ones).
func (t *Tx) ApprovalDefinitions(ctx context.Context) ([]approval.Def, error) {
	return approval.Defs(ctx, t.db, "")
}
