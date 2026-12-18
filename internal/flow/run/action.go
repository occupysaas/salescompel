package run

import (
	"encoding/json"
	"errors"
	"strings"

	"salescompel/internal/records"
)

func (r *runner) action(g group) {
	inputs := make([]map[string]json.RawMessage, len(g.members))
	for j := range inputs {
		inputs[j] = make(map[string]json.RawMessage)
	}
	eval := r.evaluate(g.members)
	for _, p := range g.node.Action.Inputs {
		for j, v := range eval.operand(p.Value) {
			if r.err != nil || r.limited {
				return
			}
			raw, err := json.Marshal(v.Wire(v.Type()))
			if err != nil {
				r.err = err
				return
			}
			inputs[j][p.Name] = raw
		}
	}
	for j, i := range g.members {
		if i.done() {
			continue
		}
		f := r.origin.Failure(i.index, i.guid, Error{Element: i.element, ElementKind: i.elementKind}, r.now)
		ctx := r.ctx
		if r.triggerKey == "" {
			ctx = records.WithBatchOwners(ctx, []int{i.index})
		}
		err := r.auto.QueueEmail(ctx, r.mode, records.FlowEmail{Inputs: inputs[j], Failure: f}, r.now)
		if err == nil {
			i.next = g.node.Next
			continue
		}
		var api *records.APIError
		if errors.As(err, &api) && api.Status < 500 {
			msg := api.Message
			if strings.HasPrefix(msg, "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: ") {
				msg += "\n"
			}
			r.fault(g.node, i, api.Code, msg)
		} else {
			r.recordError(group{g.node, []*interview{i}}, err)
			return
		}
	}
}
