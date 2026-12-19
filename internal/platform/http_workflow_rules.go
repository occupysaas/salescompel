package platform

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/workflow"
)

func workflowNotFound() error { return problem(404, "NOT_FOUND", "Workflow rule not found") }

// notificationNotSent marks an action that runs but whose assignee isn't
// notified. It is in the report's Missing but isn't an action left out.
const notificationNotSent = "notification-not-sent"

// workflowSummary includes everything the Setup list needs to describe support.
func workflowSummary(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule, report metadeploy.WorkflowReport) map[string]any {
	missing := 0
	missingNames := map[string]bool{}
	for _, reason := range report.Missing {
		if reason.Code != notificationNotSent {
			missing++
			missingNames[reason.Action] = true
		}
	}
	types := []string{}
	if missing > 0 {
		refs := slices.Clone(r.Actions)
		for _, timer := range r.Timed {
			refs = append(refs, timer.Actions...)
		}
		// Reports identify actions by name. Resolve a shared name by checking
		// each type independently, exactly as the detail view does.
		firstType := map[string]string{}
		ambiguous := map[string]bool{}
		for _, ref := range refs {
			if typ, ok := firstType[ref.Name]; ok && typ != ref.Type {
				ambiguous[ref.Name] = true
			}
			firstType[ref.Name] = ref.Type
		}
		for _, ref := range refs {
			if !missingNames[ref.Name] || slices.Contains(types, ref.Type) {
				continue
			}
			if ambiguous[ref.Name] {
				check := workflowSingleReport(snap, set, r, ref)
				if !slices.ContainsFunc(check.Missing, func(m metadeploy.WorkflowReason) bool { return m.Code != notificationNotSent }) {
					continue
				}
			}
			types = append(types, ref.Type)
		}
	}
	out := map[string]any{"id": r.ID, "object": r.Object, "name": r.Name, "active": r.Active, "declaredActive": r.DeclaredActive,
		"trigger": r.Trigger, "runs": report.Runs, "missing": missing, "missingTypes": types}
	if !report.Runs && len(report.Reasons) > 0 {
		reason := report.Reasons[0]
		out["firstReason"] = map[string]string{"action": reason.Action, "code": reason.Code, "message": reason.Message}
	}
	return out
}

// workflowList lists the rules of object, or of every object when it is
// empty, by object and position.
func workflowList(ctx context.Context, tx pgx.Tx, p Principal, object string) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, "SELECT DISTINCT sobject_type FROM sc_setup.workflow_rules WHERE tenant_id=$1 AND ($2='' OR lower(sobject_type)=lower($2)) ORDER BY sobject_type", p.Tenant, object)
	if err != nil {
		return nil, err
	}
	objects, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	list := []map[string]any{}
	for _, obj := range objects {
		set, err := workflow.Load(ctx, tx, obj)
		if err != nil {
			return nil, err
		}
		for _, r := range set.Rules {
			list = append(list, workflowSummary(p.Catalog, set, r, metadeploy.CheckWorkflowRule(p.Catalog, set, r)))
		}
	}
	return list, nil
}

// workflowActionViews describes refs, actions of r. An action that doesn't run
// carries its own reason, or else the one that stops the whole rule.
func workflowActionViews(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule, refs []workflow.ActionRef, report metadeploy.WorkflowReport) []map[string]any {
	actions := make([]map[string]any, 0, len(refs))
	for _, a := range refs {
		v := map[string]any{"type": a.Type, "name": a.Name, "runs": report.Runs}
		switch a.Type {
		case "FieldUpdate":
			u := set.Updates[a.Name]
			v["field"], v["operation"], v["value"], v["formula"] = u.Field, u.Operation, u.Literal, u.Formula
			v["lookupValue"], v["lookupValueType"], v["targetObject"] = u.Lookup, u.LookupType, u.TargetObject
		case "Task":
			t := set.Tasks[a.Name]
			v["subject"], v["assignedTo"], v["assignedToType"] = t.Subject, t.AssignedTo, t.AssignedToType
			v["offsetFromField"], v["dueDateOffset"] = t.OffsetField, t.DueOffset
		}
		if reason, stopped := workflowActionReason(snap, set, r, a, report); stopped {
			v["runs"], v["code"], v["message"] = false, reason.Code, reason.Message
		} else if (a.Type == "Task" && set.Tasks[a.Name].Notify) || (a.Type == "FieldUpdate" && set.Updates[a.Name].Notify) {
			v["notificationNotSent"] = true
		}
		actions = append(actions, v)
	}
	return actions
}

// workflowActionReason is why a doesn't run, if it doesn't. The report names
// actions without their type, and two types can share a name, so a is checked
// again as the rule's only action.
func workflowActionReason(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule, a workflow.ActionRef, report metadeploy.WorkflowReport) (metadeploy.WorkflowReason, bool) {
	check := workflowSingleReport(snap, set, r, a)
	for _, reason := range slices.Concat(check.Reasons, check.Missing) {
		if reason.Action == a.Name && reason.Code != notificationNotSent {
			return reason, true
		}
	}
	if report.Runs || len(report.Reasons) == 0 {
		return metadeploy.WorkflowReason{}, false
	}
	reason := report.Reasons[0]
	if reason.Action != "" {
		reason.Message = reason.Action + ": " + reason.Message
	}
	return reason, true
}

func workflowSingleReport(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule, a workflow.ActionRef) metadeploy.WorkflowReport {
	r.Actions, r.Timed = []workflow.ActionRef{a}, nil
	return metadeploy.CheckWorkflowRule(snap, set, r)
}

type workflowItem struct {
	ID       string    `json:"id"`
	RecordID string    `json:"recordId"`
	DueAt    time.Time `json:"dueAt"`
	State    string    `json:"state"`
	Attempts int       `json:"attempts"`
	Error    string    `json:"error"`
}

// findWorkflowRule reads rule id with the set of its object, or a 404.
func findWorkflowRule(ctx context.Context, tx pgx.Tx, tenant, id string) (workflow.Set, workflow.Rule, error) {
	var object string
	err := tx.QueryRow(ctx, "SELECT sobject_type FROM sc_setup.workflow_rules WHERE tenant_id=$1 AND id=$2", tenant, id).Scan(&object)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Set{}, workflow.Rule{}, workflowNotFound()
	}
	if err != nil {
		return workflow.Set{}, workflow.Rule{}, err
	}
	set, err := workflow.Load(ctx, tx, object)
	if err != nil {
		return set, workflow.Rule{}, err
	}
	i := slices.IndexFunc(set.Rules, func(r workflow.Rule) bool { return r.ID == id })
	if i < 0 {
		return set, workflow.Rule{}, workflowNotFound()
	}
	return set, set.Rules[i], nil
}

func workflowDetail(ctx context.Context, tx pgx.Tx, p Principal, id string) (map[string]any, error) {
	set, r, err := findWorkflowRule(ctx, tx, p.Tenant, id)
	if err != nil {
		return nil, err
	}
	report := metadeploy.CheckWorkflowRule(p.Catalog, set, r)
	out := workflowSummary(p.Catalog, set, r, report)
	out["criteria"], out["booleanFilter"], out["formula"] = append([]assignment.Criterion{}, r.Criteria...), r.BooleanFilter, r.Formula
	out["actions"] = workflowActionViews(p.Catalog, set, r, r.Actions, report)
	timers := []map[string]any{}
	for _, t := range r.Timed {
		timers = append(timers, map[string]any{"id": t.ID, "offset": t.Offset, "unit": t.Unit, "field": t.Field,
			"actions": workflowActionViews(p.Catalog, set, r, t.Actions, report)})
	}
	out["timeTriggers"], out["report"] = timers, report
	out["items"], err = workflowItems(ctx, tx, p.Tenant, id)
	return out, err
}

// workflowItems lists a rule's pending and failed items in the order of
// listScheduledItems.
func workflowItems(ctx context.Context, tx pgx.Tx, tenant, id string) ([]workflowItem, error) {
	rows, err := tx.Query(ctx, `SELECT id,coalesce(record_id,''),due_at,state,attempts,coalesce(last_error,'')
 FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='workflow' AND definition_id=$2 AND state IN ('pending','failed')
 ORDER BY state='failed' DESC,due_at DESC,id DESC LIMIT $3`, tenant, id, scheduledListLimit)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[workflowItem])
	for i := range items {
		items[i].DueAt = items[i].DueAt.UTC()
	}
	return items, err
}

// deleteWorkflowItem removes a pending or failed item of the rule. The row
// lock keeps the worker from claiming it between the check and the delete.
func deleteWorkflowItem(ctx context.Context, tx pgx.Tx, tenant, id, item string) error {
	const scope = " FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='workflow' AND definition_id=$2 AND id=$3"
	var state string
	err := tx.QueryRow(ctx, "SELECT state"+scope+" FOR UPDATE", tenant, id, item).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(404, "NOT_FOUND", "Scheduled item not found")
	}
	if err != nil {
		return err
	}
	if state == "running" {
		return problem(409, "CONFLICT", "A running item can't be deleted. Try again when it finishes.")
	}
	_, err = tx.Exec(ctx, "DELETE"+scope, tenant, id, item)
	return err
}

// serveWorkflowRules is candidate/workflowRules, the Setup page's workflow
// rules API (D73-08). Every route needs Modify All Data. Activation goes
// through the metadata worker.
func serveWorkflowRules(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Modify All Data is required"))
		return
	}
	ctx := r.Context()
	var out any
	var err error
	switch {
	case len(rest) <= 1:
		if !method(w, r, "GET") {
			return
		}
		err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) (e error) {
			if len(rest) == 0 {
				out, e = workflowList(ctx, sc.tx, p, r.URL.Query().Get("object"))
			} else {
				out, e = workflowDetail(ctx, sc.tx, p, rest[0])
			}
			return e
		})
	case len(rest) == 2 && (rest[1] == "activate" || rest[1] == "deactivate"):
		if !method(w, r, "POST") {
			return
		}
		out, err = writeWorkflowRule(ctx, s, p, rest[0], rest[1] == "activate")
		if refusal, ok := out.(workflowRefusal); ok {
			writeJSON(w, 409, refusal)
			return
		}
	case len(rest) == 3 && rest[1] == "items":
		if !method(w, r, "DELETE") {
			return
		}
		err = s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
			return deleteWorkflowItem(ctx, sc.tx, p.Tenant, rest[0], rest[2])
		})
		if err == nil {
			w.WriteHeader(204)
			return
		}
	default:
		err = problem(404, "NOT_FOUND", "The requested resource does not exist")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// workflowRefusal is the 409 body of an activation the support check refused.
type workflowRefusal struct {
	ErrorCode string                    `json:"errorCode"`
	Message   string                    `json:"message"`
	Report    metadeploy.WorkflowReport `json:"report"`
}

// writeWorkflowRule activates or deactivates a rule and returns its detail, or
// a workflowRefusal. Like writeAssignmentRule it checks that the rule exists
// before it queues the job.
func writeWorkflowRule(ctx context.Context, s *Store, p Principal, id string, active bool) (any, error) {
	err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) error {
		_, _, e := findWorkflowRule(ctx, tx, p.Tenant, id)
		return e
	})
	if err != nil {
		return nil, err
	}
	res, err := runWorkflowJob(ctx, s, p, id, active)
	if err != nil {
		return nil, err
	}
	switch res.Outcome {
	case metadeploy.WorkflowActivated, metadeploy.WorkflowDeactivated:
	case metadeploy.WorkflowRefused:
		return workflowRefusal{"WORKFLOW_RULE_NOT_SUPPORTED", "This workflow rule can't be activated", res.Report}, nil
	case metadeploy.WorkflowNotFound:
		return nil, workflowNotFound()
	default:
		return nil, errors.New("workflow rule activation failed")
	}
	var out map[string]any
	err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) (e error) {
		out, e = workflowDetail(ctx, sc.tx, p, id)
		return e
	})
	return out, err
}

// runWorkflowJob queues the activation job and waits for it.
func runWorkflowJob(ctx context.Context, s *Store, p Principal, ruleID string, active bool) (metadeploy.WorkflowActivation, error) {
	return runMetadataJob(ctx, s, p, func(ctx context.Context, q metadeploy.Querier) (string, error) {
		return metadeploy.SubmitWorkflowActivation(ctx, q, p.Tenant, p.User, ruleID, active)
	}, func(ctx context.Context, q metadeploy.Querier, id string) (metadeploy.WorkflowActivation, bool, error) {
		res, err := metadeploy.WorkflowActivationResult(ctx, q, p.Tenant, id)
		return res, res.Done, err
	})
}
