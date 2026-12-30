package metadata

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// loadOutboundMessages adds the names of the tenant's outbound messages that
// passed their last check to out. A message that nothing has checked yet has
// no result, so it is left out.
func loadOutboundMessages(ctx context.Context, tx pgx.Tx, out *Snapshot) error {
	rows, err := tx.Query(ctx, "SELECT sobject_type,name FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND runs", out.Tenant)
	if err != nil {
		return err
	}
	var object, name string
	_, err = pgx.ForEachRow(rows, []any{&object, &name}, func() error {
		key := strings.ToLower(object)
		if out.OutboundMessages == nil {
			out.OutboundMessages = map[string]map[string]string{}
		}
		if out.OutboundMessages[key] == nil {
			out.OutboundMessages[key] = map[string]string{}
		}
		out.OutboundMessages[key][strings.ToLower(name)] = name
		return nil
	})
	return err
}

// OutboundMessage finds the outbound message of object named name, both in any
// case, among those that can be sent. It returns the name as stored.
func (s Snapshot) OutboundMessage(object, name string) (string, bool) {
	stored, ok := s.OutboundMessages[strings.ToLower(object)][strings.ToLower(name)]
	return stored, ok
}
