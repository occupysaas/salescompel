package metadeploy

import (
	"errors"
	"fmt"
	"strings"

	"salescompel/internal/assignment"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/rollup"
	"salescompel/internal/workflow"
)

type WorkflowReason struct {
	Rule    string `json:"rule"`
	Action  string `json:"action"`
	Code    string `json:"code"`
	Message string `json:"message"`
}
type WorkflowReport struct {
	Runs    bool             `json:"runs"`
	Reasons []WorkflowReason `json:"reasons"`
	Missing []WorkflowReason `json:"missing"`
}

func CheckWorkflowRule(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule) WorkflowReport {
	report, _ := checkWorkflow(snap, set, r)
	return report
}

// The first hard error is the deploy refusal even on an inactive rule.
func checkWorkflow(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule) (WorkflowReport, string) {
	report := WorkflowReport{Reasons: []WorkflowReason{}, Missing: []WorkflowReason{}}
	hard := ""
	reason := func(action, code, msg string, refuse bool) {
		report.Reasons = append(report.Reasons, WorkflowReason{r.Name, action, code, msg})
		if refuse && hard == "" {
			hard = msg
		}
	}
	missing := func(a workflow.ActionRef, code, msg string) {
		report.Missing = append(report.Missing, WorkflowReason{r.Name, a.Name, code, msg})
	}
	obj, objectErr := snap.Object(set.Object)
	if objectErr != nil {
		reason("", "criteria-unsupported", objectErr.Error(), false)
	}
	hasFormula := strings.TrimSpace(r.Formula) != ""
	switch {
	case !hasFormula && len(r.Criteria) == 0:
		reason("", "criteria-unsupported", "Criteria or formula required on workflow rule", true)
	case hasFormula && len(r.Criteria) > 0:
		reason("", "criteria-unsupported", "Criteria and formula cannot both be specified on workflow rule", true)
	case hasFormula:
		msg, refuse := workflowRuleFormula(snap, obj.Name, r.Formula, r.Trigger)
		if msg != "" {
			reason("", "formula-invalid", msg, refuse)
		}
	default:
		for _, c := range r.Criteria {
			if err := records.CheckWorkflowCriterion(obj, c); err != nil {
				reason("", "criteria-unsupported", err.Error(), errors.Is(err, records.ErrWorkflowDate))
			}
		}
	}
	if _, err := assignment.ParseBooleanFilter(r.BooleanFilter, len(r.Criteria)); err != nil {
		reason("", "boolean-filter-invalid", err.Error(), false)
	}
	actions := append([]workflow.ActionRef(nil), r.Actions...)
	for _, t := range r.Timed {
		offsetError := workflowOffsetError(snap, obj.Name, t.Field)
		switch {
		case r.Trigger == "onAllChanges":
			reason("", "time-trigger-invalid", "You cannot add time-dependent workflow actions with this option.", true)
		case offsetError != "":
			reason("", "time-trigger-invalid", offsetError, true)
		case t.Offset < -999 || t.Offset > 999 || !(strings.EqualFold(t.Unit, "Hours") || strings.EqualFold(t.Unit, "Days")):
			reason("", "time-trigger-invalid", "Time trigger requires -999 to 999 hours or days", false)
		}
		actions = append(actions, t.Actions...)
	}
	runnable := 0
	for _, a := range actions {
		notify := false
		switch {
		case a.Type == "FieldUpdate" && set.Updates[a.Name].Name != "":
			u := set.Updates[a.Name]
			code, msg, refuse := workflowUpdate(snap, obj, u)
			if code != "" {
				reason(a.Name, code, msg, refuse)
				continue
			}
			notify = u.Notify
		case a.Type == "Task" && set.Tasks[a.Name].Name != "":
			t := set.Tasks[a.Name]
			if msg := workflowOffsetError(snap, obj.Name, t.OffsetField); msg != "" {
				reason(a.Name, "value-invalid", msg, true)
				continue
			}
			switch strings.ToLower(t.AssignedToType) {
			case "owner", "creator", "user":
			case "accountowner", "accountcreator":
				if _, err := snap.Field(obj.Name, "AccountId"); err != nil {
					missing(a, "assignee-unsupported", "Task requires an account")
					continue
				}
			default:
				missing(a, "assignee-unsupported", "Unsupported task assignee: "+t.AssignedToType)
				continue
			}
			notify = t.Notify
		case set.Others[a.Type+":"+a.Name].Name != "":
			switch a.Type {
			case "Alert":
				missing(a, "email-not-sent", "Email alert is not sent")
			case "OutboundMessage":
				missing(a, "outbound-not-sent", "Outbound message is not sent")
			default:
				missing(a, "action-unsupported", "Unsupported workflow action: "+a.Type)
			}
			continue
		default:
			reason(a.Name, "action-missing", fmt.Sprintf("In field: name - no Workflow%s named %s.%s found", a.Type, set.Object, a.Name), true)
			continue
		}
		runnable++
		if notify {
			missing(a, "notification-not-sent", "Assignee notification is not sent")
		}
	}
	if runnable == 0 {
		reason("", "no-runnable-action", "No runnable workflow action", false)
	}
	report.Runs = len(report.Reasons) == 0
	return report, hard
}

func workflowField(snap *metadata.Snapshot, obj, ref string) (metadata.Field, error) {
	name, err := rollup.FieldRef(obj, ref)
	if err != nil {
		return metadata.Field{}, err
	}
	return snap.Field(obj, name)
}
func workflowOffsetError(snap *metadata.Snapshot, obj, ref string) string {
	if ref == "" {
		return ""
	}
	f, err := workflowField(snap, obj, ref)
	if err != nil || (f.Kind() != fieldtype.Date && f.Kind() != fieldtype.DateTime) {
		return fmt.Sprintf("Invalid offsetFromField, '%s'", ref)
	}
	return ""
}

func workflowRuleFormula(snap *metadata.Snapshot, obj, src string, trigger workflow.Trigger) (string, bool) {
	if trigger != "onAllChanges" {
		node, _ := formula.Parse(src)
		if fn := workflowChangeFunction(node); fn != "" {
			return "Function " + fn + " may not be used in this type of formula", true
		}
	}
	return workflowFormula(snap, obj, src, formula.TBool), false
}

func workflowFormula(snap *metadata.Snapshot, obj, src string, typ formula.Type) string {
	_, p := formula.Compile(snap, obj, src, formula.Options{Type: typ, Context: formula.ContextValidation, Blanks: formula.BlankAsBlank})
	if len(p) > 0 {
		return p[0].Message
	}
	return ""
}

func workflowChangeFunction(node formula.Node) string {
	switch n := node.(type) {
	case *formula.Call:
		switch fn := strings.ToUpper(n.Name); fn {
		case "ISNEW", "ISCHANGED", "PRIORVALUE":
			return fn
		}
		for _, arg := range n.Args {
			if fn := workflowChangeFunction(arg); fn != "" {
				return fn
			}
		}
	case *formula.Binary:
		if fn := workflowChangeFunction(n.L); fn != "" {
			return fn
		}
		return workflowChangeFunction(n.R)
	case *formula.Unary:
		return workflowChangeFunction(n.X)
	}
	return ""
}

func workflowUpdate(snap *metadata.Snapshot, obj metadata.Object, u workflow.FieldUpdate) (code, msg string, refuse bool) {
	invalidTarget := "Invalid target field for field update."
	target := obj.Name
	if u.TargetObject != "" && !strings.EqualFold(u.TargetObject, target) {
		f, err := workflowField(snap, obj.Name, u.TargetObject)
		if err != nil || f.Kind() != fieldtype.MasterDetail || len(f.ReferenceTo) != 1 {
			return "field-not-updateable", invalidTarget, true
		}
		target = f.ReferenceTo[0]
	}
	f, err := workflowField(snap, target, u.Field)
	if err != nil || !f.Updateable || f.Calculated || f.Kind() == fieldtype.MasterDetail {
		return "field-not-updateable", invalidTarget, true
	}
	k := f.Kind()
	switch u.Operation {
	case "Null":
		return "", "", false
	case "PreviousValue", "NextValue":
		if k == fieldtype.Picklist {
			return "", "", false
		}
	case "LookupValue":
		for _, to := range f.ReferenceTo {
			if strings.EqualFold(u.LookupType, to) && (strings.EqualFold(to, "User") || strings.EqualFold(to, "RecordType")) {
				return "", "", false
			}
		}
	case "Formula":
		var typ formula.Type
		switch {
		case k.Numeric():
			typ = formula.TNumber
		case k == fieldtype.Checkbox:
			typ = formula.TBool
		case k == fieldtype.Date:
			typ = formula.TDate
		case k == fieldtype.DateTime:
			typ = formula.TDateTime
		case k == fieldtype.Text, k == fieldtype.TextArea, k == fieldtype.LongTextArea, k == fieldtype.Phone, k == fieldtype.Url, k == fieldtype.Email, k == fieldtype.Picklist, k == fieldtype.PersonName:
			typ = formula.TText
		default:
			return "value-invalid", fmt.Sprintf("Formula value does not fit %s", f.Name), false
		}
		msg := workflowFormula(snap, obj.Name, u.Formula, typ)
		if msg != "" {
			return "formula-invalid", msg, false
		}
		return "", "", false
	case "Literal":
		switch k {
		case fieldtype.Currency:
			return "value-invalid", "An invalid option has been chosen.", true
		case fieldtype.Checkbox:
			switch u.Literal {
			case "0", "1", "true", "false":
				return "", "", false
			}
		case fieldtype.Number, fieldtype.Percent:
			precision, scale := f.NumericBounds()
			if _, err := fieldtype.Decimal(u.Literal, precision, scale); err == nil {
				return "", "", false
			}
		case fieldtype.Date:
			if _, err := fieldtype.ParseDate(u.Literal); err == nil {
				return "", "", false
			}
		case fieldtype.DateTime:
			if _, err := fieldtype.ParseDateTime(u.Literal); err == nil {
				return "", "", false
			}
		case fieldtype.Email:
			if fieldtype.ValidEmail(u.Literal) {
				return "", "", false
			}
		case fieldtype.Text, fieldtype.TextArea, fieldtype.LongTextArea, fieldtype.Phone, fieldtype.Url, fieldtype.Picklist, fieldtype.PersonName:
			return "", "", false
		}
	}
	return "value-invalid", fmt.Sprintf("%s value does not fit %s", u.Operation, f.Name), false
}
