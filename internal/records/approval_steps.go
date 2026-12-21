package records

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/approval"
	"salescompel/internal/formula"
	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

// approvalEval judges criteria on the record as it stands now: actions run
// between two judgements can change it.
type approvalEval struct{ s *saveState }

func (a *approvalRun) evaluator(ctx context.Context) (*approvalEval, error) {
	s := newSaveState(a.db(), a.caller, "update", a.object.Name, a.target, nil, maskWorkflowResave)
	s.o, s.ctx = a.object, ctx
	_, zone, err := workflowSet(ctx, a.db(), s.p, a.object)
	if err != nil {
		return nil, err
	}
	if err = s.finalWorkflowRow(ctx); err != nil {
		return nil, err
	}
	if s.workflowRow == nil {
		return nil, dbError(pgx.ErrNoRows)
	}
	s.workflowEnv = formula.Env{Now: a.now, Zone: zone, User: s.p.User}
	s.before = s.workflowRow
	return &approvalEval{s: s}, nil
}

func (e *approvalEval) row() map[string]any { return e.s.workflowRow }

// meets reports whether the record meets c, which the workflow engine judges
// (D75-08). Criteria it can't build don't match; deploy stores a process
// that has them inactive.
func (e *approvalEval) meets(ctx context.Context, c approval.Criteria, name string) (bool, error) {
	if c.Empty() {
		return true, nil
	}
	if c.Rule(name).Formula != "" {
		return e.s.timedMatch(ctx, c.Rule(name))
	}
	m, err := e.s.matches(ctx, []workflow.Rule{c.Rule(name)}, e.s.workflowRow, e.s.before, false)
	if err != nil {
		return false, err
	}
	return m[0], nil
}

// allowedSubmitter reports whether user may submit the record to p. A
// process without allowed submitters lets the owner submit (assumed).
func (a *approvalRun) allowedSubmitter(ctx context.Context, p approval.Process, user string, row map[string]any) (bool, error) {
	subs := p.Submitters
	if len(subs) == 0 {
		subs = []approval.Submitter{{Type: "owner"}}
	}
	for _, s := range subs {
		var ok bool
		var err error
		tenant := a.caller.Tenant
		switch s.Type {
		case "owner":
			ok = row["OwnerId"] == user
		case "creator":
			ok = row["CreatedById"] == user
		case "allInternalUsers":
			ok = true
		case "user":
			err = a.db().QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND username_canonical=lower($3))`, tenant, user, s.Submitter).Scan(&ok)
		case "role":
			err = a.db().QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.users u JOIN sc_setup.user_roles r ON r.tenant_id=u.tenant_id AND r.id=u.user_role_id
 WHERE u.tenant_id=$1 AND u.id=$2 AND lower(r.developer_name)=lower($3))`, tenant, user, s.Submitter).Scan(&ok)
		case "roleSubordinates", "roleSubordinatesInternal":
			err = a.db().QueryRow(ctx, `WITH RECURSIVE below AS (
  SELECT id FROM sc_setup.user_roles WHERE tenant_id=$1 AND lower(developer_name)=lower($3)
  UNION SELECT r.id FROM sc_setup.user_roles r JOIN below b ON r.parent_role_id=b.id WHERE r.tenant_id=$1)
 SELECT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND user_role_id IN (SELECT id FROM below))`, tenant, user, s.Submitter).Scan(&ok)
		case "group":
			err = a.db().QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_sharing.user_groups ug JOIN sc_setup.groups g ON g.tenant_id=ug.tenant_id AND g.id=ug.group_id
 WHERE ug.tenant_id=$1 AND ug.user_id=$2 AND lower(g.developer_name)=lower($3))`, tenant, user, s.Submitter).Scan(&ok)
		}
		// Portal and partner submitters match nobody (G75-05).
		if err != nil {
			return false, dbError(err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// activeUser resolves an ID or username to an active user.
func (a *approvalRun) activeUser(ctx context.Context, idOrName string) (string, error) {
	var id string
	err := a.db().QueryRow(ctx, `SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND is_active AND (id=$2 OR left(id,15)=left($2,15) AND length($2)=15 OR username_canonical=lower($2))
 ORDER BY id=$2 DESC,id LIMIT 1`, a.caller.Tenant, strings.TrimSpace(idOrName)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", invalid("INVALID_CROSS_REFERENCE_KEY", "The user "+idOrName+" is not an active user.")
	}
	return id, dbError(err)
}

// step writes a step row.
func (a *approvalRun) step(ctx context.Context, actor, original, status, comments string, index int, started time.Time) error {
	id, err := recordid.New("04h")
	if err != nil {
		return err
	}
	var note any
	if comments != "" {
		note = comments
	}
	_, err = a.db().Exec(ctx, `INSERT INTO sc_setup.process_instance_step_rows(tenant_id,id,process_instance_id,actor_id,original_actor_id,step_status,comments,step_index,started_date,created_date,created_by_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, a.caller.Tenant, id, a.inst, actor, original, status, note, index, started, a.now, a.caller.User)
	return dbError(err)
}

func (a *approvalRun) touch(ctx context.Context, actor string) error {
	_, err := a.db().Exec(ctx, `UPDATE sc_setup.process_instance_rows SET last_actor_id=$3,last_modified_date=$4,last_modified_by_id=$5,system_modstamp=$4
 WHERE tenant_id=$1 AND id=$2`, a.caller.Tenant, a.inst, actor, a.now, a.caller.User)
	return dbError(err)
}

func (a *approvalRun) workitemStart(ctx context.Context, id string) (time.Time, error) {
	var at time.Time
	err := a.db().QueryRow(ctx, `SELECT created_date FROM sc_setup.process_instance_workitem_rows WHERE tenant_id=$1 AND id=$2`, a.caller.Tenant, id).Scan(&at)
	return at, dbError(err)
}

// closeOthers answers the step's remaining work items with NoResponse.
func (a *approvalRun) closeOthers(ctx context.Context, index int) error {
	rows, err := a.db().Query(ctx, `DELETE FROM sc_setup.process_instance_workitem_rows WHERE tenant_id=$1 AND process_instance_id=$2
 RETURNING actor_id,original_actor_id,created_date`, a.caller.Tenant, a.inst)
	if err != nil {
		return dbError(err)
	}
	type item struct {
		actor, original string
		at              time.Time
	}
	var left []item
	var it item
	if _, err = pgx.ForEachRow(rows, []any{&it.actor, &it.original, &it.at}, func() error { left = append(left, it); return nil }); err != nil {
		return dbError(err)
	}
	for _, it := range left {
		if err = a.step(ctx, it.actor, it.original, "NoResponse", "", index, it.at); err != nil {
			return err
		}
	}
	return nil
}

// enter moves the request to step i, judging each step's entry criteria and
// skipping as its ifCriteriaNotMet says (D75-09). Past the last step the
// request is approved, or rejected when no step ever had approvers.
func (a *approvalRun) enter(ctx context.Context, i int, next []string) error {
	for ; i < len(a.process.Steps); i++ {
		st := a.process.Steps[i]
		ev, err := a.evaluator(ctx)
		if err != nil {
			return err
		}
		ok, err := ev.meets(ctx, st.Entry, a.process.Name+"."+st.Name)
		if err != nil {
			return err
		}
		if !ok {
			switch st.IfCriteriaNotMet {
			case "ApproveRecord":
				return a.finish(ctx, "Approved")
			case "RejectRecord":
				return a.finish(ctx, "Rejected")
			}
			continue
		}
		actors, err := a.approvers(ctx, st, ev.row(), next)
		if err != nil {
			return err
		}
		return a.assign(ctx, i, actors)
	}
	if !a.entered && len(a.process.Steps) > 0 {
		return a.finish(ctx, "Rejected")
	}
	return a.finish(ctx, "Approved")
}

// back returns a rejected request to step i: its work items go again to
// those who approved it (D75-10).
func (a *approvalRun) back(ctx context.Context, i int) error {
	// Skipped steps have no approval history.
	if err := a.db().QueryRow(ctx, `SELECT coalesce(max(step_index),-1) FROM sc_setup.process_instance_step_rows WHERE tenant_id=$1 AND process_instance_id=$2 AND step_index<=$3 AND step_status='Approved'`, a.caller.Tenant, a.inst, i).Scan(&i); err != nil {
		return dbError(err)
	}
	rows, err := a.db().Query(ctx, `SELECT DISTINCT actor_id FROM sc_setup.process_instance_step_rows
 WHERE tenant_id=$1 AND process_instance_id=$2 AND step_index=$3 AND step_status='Approved' ORDER BY actor_id`, a.caller.Tenant, a.inst, i)
	if err != nil {
		return dbError(err)
	}
	actors, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return dbError(err)
	}
	if len(actors) == 0 {
		return a.finish(ctx, "Rejected")
	}
	return a.assign(ctx, i, actors)
}

// approvers resolves a step's approvers to active users. Queue and user
// hierarchy approvers are not supported (D75-05) and resolve to nobody.
func (a *approvalRun) approvers(ctx context.Context, st approval.Step, row map[string]any, next []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, ap := range st.Approvers {
		switch ap.Type {
		case "user":
			id, err := a.activeUser(ctx, ap.Name)
			if err != nil {
				return nil, invalid("INVALID_OPERATION", "Approver "+ap.Name+" of step "+st.Name+" is not an active user.")
			}
			add(id)
		case "relatedUserField":
			f, ok := workflowField(a.object, ap.Name)
			v, _ := row[f.Name].(string)
			if !ok || !strings.HasPrefix(v, "005") {
				return nil, invalid("INVALID_OPERATION", "The field "+ap.Name+" names no approver for step "+st.Name+".")
			}
			id, err := a.activeUser(ctx, v)
			if err != nil {
				return nil, err
			}
			add(id)
		case "adhoc":
			if len(next) == 0 {
				return nil, invalid("REQUIRED_FIELD_MISSING", "Step "+st.Name+" needs nextApproverIds.")
			}
			id, err := a.activeUser(ctx, next[0])
			if err != nil {
				return nil, err
			}
			// The submitter can't name themselves as the approver they choose
			// (G75-09, a deliberate safeguard; no org was observed).
			var self bool
			if err = a.db().QueryRow(ctx, "SELECT submitted_by_id=$3 FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND id=$2", a.caller.Tenant, a.inst, id).Scan(&self); err != nil {
				return nil, dbError(err)
			}
			if self {
				return nil, invalid("INVALID_OPERATION", "The submitter can't be the chosen approver of step "+st.Name+".")
			}
			add(id)
		}
	}
	if len(out) == 0 {
		return nil, invalid("INVALID_OPERATION", "Step "+st.Name+" has no approver SalesCompel can assign.")
	}
	return out, nil
}

// assign creates the work items of step i.
func (a *approvalRun) assign(ctx context.Context, i int, actors []string) error {
	a.entered = true
	for _, actor := range actors {
		if err := approverRead(ctx, a.db(), a.caller, a.object, a.target, actor); err != nil {
			return err
		}
		id, err := recordid.New("04i")
		if err != nil {
			return err
		}
		if _, err = a.db().Exec(ctx, `INSERT INTO sc_setup.process_instance_workitem_rows(tenant_id,id,process_instance_id,actor_id,original_actor_id,step_index,created_date,created_by_id,last_modified_date,last_modified_by_id)
 VALUES($1,$2,$3,$4,$4,$5,$6,$7,$6,$7)`, a.caller.Tenant, id, a.inst, actor, i, a.now, a.caller.User); err != nil {
			return dbError(err)
		}
		a.created = append(a.created, id)
	}
	_, err := a.db().Exec(ctx, `UPDATE sc_setup.process_instance_rows SET step_index=$3 WHERE tenant_id=$1 AND id=$2`, a.caller.Tenant, a.inst, i)
	return dbError(err)
}

// finish ends the request Approved or Rejected and runs the final actions.
func (a *approvalRun) finish(ctx context.Context, status string) error {
	refs, lock := a.process.FinalApproval, a.process.FinalApprovalLock
	if status == "Rejected" {
		refs, lock = a.process.FinalRejection, a.process.FinalRejectionLock
	}
	if err := a.close(ctx, status, lock); err != nil {
		return err
	}
	return a.actions(ctx, refs)
}

func (a *approvalRun) close(ctx context.Context, status string, lock bool) error {
	a.status = status
	_, err := a.db().Exec(ctx, `UPDATE sc_setup.process_instance_rows SET status=$3,locked=$4,completed_date=$5,last_actor_id=$6,
  last_modified_date=$5,last_modified_by_id=$6,system_modstamp=$5 WHERE tenant_id=$1 AND id=$2`, a.caller.Tenant, a.inst, status, lock, a.now, a.caller.User)
	return dbError(err)
}

// actions runs approval actions as a timed workflow action runs: the field
// updates in a system save of the record, the rules they fire, then the
// tasks (D75-07). Alerts and other action types do nothing (D75-05).
func (a *approvalRun) actions(ctx context.Context, refs []workflow.ActionRef) error {
	if len(refs) == 0 {
		return nil
	}
	s := newSaveState(a.db(), a.caller, "update", a.object.Name, a.target, nil, maskWorkflowResave)
	s.o, s.ctx = a.object, ctx
	set, zone, err := workflowSet(ctx, a.db(), s.p, a.object)
	if err != nil {
		return err
	}
	if err = s.finalWorkflowRow(ctx); err != nil || s.workflowRow == nil {
		return err
	}
	s.workflowEnv = formula.Env{Now: a.now, Zone: zone, User: s.p.User}
	s.before = s.workflowRow
	r := workflow.Rule{ID: "approval:" + a.process.ID, Name: a.process.Name, Position: -1, Actions: refs}
	actionCtx := ctx
	if a.object.Name == "Account" && s.p.Catalog.PersonAccounts {
		actionCtx = context.WithValue(ctx, approvalPersonTargetKey{}, a.target)
	}
	others, wrote, err := s.workflowRounds(actionCtx, set, []workflow.Rule{r})
	if err != nil {
		return err
	}
	if err = s.workflowTasks(ctx, set, refs); err != nil {
		return err
	}
	if wrote || len(others) > 0 {
		return s.finishWorkflow(ctx, set, others)
	}
	return nil
}
