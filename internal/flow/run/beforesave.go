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
}

func beforeSave(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	if !row.Writable() || (row.Op() != "create" && row.Op() != "update") {
		return nil
	}
	list, err := activeBefore(ctx, a)
	if err != nil {
		return err
	}
	for _, f := range list[strings.ToLower(row.Object())] {
		if row.Op() == "create" && f.op == "Update" || row.Op() == "update" && f.op == "Create" {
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

func beforeSaveError(label string, err error) error {
	prefix := fmt.Sprintf("We can't save this record because the “%s” process failed. Give your Salesforce admin these details. ", label)
	var limit *records.LimitError
	if errors.As(err, &limit) {
		return &records.LimitError{Message: prefix + "CANNOT_EXECUTE_FLOW_TRIGGER: " + limitMessage}
	}
	var fault *FlowError
	var api *records.APIError
	if !errors.As(err, &fault) && !(errors.As(err, &api) && api.Status < 500) {
		return err
	}
	return &records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: prefix + err.Error(), Fields: []string{}}
}

func (f beforeFlow) apply(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	if f.problem != "" {
		return &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: f.problem}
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
	now := time.Now()
	r := runner{ctx: ctx, g: f.graph, q: a.FlowTx(), now: now}
	ok, err := r.entryPass(rec, prior)
	if err != nil || !ok {
		return err
	}
	if prior != nil && f.graph.Trigger.RequireChange {
		ok, err = r.entryPass(prior, prior)
		if err != nil || ok {
			return err
		}
	}
	changes, err := RunRecord(ctx, a, a.FlowTx(), f.graph, f.key, rec, prior, now)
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
