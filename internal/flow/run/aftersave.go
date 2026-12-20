package run

import (
	"context"
	"errors"
	"strings"

	"salescompel/internal/records"
)

func init() {
	records.RegisterSlotSnapshot(records.StageAfterSaveFlows, "*", afterSave, afterSaveApplies)
}

// afterSaveApplies tells records, before the write, whether an update needs
// its pre-write row for $Record__Prior: only when an after-save flow applies.
func afterSaveApplies(ctx context.Context, a *records.Automation, object, op string) (bool, error) {
	flows, err := afterFlows(ctx, a, object, op)
	return len(flows) > 0, err
}

func afterFlows(ctx context.Context, a *records.Automation, object, op string) ([]triggerFlow, error) {
	if op != "create" && op != "update" {
		return nil, nil
	}
	list, err := activeFlows(ctx, a)
	if err != nil {
		return nil, err
	}
	var out []triggerFlow
	for _, f := range list.after[strings.ToLower(object)] {
		if f.runsOn(op) {
			out = append(out, f)
		}
	}
	return out, nil
}

// afterSave runs the object's active after-save flows for a created or
// updated record, but not on a master save after a roll-up (D68-08). A
// record's second save in one transaction never reaches this stage (D69-03a).
func afterSave(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	if row.MasterSave() {
		return nil
	}
	flows, err := afterFlows(ctx, a, row.Object(), row.Op())
	if err != nil {
		return err
	}
	var rec, prior map[string]any
	for _, f := range flows {
		o := f.origin(row, "after-save")
		if f.problem != "" {
			err := &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: f.problem}
			o.triggerFault(a, &interview{}, err, triggerTime(ctx))
			return afterSaveError(f.label, err)
		}
		if rec == nil {
			if rec, prior, err = storedRecord(ctx, a, row); err != nil {
				return err
			}
		}
		now := triggerTime(ctx)
		matches, entered, err := f.entryStatus(ctx, a, rec, prior, now)
		o.triggerFault(a, &interview{}, err, now)
		if err == nil && entered && f.graph.Start != "" {
			err = RunAfterSave(ctx, a, a.FlowTx(), f.graph, o, f.key, rec, prior, now)
		}
		if err == nil && len(f.graph.Trigger.Paths) > 0 {
			err = f.schedulePaths(ctx, a, row.ID(), rec, prior, now, matches, entered)
		}
		if err != nil {
			return afterSaveError(f.label, err)
		}
	}
	return nil
}

// afterSaveError wraps an unhandled after-save failure (D69-05a). A record
// element's fault keeps its row error code.
func afterSaveError(label string, err error) error {
	if api, ok := customFailure(err); ok {
		return api
	}
	limit, fault, ok := triggerFailure(label, err)
	switch {
	case !ok:
		return err
	case limit != nil:
		return limit
	}
	code, message := "CANNOT_EXECUTE_FLOW_TRIGGER", err.Error()
	var api *records.APIError
	if errors.As(err, &api) && api.Code == "SELF_RESCHEDULING_ASYNC_PATH" {
		return api
	}
	if fault != nil {
		code, message = fault.Code, fault.Message
	}
	return &records.APIError{Status: 400, Code: code, Message: flowPrefix(label) + "CANNOT_EXECUTE_FLOW_TRIGGER: " + message, Fields: []string{}}
}

// storedRecord reads the record as the save stored it, with its Id, system
// fields and before-save changes, and its prior values on update.
func storedRecord(ctx context.Context, a *records.Automation, row records.SlotRow) (rec, prior map[string]any, err error) {
	if rec, err = a.StoredRecord(ctx, row.Object(), row.ID()); err != nil {
		return nil, nil, err
	}
	if row.Op() == "update" {
		prior = map[string]any{}
		for field := range rec {
			prior[field] = row.Old(field)
		}
	}
	return rec, prior, nil
}
