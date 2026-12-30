package records

import (
	"context"
	"slices"
	"time"

	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

// OutboundLifetime is how long a queued outbound message is tried (D98-09).
const OutboundLifetime = 24 * time.Hour

// workflowMessages queues the outbound messages among refs, each once, on the
// save's own transaction: work that rolls back sends nothing. A delivery names
// the record and holds none of its values, because a worker reads them when it
// sends (D98-02). A message that is off or can't be sent does nothing. Like the
// tasks, a delivery counts against no limit (D98-17).
func (s *saveState) workflowMessages(ctx context.Context, set *workflow.Set, refs []workflow.ActionRef) error {
	var names []string
	for _, ref := range refs {
		m, ok := set.Messages[ref.Name]
		if ref.Type != "OutboundMessage" || !ok || slices.Contains(names, ref.Name) {
			continue
		}
		if runs, _ := workflow.CheckOutbound(s.p.Catalog, s.o, m); runs {
			names = append(names, ref.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return queueOutbound(ctx, s.db, s.p.Tenant, s.o.Name, s.id, names, s.workflowEnv.Now)
}

// queueOutbound queues one delivery for each of an object's named messages
// whose switch is on, due at once.
func queueOutbound(ctx context.Context, db database, tenant, object, record string, names []string, now time.Time) error {
	ids := make([]string, len(names))
	for i := range ids {
		var err error
		if ids[i], err = recordid.New("04l"); err != nil {
			return err
		}
	}
	markWrittenOn(ctx, db) // before the statement: a failed one is not undone yet
	_, err := db.Exec(ctx, `INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,due_at,expires_at,created_at,updated_at)
 SELECT m.tenant_id,n.id,m.id,$3,$6,$7,$6,$6 FROM unnest($4::text[],$5::text[]) AS n(id,name)
 JOIN sc_flow.outbound_messages m ON m.tenant_id=$1 AND lower(m.sobject_type)=lower($2) AND lower(m.name)=lower(n.name) AND m.sending`,
		tenant, object, record, ids, names, now, now.Add(OutboundLifetime))
	return dbError(err)
}
