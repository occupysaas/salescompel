package run

import (
	"context"
	"errors"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/records"
)

func init() {
	records.RegisterSlotSnapshot(records.StageAfterSaveFlows, "*", afterSave, savedSnapshotNeed(records.StageAfterSaveFlows))
}

// Ask for the pre-write row only when the object has an applicable interview.
func savedSnapshotNeed(stage records.Stage) records.SnapshotNeed {
	return func(ctx context.Context, a *records.Automation, object, op string) (bool, error) {
		flows, err := savedFlows(ctx, a, object, op, stage)
		if err != nil || len(flows) > 0 || stage != records.StageProcesses || op != "update" {
			return len(flows) > 0, err
		}
		// Waiting actions follow a changed date, also those of inactive processes.
		list, err := activeFlows(ctx, a)
		return err == nil && len(list.waitDates(object)) > 0, err
	}
}

func savedFlows(ctx context.Context, a *records.Automation, object, op string, stage records.Stage) ([]triggerFlow, error) {
	if op != "create" && op != "update" {
		return nil, nil
	}
	list, err := activeFlows(ctx, a)
	if err != nil {
		return nil, err
	}
	byObject := list.after
	if stage == records.StageProcesses {
		byObject = list.processes
	}
	var out []triggerFlow
	for _, f := range byObject[strings.ToLower(object)] {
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
	return runSavedFlows(ctx, a, row, records.StageAfterSaveFlows)
}

func runSavedFlows(ctx context.Context, a *records.Automation, row records.SlotRow, stage records.Stage) error {
	if row.MasterSave() {
		return nil
	}
	flows, err := savedFlows(ctx, a, row.Object(), row.Op(), stage)
	if err != nil {
		return err
	}
	wrap := afterSaveError
	if stage == records.StageProcesses {
		nested := ctx.Value(processContextKey{}) != nil
		wrap = func(label string, err error) error { return processError(label, err, nested) }
		ctx = context.WithValue(ctx, processContextKey{}, true)
	}
	var runs map[string]*records.ProcessRun
	if stage == records.StageProcesses {
		runs = startProcesses(a, row, flows)
	}
	var rec, prior map[string]any
	for _, f := range flows {
		o := f.origin(row, "after-save")
		if f.problem != "" {
			err := &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: f.problem}
			o.triggerFault(a, &interview{}, err, triggerTime(ctx))
			return wrap(f.label, err)
		}
		run := runs[f.definitionID]
		if stage == records.StageProcesses && (run == nil || !run.Admitted()) {
			continue
		}
		if rec == nil {
			if rec, prior, err = storedRecord(ctx, a, row); err != nil {
				return err
			}
			if err = calculateSaved(ctx, a, row, flows, runs, stage, rec, prior); err != nil {
				return err
			}
		}
		now := triggerTime(ctx)
		matches, entered, err := f.entryStatus(ctx, a, rec, prior, now)
		o.triggerFault(a, &interview{}, err, now)
		if err == nil && entered && f.graph.Start != "" {
			var end waitEnd
			end, err = runAfterSave(ctx, a, a.FlowTx(), f.graph, o, f.key, rec, prior, now, run)
			if err == nil && run != nil {
				err = f.settleWaits(ctx, a, row, run, end, now)
			}
		}
		if err == nil && stage == records.StageAfterSaveFlows && len(f.graph.Trigger.Paths) > 0 {
			err = f.schedulePaths(ctx, a, row.ID(), rec, prior, now, matches, entered)
		}
		if err != nil {
			return wrap(f.label, err)
		}
	}
	if stage == records.StageProcesses {
		return retimeWaits(ctx, a, row, triggerTime(ctx))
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
		prior = priorValues(row, rec)
	}
	return rec, prior, nil
}

func priorValues(row records.SlotRow, rec map[string]any) map[string]any {
	prior := make(map[string]any, len(rec))
	for field := range rec {
		prior[field] = row.Old(field)
	}
	return prior
}

// calculateSaved completes the record, which all the stage's flows share, with
// the formula fields that any of them reads.
func calculateSaved(ctx context.Context, a *records.Automation, row records.SlotRow, flows []triggerFlow, runs map[string]*records.ProcessRun, stage records.Stage, rec, prior map[string]any) error {
	var graphs []*flow.Graph
	var dates []string
	for _, f := range flows {
		if f.problem != "" || stage == records.StageProcesses && runs[f.definitionID] == nil {
			continue
		}
		graphs = append(graphs, f.graph)
		for _, path := range f.graph.Trigger.Paths {
			dates = append(dates, path.Source)
		}
	}
	rows := []map[string]any{rec}
	if prior != nil {
		rows = append(rows, prior)
	}
	return calculate(ctx, a, row.Object(), graphs, dates, triggerTime(ctx), rows...)
}
