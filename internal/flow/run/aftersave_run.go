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
func RunAfterSave(ctx context.Context, a *records.Automation, q formula.Querier, g *flow.Graph, o Origin, key string, rec, prior map[string]any, now time.Time) (err error) {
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
		r.element(groups[0], rec)
	}
	if r.err != nil {
		return r.err
	}
	if r.limited {
		return &records.LimitError{Message: limitMessage}
	}
	if i.custom != nil {
		return i.custom
	}
	if faults := i.result.Errors; len(faults) > 0 {
		code := "CANNOT_EXECUTE_FLOW_TRIGGER"
		if i.elementKind == "subflows" {
			code = faults[0].StatusCode
		}
		return &FlowError{Code: code, Message: faults[0].Message, Element: faults[0].Element, ElementKind: faults[0].ElementKind}
	}
	return nil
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
