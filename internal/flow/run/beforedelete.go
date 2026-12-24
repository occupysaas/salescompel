package run

import (
	"context"
	"strings"
	"time"

	"salescompel/internal/records"
)

func init() {
	records.RegisterSlot(records.StageBeforeDeleteFlows, "*", beforeDelete, records.DeferredSnapshot)
}

// beforeDelete runs the object's active before-delete flows for a record
// that is about to be deleted (D87-01). The record is still stored, so the
// flows read it as $Record; what they write goes through the save pipeline
// like an after-save flow's writes. A failure fails the delete, with the
// message of an after-save failure (D87-06).
func beforeDelete(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	if row.Op() != "delete" {
		return nil
	}
	list, err := activeFlows(ctx, a)
	if err != nil {
		return err
	}
	flows := list.deleting[strings.ToLower(row.Object())]
	if len(flows) == 0 {
		return nil
	}
	// The caller's ID may be short or malformed. A malformed one is left to
	// the delete itself, which reports it as it always has.
	id, err := a.NormalizeID(row.Object(), row.ID())
	if err != nil {
		return nil
	}
	leave, ok := a.EnterDelete(id)
	if !ok {
		// One of these flows is deleting the record it runs for (D87-07).
		return &records.APIError{Status: 400, Code: "SELF_REFERENCE_FROM_TRIGGER", Fields: []string{},
			Message: "The record is being deleted and can't be deleted again by the automation that runs before its delete."}
	}
	defer leave()
	var rec map[string]any
	for _, f := range flows {
		o := f.origin(row, "before-delete")
		o.RecordIDs = []string{id}
		if f.problem != "" {
			err := &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: f.problem}
			o.triggerFault(a, &interview{}, err, triggerTime(ctx))
			return afterSaveError(f.label, err)
		}
		if rec == nil {
			if rec, err = a.StoredRecord(ctx, row.Object(), id); err != nil {
				return err
			}
		}
		now := triggerTime(ctx)
		entered, err := f.entered(ctx, a, rec, nil, now)
		o.triggerFault(a, &interview{}, err, now)
		if err == nil && entered && f.graph.Start != "" {
			if err = RunAfterSave(ctx, a, a.FlowTx(), f.graph, o, f.key, rec, nil, now); err == nil {
				err = stillStored(ctx, a, row.Object(), id, now)
				o.triggerFault(a, &interview{}, err, now)
			}
		}
		if err != nil {
			return afterSaveError(f.label, err)
		}
	}
	return nil
}

// stillStored refuses a flow that deleted the record it runs for by way of
// another record, such as its parent: the delete would then find nothing to
// delete and answer as if the record had never been there (D87-07).
func stillStored(ctx context.Context, a *records.Automation, object, id string, now time.Time) error {
	found, err := a.RelatedRecord(ctx, object, id, []string{"Id"}, func() time.Time { return now })
	if err != nil || found != nil {
		return err
	}
	return &FlowError{Code: "SELF_REFERENCE_FROM_TRIGGER",
		Message: "The flow deleted a record that takes the record being deleted with it."}
}
