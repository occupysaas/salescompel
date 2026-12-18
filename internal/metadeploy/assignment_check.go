package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/rollup"
)

// assignmentObject is the one object whose assignment rules SalesCompel
// parses and runs (D76-01).
const assignmentObject = "Lead"

// AssignmentReason is one reason an assignment rule can't run, or one note
// on something it stores but does not do. Entry is the 1-based entry number.
type AssignmentReason struct {
	Rule    string `json:"rule"`
	Entry   int    `json:"entry"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AssignmentReport is the support check of one rule. Runs is true when no
// reason stops the rule; warnings never do. Neither slice is nil.
type AssignmentReport struct {
	Runs     bool               `json:"runs"`
	Reasons  []AssignmentReason `json:"reasons"`
	Warnings []AssignmentReason `json:"warnings"`
}

// CheckAssignmentRule reports whether rule r of Lead can run in SalesCompel
// (D76-05). With users it also checks each user assignee in q, by the rule
// records.checkOwner applies to an owner; q may be nil when users is false
// (the dry run has no transaction).
//
// Reason codes: queue-unsupported; with users user-not-found, user-inactive,
// user-cannot-read and user-lookup-failed (a database error, after which the
// check stops, so the rule never counts as runnable without its check);
// criteria-unsupported, formula-invalid, boolean-filter-invalid. Warning
// codes: email-not-sent, cc-not-used.
func CheckAssignmentRule(ctx context.Context, q policy.Querier, snap *metadata.Snapshot, r assignment.Rule, users bool) AssignmentReport {
	report, _ := checkAssignment(ctx, q, snap, r, users)
	return report
}

// checkAssignment is CheckAssignmentRule that also returns the database
// error of a user lookup (reported as user-lookup-failed), after which it
// stops; the deploy fails on the error.
func checkAssignment(ctx context.Context, q policy.Querier, snap *metadata.Snapshot, r assignment.Rule, users bool) (AssignmentReport, error) {
	report := AssignmentReport{Reasons: []AssignmentReason{}, Warnings: []AssignmentReason{}}
	add := func(to *[]AssignmentReason, e assignment.Entry, code, format string, args ...any) {
		text := fmt.Sprintf("entry %d ", e.Order) + strings.TrimSuffix(fmt.Sprintf(format, args...), ".")
		*to = append(*to, AssignmentReason{Rule: r.Name, Entry: e.Order, Code: code, Message: text})
	}
	lead, leadErr := snap.Object(assignmentObject)
	for _, e := range r.Entries {
		switch {
		case strings.EqualFold(e.AssignedToType, "Queue"):
			add(&report.Reasons, e, "queue-unsupported", "assigns to a queue (%q), which SalesCompel can't assign to yet", e.AssignedTo)
		case users:
			code, err := assigneeProblem(ctx, q, snap.Tenant, e.AssignedTo)
			if err != nil {
				add(&report.Reasons, e, "user-lookup-failed", "assigns to %q, who could not be looked up", e.AssignedTo)
				return report, fmt.Errorf("assignment rule %s, entry %d: %w", r.Name, e.Order, err)
			}
			switch code {
			case "user-not-found":
				add(&report.Reasons, e, code, "assigns to %q, which names no user", e.AssignedTo)
			case "user-inactive":
				add(&report.Reasons, e, code, "assigns to %q, an inactive user", e.AssignedTo)
			case "user-cannot-read":
				add(&report.Reasons, e, code, "assigns to %q, who can't read leads", e.AssignedTo)
			}
		}
		if len(e.Criteria) > 0 && strings.TrimSpace(e.Formula) != "" {
			// Parse refuses this, but a file stored before Plan 76 reaches the
			// tables through migration 0035 unparsed: evaluation would use the
			// formula alone and drop the criteria, so the rule can't run.
			add(&report.Reasons, e, "criteria-unsupported", "has both a formula and criteria items")
		}
		if len(e.Criteria) > 0 {
			if msg := criteriaProblem(lead, leadErr, e.Criteria); msg != "" {
				add(&report.Reasons, e, "criteria-unsupported", "has criteria SalesCompel can't evaluate: %s", msg)
			}
		}
		if strings.TrimSpace(e.Formula) != "" {
			opts := formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation}
			if _, problems := formula.Compile(snap, assignmentObject, e.Formula, opts); len(problems) > 0 {
				add(&report.Reasons, e, "formula-invalid", "has a formula that doesn't compile: %s", problems[0].Message)
			}
		}
		if _, err := e.Filter(); err != nil {
			add(&report.Reasons, e, "boolean-filter-invalid", "has a boolean filter that doesn't parse: %v", err)
		}
		if strings.TrimSpace(e.Template) != "" {
			add(&report.Warnings, e, "email-not-sent", "names email template %q, but SalesCompel doesn't send assignment emails yet", e.Template)
		}
		if strings.TrimSpace(e.NotifyCcRecipients) != "" {
			add(&report.Warnings, e, "cc-not-used", "lists notification recipients (%q), which SalesCompel doesn't use", e.NotifyCcRecipients)
		}
	}
	report.Runs = len(report.Reasons) == 0
	return report, nil
}

// assigneeProblem resolves a user assignee (an ID, or a username in any case)
// and applies the owner rule of records.checkOwner (internal/records/owner.go):
// the user exists in the tenant, is active and can read Lead. It returns the
// reason code, "" when the user may own leads. records.checkOwner is not
// exported, so the rule is written out here; TestCheckAssignmentMatchesCheckOwner
// keeps the two in step.
func assigneeProblem(ctx context.Context, q policy.Querier, tenant, assignee string) (string, error) {
	var id string
	var active bool
	err := q.QueryRow(ctx, `SELECT id,is_active `+assigneeMatch, tenant, strings.TrimSpace(assignee)).Scan(&id, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "user-not-found", nil
	}
	if err != nil {
		return "", err
	}
	if !active {
		return "user-inactive", nil
	}
	perms, _, err := policy.LoadPermissions(ctx, q, tenant, id)
	if err != nil {
		return "", err
	}
	if !perms.Object(assignmentObject).Read {
		return "user-cannot-read", nil
	}
	return "", nil
}

// assigneeMatch finds a user assignee, an ID or a username in any case, in
// the tenant ($1, the assignee $2). assigneeProblem and AssignmentAssigneeName
// share it, so Setup names the user the check judged.
const assigneeMatch = `FROM sc_setup.users WHERE tenant_id=$1 AND (id=$2 OR username_canonical=lower($2))
 ORDER BY id=$2 DESC,id LIMIT 1`

// AssignmentAssigneeName returns the Name of the user a User entry assigns
// to, found as CheckAssignmentRule finds it; found is false when no user of
// the tenant matches. A user without a name gives "".
func AssignmentAssigneeName(ctx context.Context, q policy.Querier, tenant, assignee string) (name string, found bool, err error) {
	err = q.QueryRow(ctx, `SELECT coalesce(name,'') `+assigneeMatch, tenant, strings.TrimSpace(assignee)).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return name, true, nil
}

// criteriaProblem checks criteria items as roll-up filters over Lead, which
// give a filter its list view meaning (D76-14). It returns the reason or the
// error rollup.CheckFilters gives, "" when the items can be evaluated.
// CheckFilters resolves each field with rollup.FieldRef("Lead", …), so
// "Lead.City" and "City" name the same field and "Owner.Name" is refused.
func criteriaProblem(lead metadata.Object, leadErr error, items []assignment.Criterion) string {
	if leadErr != nil {
		return leadErr.Error()
	}
	filters := make([]metadata.SummaryFilter, len(items))
	for i, c := range items {
		filters[i] = metadata.SummaryFilter{Field: strings.TrimSpace(c.Field), Operation: c.Operation, Value: c.Value, ValueField: c.ValueField}
	}
	reason, err := rollup.CheckFilters(lead, filters)
	if err != nil {
		return err.Error()
	}
	return reason
}

// reasonList joins reasons for a deploy message: "entry 2 … (code); …".
func reasonList(reasons []AssignmentReason) string {
	parts := make([]string, len(reasons))
	for i, x := range reasons {
		parts[i] = x.Message + " (" + x.Code + ")"
	}
	return strings.Join(parts, "; ")
}
