package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

func init() {
	records.RegisterSlot(records.StageBeforeSaveFlows, "*", beforeSave, records.DeferredSnapshot)
	records.RegisterFlowFields(beforeSaveFields)
}

// beforeSaveFields lists the fields that the object's active before-save flows
// can set on an updated record.
func beforeSaveFields(ctx context.Context, a *records.Automation, object string) ([]string, error) {
	list, err := activeFlows(ctx, a)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range list.before[strings.ToLower(object)] {
		if f.problem != "" || !f.runsOn("update") {
			continue
		}
		for _, n := range f.graph.Nodes {
			for _, item := range n.Assign {
				if field, ok := f.graph.Fields[item.Target]; ok && strings.HasPrefix(item.Target, "$Record.") {
					names = append(names, field.Name)
				}
			}
		}
	}
	return names, nil
}

func beforeSave(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	if !row.Writable() || (row.Op() != "create" && row.Op() != "update") {
		return nil
	}
	list, err := activeFlows(ctx, a)
	if err != nil {
		return err
	}
	for _, f := range list.before[strings.ToLower(row.Object())] {
		if !f.runsOn(row.Op()) {
			continue
		}
		if err := row.LoadSnapshot(ctx); err != nil {
			return err
		}
		if err := f.apply(ctx, a, row); err != nil {
			return beforeSaveError(f.label, err)
		}
	}
	return nil
}

func flowPrefix(label string) string {
	return fmt.Sprintf("We can't save this record because the “%s” process failed. Give your Salesforce admin these details. ", label)
}

// triggerFailure sorts a flow's error for a save: a limit, a flow fault or
// client error (ok), or an infrastructure error to pass through (!ok).
func triggerFailure(label string, err error) (limit error, fault *FlowError, ok bool) {
	var l *records.LimitError
	if errors.As(err, &l) {
		return &records.LimitError{Message: flowPrefix(label) + "CANNOT_EXECUTE_FLOW_TRIGGER: " + limitMessage}, nil, true
	}
	var api *records.APIError
	if errors.As(err, &fault) || errors.As(err, &api) && api.Status < 500 {
		return nil, fault, true
	}
	return nil, nil, false
}

func beforeSaveError(label string, err error) error {
	if api, ok := customFailure(err); ok {
		return api
	}
	limit, _, ok := triggerFailure(label, err)
	switch {
	case !ok:
		return err
	case limit != nil:
		return limit
	}
	return &records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: flowPrefix(label) + err.Error(), Fields: []string{}}
}

// entered reports whether the record meets the flow's entry conditions.
func (f triggerFlow) entered(ctx context.Context, a *records.Automation, rec, prior map[string]any, now time.Time) (bool, error) {
	_, entered, err := f.entryStatus(ctx, a, rec, prior, now)
	return entered, err
}

func (f triggerFlow) entryStatus(ctx context.Context, a *records.Automation, rec, prior map[string]any, now time.Time) (matches, entered bool, err error) {
	r := runner{ctx: ctx, g: f.graph, q: a.FlowTx(), now: now}
	ok, err := r.entryPass(rec, prior)
	if err != nil || !ok {
		return false, false, err
	}
	if prior != nil && f.graph.Trigger.RequireChange {
		// The prior record must not have met the conditions already.
		met, err := r.entryPass(prior, prior)
		return true, err == nil && !met, err
	}
	return true, true, nil
}

func (f triggerFlow) apply(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	o := f.origin(row, "before-save")
	if f.problem != "" {
		err := &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: f.problem}
		o.triggerFault(a, &interview{}, err, triggerTime(ctx))
		return err
	}
	rec := map[string]any{}
	var prior map[string]any
	if row.Op() == "update" {
		prior = map[string]any{}
	}
	object, err := a.Object(f.graph.Trigger.Object)
	if err != nil {
		return err
	}
	for _, field := range object.Fields {
		rec[field.Name] = row.New(field.Name)
		if prior != nil {
			prior[field.Name] = row.Old(field.Name)
		}
	}
	now := triggerTime(ctx)
	ok, err := f.entered(ctx, a, rec, prior, now)
	if err != nil || !ok {
		o.triggerFault(a, &interview{}, err, now)
		return err
	}
	changes, err := RunRecord(ctx, a, a.FlowTx(), f.graph, o, f.key, rec, prior, now)
	if err != nil {
		return err
	}
	for field, v := range changes {
		if err := row.SetAutomation(field, v); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) entryPass(rec, prior map[string]any) (bool, error) {
	tr := r.g.Trigger
	if s := r.g.Schedule; s != nil {
		tr = &flow.Trigger{Object: s.Object, Filters: s.Filters, FilterLogic: s.FilterLogic}
	}
	if len(tr.Filters) == 0 && tr.Formula == nil {
		return true, nil
	}
	i := &interview{values: map[string]value.Value{"$Record": value.Rec(tr.Object, rec)}}
	if prior != nil {
		i.values["$Record__Prior"] = value.Rec(tr.Object, prior)
	}
	eval := r.evaluate([]*interview{i})
	var conditions []bool
	for _, cond := range tr.Filters {
		left, right := eval.ref(cond.Left)[0], eval.operand(cond.Right)[0]
		var matched bool
		var err error
		if cond.Operator == "IsChanged" {
			var walked value.ItemsWalked
			matched, err = walked.IsChanged(left, eval.ref("$Record__Prior." + strings.TrimPrefix(cond.Left, "$Record."))[0], right, prior == nil)
		} else {
			matched, err = value.Compare(cond.Operator, left, right)
		}
		if r.limited {
			return false, &records.LimitError{Message: limitMessage}
		}
		if err != nil {
			return false, err
		}
		conditions = append(conditions, matched)
	}
	ok := matches(tr.FilterLogic, conditions)
	if tr.Formula != nil {
		v := eval.formula(&flow.Resource{Formula: tr.Formula, Type: value.Type{Kind: value.KBoolean}})[0]
		ok = ok && v.Param() == true
	}
	if r.err != nil {
		return false, r.err
	}
	if r.limited {
		return false, &records.LimitError{Message: limitMessage}
	}
	if len(i.result.Errors) > 0 {
		return false, &FlowError{Code: i.result.Errors[0].StatusCode, Message: i.result.Errors[0].Message}
	}
	return ok, nil
}

// ScheduleMatches evaluates the compiled start conditions against a stored record.
func ScheduleMatches(ctx context.Context, a *records.Automation, g *flow.Graph, rec map[string]any, now time.Time) (bool, error) {
	r := runner{ctx: ctx, g: g, q: a.FlowTx(), now: now}
	return r.entryPass(rec, nil)
}
