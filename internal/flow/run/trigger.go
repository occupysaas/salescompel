package run

import (
	"context"
	"reflect"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/records"
)

// FlowError carries the unhandled interview fault for a record save.
type FlowError struct{ Code, Message, Element, ElementKind string }

func (e *FlowError) Error() string { return e.Message }

// RunRecord executes one checked before-save graph in the caller's save unit.
// key identifies the flow API name and version, joined by "#".
func RunRecord(ctx context.Context, a *records.Automation, q formula.Querier, g *flow.Graph, o Origin, key string, rec, prior map[string]any, now time.Time) (changes map[string]any, err error) {
	i := &interview{}
	defer func() { o.triggerFault(a, i, err, now) }()
	r := runner{origin: o, ctx: ctx, auto: a, q: q, g: g, now: now, mode: records.ModeSystem, triggerKey: key, members: []*interview{i}}
	r.start(i, nil)
	r.store(i, "$Record", value.Rec(g.Trigger.Object, rec))
	if prior != nil {
		r.store(i, "$Record__Prior", value.Rec(g.Trigger.Object, prior))
	}
	r.drive()
	if r.err != nil {
		return nil, r.err
	}
	if r.limited {
		return nil, &records.LimitError{Message: limitMessage}
	}
	if i.custom != nil {
		return nil, i.custom
	}
	if faults := i.result.Errors; len(faults) > 0 {
		return nil, &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: faults[0].Message, Element: faults[0].Element, ElementKind: faults[0].ElementKind}
	}
	final := i.values["$Record"]
	fields := final.Wire(final.Type()).(map[string]any)
	changes = map[string]any{}
	for ref, f := range g.Fields {
		if !strings.HasPrefix(ref, "$Record.") {
			continue
		}
		name := f.Name
		raw := fields[name]
		if reflect.DeepEqual(rec[name], raw) {
			continue
		}
		// The slot and the assignment may represent the same scalar differently.
		before, oldErr := value.FromField(f, rec[name])
		after, newErr := value.FromField(f, raw)
		if oldErr == nil && newErr == nil && reflect.DeepEqual(before.Param(), after.Param()) {
			continue
		}
		changes[name] = raw
	}
	return changes, nil
}
