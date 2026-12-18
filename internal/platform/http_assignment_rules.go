package platform

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/layout"
	"salescompel/internal/metadeploy"
)

// assignmentLead is the one object whose assignment rules Setup lists and
// changes (D76-01).
const assignmentLead = "Lead"

type assignmentRuleSummary struct {
	ID             string `json:"id"`
	Object         string `json:"object"`
	Name           string `json:"name"`
	Active         bool   `json:"active"`
	DeclaredActive bool   `json:"declaredActive"`
	Entries        int    `json:"entries"`
}

type assignmentEntryView struct {
	Order          int                    `json:"order"`
	AssignedTo     string                 `json:"assignedTo"`
	AssignedToName string                 `json:"assignedToName"`
	AssignedToType string                 `json:"assignedToType"`
	Criteria       []assignment.Criterion `json:"criteria"`
	BooleanFilter  string                 `json:"booleanFilter"`
	Formula        string                 `json:"formula"`
	Template       string                 `json:"template"`
}

type assignmentRuleDetail struct {
	ID             string                      `json:"id"`
	Object         string                      `json:"object"`
	Name           string                      `json:"name"`
	Active         bool                        `json:"active"`
	DeclaredActive bool                        `json:"declaredActive"`
	Entries        []assignmentEntryView       `json:"entries"`
	Report         metadeploy.AssignmentReport `json:"report"`
}

// assignmentRefusal is the 409 body of an activation the support check
// refused.
type assignmentRefusal struct {
	ErrorCode string                      `json:"errorCode"`
	Message   string                      `json:"message"`
	Report    metadeploy.AssignmentReport `json:"report"`
}

// assignmentCheckbox tells the Lead form whether to show the checkbox that
// runs the active assignment rule, and whether it starts checked (D76-12).
type assignmentCheckbox struct {
	Show    bool `json:"show"`
	Default bool `json:"default"`
}

// viewAssignmentReport makes both slices non-null.
func viewAssignmentReport(r metadeploy.AssignmentReport) metadeploy.AssignmentReport {
	if r.Reasons == nil {
		r.Reasons = []metadeploy.AssignmentReason{}
	}
	if r.Warnings == nil {
		r.Warnings = []metadeploy.AssignmentReason{}
	}
	return r
}

func assignmentRuleNotFound() error {
	return problem(404, "NOT_FOUND", "Assignment rule not found")
}

// findLeadRule reads rule id in tx; a missing rule or one of another object
// is a 404.
func findLeadRule(ctx context.Context, tx pgx.Tx, id string) (assignment.Rule, error) {
	rule, found, err := assignment.Get(ctx, tx, id)
	if err != nil {
		return rule, err
	}
	if !found || !strings.EqualFold(rule.Object, assignmentLead) {
		return rule, assignmentRuleNotFound()
	}
	return rule, nil
}

// readAssignmentDetail reads one Lead rule with its entries and the support
// check computed in the same read-only transaction.
func readAssignmentDetail(ctx context.Context, s *Store, p Principal, id string) (assignmentRuleDetail, error) {
	var out assignmentRuleDetail
	err := s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		rule, err := findLeadRule(ctx, sc.tx, id)
		if err != nil {
			return err
		}
		out = assignmentRuleDetail{ID: rule.ID, Object: rule.Object, Name: rule.Name, Active: rule.Active, DeclaredActive: rule.DeclaredActive,
			Entries: make([]assignmentEntryView, 0, len(rule.Entries))}
		for _, e := range rule.Entries {
			v := assignmentEntryView{Order: e.Order, AssignedTo: e.AssignedTo, AssignedToType: e.AssignedToType, Criteria: []assignment.Criterion{},
				BooleanFilter: e.BooleanFilter, Formula: e.Formula, Template: e.Template}
			v.Criteria = append(v.Criteria, e.Criteria...)
			if strings.EqualFold(e.AssignedToType, "User") {
				if v.AssignedToName, _, err = metadeploy.AssignmentAssigneeName(ctx, sc.tx, p.Tenant, e.AssignedTo); err != nil {
					return err
				}
			}
			out.Entries = append(out.Entries, v)
		}
		out.Report = viewAssignmentReport(metadeploy.CheckAssignmentRule(ctx, sc.tx, p.Catalog, rule, true))
		return nil
	})
	return out, err
}

// serveAssignmentRules is candidate/assignmentRules, the Setup page's Lead
// assignment rules API (D76-17). checkbox needs only Lead create or edit;
// every other route needs Modify All Data. Writes go only through the
// metadata worker's assignment rule activation job.
func serveAssignmentRules(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 1 && rest[0] == "checkbox" {
		if method(w, r, "GET") {
			serveAssignmentCheckbox(s, p, w, r)
		}
		return
	}
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Modify All Data is required"))
		return
	}
	var action, id string
	switch {
	case len(rest) == 0:
		action = "list"
	case len(rest) == 1:
		action, id = "get", rest[0]
	case len(rest) == 2 && (rest[1] == "activate" || rest[1] == "deactivate"):
		action, id = rest[1], rest[0]
	}
	if action == "" || (action != "list" && id == "") {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	verb := "GET"
	if action == "activate" || action == "deactivate" {
		verb = "POST"
	}
	if !method(w, r, verb) {
		return
	}
	ctx := r.Context()
	var out any
	status := 200
	var err error
	switch action {
	case "list":
		err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
			rules, e := assignment.List(ctx, sc.tx, assignmentLead)
			list := make([]assignmentRuleSummary, 0, len(rules))
			for _, x := range rules {
				list = append(list, assignmentRuleSummary{x.ID, x.Object, x.Name, x.Active, x.DeclaredActive, len(x.Entries)})
			}
			out = list
			return e
		})
	case "get":
		out, err = readAssignmentDetail(ctx, s, p, id)
	default:
		out, status, err = writeAssignmentRule(ctx, s, p, id, action == "activate")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, out)
}

// serveAssignmentCheckbox answers whether the caller's Lead form shows the
// assignment checkbox: the caller can create or edit leads, a Lead rule is
// active, and the caller's Lead layout does not hide the box (a layout
// without the flags shows it, unchecked). Default is the layout's default
// even when the box is hidden: the app then runs the rule on every save.
func serveAssignmentCheckbox(s *Store, p Principal, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var out assignmentCheckbox
	err := s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		access := p.Perms.Object(assignmentLead)
		if !access.Create && !access.Edit {
			return nil
		}
		rules, err := assignment.List(ctx, sc.tx, assignmentLead)
		if err != nil {
			return err
		}
		active := false
		for _, x := range rules {
			active = active || x.Active
		}
		if !active {
			return nil
		}
		l, err := layout.Resolve(ctx, sc.tx, *p.Catalog, p.Tenant, p.ProfileID, assignmentLead)
		if err != nil {
			return err
		}
		box := l.Body.AssignmentCheckbox
		out.Show = box == nil || box.Show
		out.Default = box != nil && box.Default
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// writeAssignmentRule activates or deactivates a Lead rule. The runtime login
// can't take the owner role, so it checks that the rule exists read-only,
// queues an assignment rule activation job for the metadata worker and waits
// for it as flow activations do (writeFlow).
func writeAssignmentRule(ctx context.Context, s *Store, p Principal, id string, active bool) (any, int, error) {
	err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) error {
		_, e := findLeadRule(ctx, tx, id)
		return e
	})
	if err != nil {
		return nil, 0, err
	}
	res, err := runAssignmentJob(ctx, s, p, id, active)
	if err != nil {
		return nil, 0, err
	}
	switch res.Outcome {
	case metadeploy.AssignmentActivated, metadeploy.AssignmentDeactivated:
	case metadeploy.AssignmentRefused:
		return assignmentRefusal{"ASSIGNMENT_RULE_NOT_SUPPORTED", "This assignment rule can't be activated", viewAssignmentReport(res.Report)}, 409, nil
	case metadeploy.AssignmentNotFound:
		return nil, 0, assignmentRuleNotFound()
	default:
		return nil, 0, errors.New("assignment rule activation failed")
	}
	out, err := readAssignmentDetail(ctx, s, p, id)
	return out, 200, err
}

// runAssignmentJob queues the job and waits until the worker finishes it, at
// most ruleDeployWait.
func runAssignmentJob(ctx context.Context, s *Store, p Principal, ruleID string, active bool) (metadeploy.AssignmentActivation, error) {
	ctx, cancel := context.WithTimeout(ctx, ruleDeployWait)
	defer cancel()
	var id string
	err := inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
		id, e = metadeploy.SubmitAssignmentActivation(ctx, q, p.Tenant, p.User, ruleID, active)
		return e
	})
	if err != nil {
		return metadeploy.AssignmentActivation{}, dbError(err)
	}
	for {
		var res metadeploy.AssignmentActivation
		err = inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
			res, e = metadeploy.AssignmentActivationResult(ctx, q, p.Tenant, id)
			return e
		})
		if err != nil && ctx.Err() == nil {
			return res, dbError(err)
		}
		if err == nil && res.Done {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, problem(503, "SERVER_UNAVAILABLE", "The change was queued but hasn't been applied yet. Check that the metadata worker is running, then reload the page.")
		case <-time.After(ruleDeployPoll):
		}
	}
}
