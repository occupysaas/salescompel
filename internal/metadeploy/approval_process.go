package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/approval"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/workflow"
)

// ApprovalReason is one part of a process that SalesCompel stores but does
// not run (D75-05). Blocking reasons keep the process inactive.
type ApprovalReason struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Blocking bool   `json:"blocking"`
}

// approvalProcess validates an ApprovalProcess file (Plan 75): Parse refuses
// what the reference marks invalid, CheckApproval what this org can't have,
// and a process with a part SalesCompel can't run is stored inactive with a
// warning for each part.
func approvalProcess(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	raw := s.Files[c.FileName]
	p, err := approval.Parse(c.FullName, raw)
	if err != nil {
		return failure(c, "Invalid ApprovalProcess: "+err.Error())
	}
	actions, err := s.approvalActions(ctx, p.Object)
	if err != nil {
		return failure(c, err.Error())
	}
	reasons, refusal, err := CheckApproval(ctx, s.Tx, &s.Snapshot, p, actions)
	if err != nil {
		return failure(c, err.Error())
	}
	if refusal != "" {
		return failure(c, refusal)
	}
	stored, err := approval.Get(ctx, s.Tx, p.Object, p.Name)
	if err != nil && !errors.Is(err, approval.ErrNotFound) {
		return failure(c, err.Error())
	}
	if err == nil && stored.WasActive && stored.Shape != p.Shape() {
		return failure(c, "The steps of an approval process that has been active can't be added, deleted or reordered, and their reject or skip behavior can't change.")
	}
	// Applied when it runs as declared; stored when it was forced inactive.
	active := p.Active
	ms := []mdapi.DeployMessage{message(c)}
	for _, r := range reasons {
		ms = append(ms, warning(c, fmt.Sprintf("Approval process %s: %s (%s).", p.Name, r.Message, r.Code)))
		active = active && !r.Blocking
	}
	if p.Active && !active {
		ms[0] = info(c)[0]
		ms = append(ms, warning(c, fmt.Sprintf("Approval process %s was stored inactive.", p.Name)))
	}
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed, created, err := storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
		if err != nil {
			return false, false, err
		}
		// One stored file per process: the same name in another case goes.
		tag, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3) and full_name<>$3", s.Tenant, c.Type, c.FullName)
		if err != nil {
			return false, false, err
		}
		before, _ := approval.Get(ctx, tx, p.Object, p.Name)
		if _, err = approval.Put(ctx, tx, p, active, s.User); err != nil {
			return false, false, err
		}
		after, err := approval.Get(ctx, tx, p.Object, p.Name)
		return changed || tag.RowsAffected() > 0 || before != after, created, err
	}}
}

// approvalActions is the object's workflow actions as this deploy leaves
// them: a Workflow file earlier in the same deploy counts.
func (s *Snapshot) approvalActions(ctx context.Context, object string) (workflow.Set, error) {
	if p, ok := s.workflows[strings.ToLower(object)]; ok {
		return p.set, nil
	}
	return workflow.Load(ctx, s.Tx, object)
}

// CheckApproval lists the parts of p SalesCompel stores without running and
// returns the first refusal: an unknown object, a criterion or formula that
// can't be read, an action that doesn't exist. A user, role or group the
// org lacks is a blocking reason: the process is stored inactive.
func CheckApproval(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, p approval.Process, actions workflow.Set) ([]ApprovalReason, string, error) {
	o, err := snap.Object(p.Object)
	if err != nil || metadata.IsSetupObject(o.Name) {
		return nil, "In field: object - no CustomObject named " + p.Object + " found", nil
	}
	var reasons []ApprovalReason
	note := func(code, msg string, blocking bool) {
		reasons = append(reasons, ApprovalReason{Code: code, Message: msg, Blocking: blocking})
	}
	criteria := func(where string, c approval.Criteria) string {
		if c.Formula != "" {
			_, problems := formula.Compile(snap, o.Name, c.Formula, formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation})
			if len(problems) > 0 {
				return where + ": " + problems[0].Message
			}
		}
		for _, item := range c.Items {
			if err := records.CheckWorkflowCriterion(o, item); err != nil {
				note("approval-criteria-unsupported", where+": "+err.Error(), true)
			}
		}
		return ""
	}
	if msg := criteria("entryCriteria", p.Entry); msg != "" {
		return nil, msg, nil
	}
	for _, pl := range p.Actions() {
		switch pl.Ref.Type {
		case "FieldUpdate", "Task":
			_, update := actions.Updates[pl.Ref.Name]
			_, task := actions.Tasks[pl.Ref.Name]
			if pl.Ref.Type == "FieldUpdate" && !update || pl.Ref.Type == "Task" && !task {
				return nil, fmt.Sprintf("In field: %s - no Workflow%s named %s.%s found", pl.Where, pl.Ref.Type, o.Name, pl.Ref.Name), nil
			}
		default:
			note("approval-action-not-run", fmt.Sprintf("%s: the %s action %s is not run", pl.Where, pl.Ref.Type, pl.Ref.Name), false)
		}
	}
	exists := func(query, name string) (bool, error) {
		var ok bool
		err := tx.QueryRow(ctx, query, snap.Tenant, name).Scan(&ok)
		return ok, err
	}
	for _, sub := range p.Submitters {
		var query string
		switch sub.Type {
		case "user":
			query = `SELECT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2))`
		case "role", "roleSubordinates", "roleSubordinatesInternal":
			query = `SELECT EXISTS(SELECT FROM sc_setup.user_roles WHERE tenant_id=$1 AND lower(developer_name)=lower($2))`
		case "group":
			query = `SELECT EXISTS(SELECT FROM sc_setup.groups WHERE tenant_id=$1 AND type='Regular' AND lower(developer_name)=lower($2))`
		case "owner", "creator", "allInternalUsers":
			continue
		default:
			note("approval-submitter-unsupported", "the "+sub.Type+" submitter matches nobody", false)
			continue
		}
		ok, err := exists(query, sub.Submitter)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			// A load deploys metadata before it creates users: stored inactive.
			note("approval-users-missing", fmt.Sprintf("no %s named %s for allowedSubmitters", sub.Type, sub.Submitter), true)
		}
	}
	for _, st := range p.Steps {
		if msg := criteria("approvalStep "+st.Name+": entryCriteria", st.Entry); msg != "" {
			return nil, msg, nil
		}
		runs := 0
		for _, ap := range st.Approvers {
			switch ap.Type {
			case "user":
				ok, err := exists(`SELECT EXISTS(SELECT FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2))`, ap.Name)
				if err != nil {
					return nil, "", err
				}
				if !ok {
					note("approval-users-missing", fmt.Sprintf("step %s: no user named %s", st.Name, ap.Name), true)
				}
				runs++
			case "relatedUserField":
				f, err := snap.Field(o.Name, ap.Name)
				if err != nil || f.Options.Kind != fieldtype.Lookup || len(f.ReferenceTo) != 1 || f.ReferenceTo[0] != "User" {
					return nil, fmt.Sprintf("In field: approver - %s.%s is not a user lookup", o.Name, ap.Name), nil
				}
				runs++
			case "adhoc":
				runs++
			default:
				note("approval-approver-unsupported", fmt.Sprintf("step %s: %s approvers are not supported", st.Name, ap.Type), !st.FirstResponse())
			}
		}
		if runs == 0 {
			note("approval-approver-unsupported", "step "+st.Name+" has no approver SalesCompel can assign", true)
		}
	}
	return reasons, "", nil
}

// destructiveApproval deletes a process and its file. A process with
// requests can't be deleted (assumed): their history names it.
func destructiveApproval(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	obj, name, _ := strings.Cut(c.FullName, ".")
	inUse := func(ctx context.Context, tx pgx.Tx) (bool, error) {
		var used bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.process_instance_rows i JOIN sc_setup.approval_processes a ON a.tenant_id=i.tenant_id AND a.id=i.process_definition_id
 WHERE a.tenant_id=$1 AND lower(a.sobject_type)=lower($2) AND lower(a.name)=lower($3))`, s.Tenant, obj, name).Scan(&used)
		return used, err
	}
	used, err := inUse(ctx, s.Tx)
	if err != nil {
		return failure(c, err.Error())
	}
	if used {
		return failure(c, "This approval process has approval requests and can't be deleted.")
	}
	var exists bool
	if err = s.Tx.QueryRow(ctx, "select exists(select from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3))", s.Tenant, c.Type, c.FullName).Scan(&exists); err != nil {
		return failure(c, err.Error())
	}
	if !exists {
		return missingComponent(c)
	}
	return info(c), &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if used, err := inUse(ctx, tx); err != nil || used {
			if err == nil {
				err = contract.Invalid("DELETE_FAILED", "This approval process has approval requests and can't be deleted.")
			}
			return false, false, err
		}
		if _, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3)", s.Tenant, c.Type, c.FullName); err != nil {
			return false, false, err
		}
		return true, false, approval.Delete(ctx, tx, obj, name)
	}}
}
