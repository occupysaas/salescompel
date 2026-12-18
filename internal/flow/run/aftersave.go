package run

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"salescompel/internal/records"
)

func init() {
	records.RegisterSlot(records.StageAfterSaveFlows, "*", afterSave)
}

// afterSave runs the object's active after-save flows for a created or
// updated record. A master save after a roll-up never reaches this stage
// (its mask leaves out StageAfterSaveFlows, D68-08), nor does a record's
// second save in one transaction (D69-03a).
func afterSave(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	if row.Op() != "create" && row.Op() != "update" {
		return nil
	}
	list, err := activeFlows(ctx, a)
	if err != nil {
		return err
	}
	var rec, prior map[string]any
	for _, f := range list.after[strings.ToLower(row.Object())] {
		if !f.runsOn(row.Op()) {
			continue
		}
		if f.problem != "" {
			return afterSaveError(f.label, &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: f.problem})
		}
		if rec == nil {
			if rec, prior, err = storedRecord(ctx, a, list.tenant, row); err != nil {
				return err
			}
		}
		now := time.Now()
		ok, err := f.entered(ctx, a, rec, prior, now)
		if err == nil && ok {
			err = RunAfterSave(ctx, a, a.FlowTx(), f.graph, f.key, rec, prior, now)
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
	limit, fault, ok := triggerFailure(label, err)
	switch {
	case !ok:
		return err
	case limit != nil:
		return limit
	}
	code, message := "CANNOT_EXECUTE_FLOW_TRIGGER", err.Error()
	if fault != nil {
		code, message = fault.Code, fault.Message
	}
	return &records.APIError{Status: 400, Code: code, Message: flowPrefix(label) + "CANNOT_EXECUTE_FLOW_TRIGGER: " + message, Fields: []string{}}
}

// storedRecord reads the record as the save stored it, with its Id, system
// fields and before-save changes, and its prior values on update.
func storedRecord(ctx context.Context, a *records.Automation, tenant string, row records.SlotRow) (rec, prior map[string]any, err error) {
	object, err := a.Object(row.Object())
	if err != nil {
		return nil, nil, err
	}
	id := row.ID()
	if old, ok := row.Old("Id").(string); ok && old != "" {
		id = old
	}
	var raw []byte
	if err := a.FlowTx().QueryRow(ctx, "SELECT to_jsonb(r) FROM "+object.TableSQL()+" r WHERE tenant_id=$1 AND id=$2", tenant, id).Scan(&raw); err != nil {
		return nil, nil, err
	}
	var physical map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&physical); err != nil {
		return nil, nil, err
	}
	rec = map[string]any{}
	if row.Op() == "update" {
		prior = map[string]any{}
	}
	for _, f := range object.Fields {
		rec[f.Name] = physical[f.Column]
		if prior != nil {
			prior[f.Name] = row.Old(f.Name)
		}
	}
	return rec, prior, nil
}
