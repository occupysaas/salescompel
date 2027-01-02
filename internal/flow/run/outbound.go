package run

import (
	"errors"

	"salescompel/internal/records"
)

// message queues an outbound message for the record that started each
// interview. A message that is off queues nothing and the flow goes on. A
// missing message, or one that can't be sent, takes the fault connector.
// original is the triggering record as saved, for a flow that runs in its save.
func (r *runner) message(g group, original map[string]any) {
	m := g.node.Action.Message
	for _, i := range g.members {
		if i.done() {
			continue
		}
		// Not from $Record: a Create Records element that copies it leaves the
		// id of the copy there. Origin has none for a record that this save
		// creates.
		if r.scheduled != nil {
			original = r.scheduled[i.index]
		}
		id, _ := original["Id"].(string)
		ctx := r.ctx
		if r.triggerKey == "" {
			ctx = records.WithBatchOwners(ctx, []int{i.index})
		}
		err := r.auto.QueueOutbound(ctx, m.Object, id, m.Name, r.now)
		if err == nil {
			i.next = g.node.Next
			continue
		}
		var api *records.APIError
		if errors.As(err, &api) && api.Status < 500 {
			r.fault(g.node, i, api.Code, api.Message)
		} else {
			r.recordError(group{g.node, []*interview{i}}, err)
			return
		}
	}
}
