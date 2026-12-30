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
		out.AddOutboundMessage(object, name)
		return nil
	})
	return err
}

// AddOutboundMessage lists a message that can be sent. It changes the maps in
// place, so the snapshot must be the caller's own.
func (s *Snapshot) AddOutboundMessage(object, name string) {
	key := strings.ToLower(object)
	if s.OutboundMessages == nil {
		s.OutboundMessages = map[string]map[string]string{}
	}
	if s.OutboundMessages[key] == nil {
		s.OutboundMessages[key] = map[string]string{}
	}
	s.OutboundMessages[key][strings.ToLower(name)] = name
}

// OutboundMessage finds the outbound message of object named name, both in any
// case, among those that can be sent. It returns the name as stored.
func (s Snapshot) OutboundMessage(object, name string) (string, bool) {
	stored, ok := s.OutboundMessages[strings.ToLower(object)][strings.ToLower(name)]
	return stored, ok
}
