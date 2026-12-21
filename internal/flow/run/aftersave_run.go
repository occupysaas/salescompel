package run

import (
	"context"
	"reflect"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// RunAfterSave executes one checked after-save interview in the caller's save unit.
func RunAfterSave(ctx context.Context, a *records.Automation, q formula.Querier, g *flow.Graph, o Origin, key string, rec, prior map[string]any, now time.Time) error {
	_, err := runAfterSave(ctx, a, q, g, o, key, rec, prior, now, nil)
	return err
}

func runAfterSave(ctx context.Context, a *records.Automation, q formula.Querier, g *flow.Graph, o Origin, key string, rec, prior map[string]any, now time.Time, run *records.ProcessRun) (end waitEnd, err error) {
	if run != nil {
		ctx = records.WithProcessSaves(ctx)
	}
	i := &interview{}
	defer func() { o.triggerFault(a, i, err, now) }()
	r := runner{origin: o, ctx: ctx, auto: a, q: q, g: g, now: now, mode: records.ModeSystem, triggerKey: key, members: []*interview{i}}
	r.start(i, nil)
	r.store(i, "$Record", value.Rec(g.Trigger.Object, rec))
	if prior != nil {
		r.store(i, "$Record__Prior", value.Rec(g.Trigger.Object, prior))
	}
	r.defaults()
	for groups, ok := r.step(); ok; groups, ok = r.step() {
		// A single interview can reach only one record element per step.
		g := groups[0]
		// Charge the first action before its DML can start a nested interview.
		if run != nil && (g.node.Record == nil || g.node.Record.Op != "lookup") {
			run.Count()
			run = nil
		}
		r.element(g, rec)
	}
	if r.err != nil {
		return end, r.err
	}
	if r.limited {
		return end, &records.LimitError{Message: limitMessage}
	}
	if i.custom != nil {
		return end, i.custom
	}
	if faults := i.result.Errors; len(faults) > 0 {
		code := "CANNOT_EXECUTE_FLOW_TRIGGER"
		if i.elementKind == "subflows" || faults[0].StatusCode == "SELF_RESCHEDULING_ASYNC_PATH" {
			code = faults[0].StatusCode
		}
		return end, &FlowError{Code: code, Message: faults[0].Message, Element: faults[0].Element, ElementKind: faults[0].ElementKind}
	}
	if run != nil && i.wait != nil {
		run.Count()
	}
	return i.waitEnd(g.Trigger), nil
}

// Keep only updateable fields whose typed value changed during the interview.
func changedRecordFields(data, original map[string]any, fields map[string]metadata.Field) {
	for name, raw := range data {
		f := fields[name]
		if !f.Updateable || reflect.DeepEqual(raw, original[name]) {
			delete(data, name)
			continue
		}
		before, e1 := value.FromField(f, original[name])
		after, e2 := value.FromField(f, raw)
		if e1 == nil && e2 == nil && reflect.DeepEqual(before.Param(), after.Param()) {
			delete(data, name)
		}
	}
}
