package workflow

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/recordid"
)

// syncMessages gives each message of a file its outbound_messages row. old is
// what was stored before the merge. A message that was there keeps its row,
// with the id a receiver knows and the switch; without a row it gets one that
// is off, also when the file doesn't name it: a check of the deploy counts on
// it, and Setup lists it. Any other message is new and starts with send. A row that already
// has its name was left by a server that doesn't know the table, so it goes
// first, with its deliveries: the new message must not inherit them (D98-04).
// Without send, a message that was there and gets another endpoint, other fields
// or another user to send as is turned off: nobody has agreed yet to what it
// would send now, or where.
func syncMessages(ctx context.Context, tx pgx.Tx, old, file Set, send bool) error {
	stored := map[string]bool{}
	for _, a := range old.Others {
		if a.Type != outboundKind {
			continue
		}
		stored[strings.ToLower(a.Name)] = true
		id, err := recordid.New("04k")
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) VALUES(`+tenant+`,$1,$2,$3,false)
 ON CONFLICT (tenant_id,lower(sobject_type),lower(name)) DO NOTHING`, id, file.Object, a.Name); err != nil {
			return err
		}
	}
	for _, a := range file.Others {
		if a.Type != outboundKind {
			continue
		}
		known := stored[strings.ToLower(a.Name)]
		if !known {
			if _, err := RemoveMessage(ctx, tx, file.Object, a.Name); err != nil {
				return err
			}
		}
		stop := known && !send && MessageChange(old, file, a.Name) != ""
		id, err := recordid.New("04k")
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sc_flow.outbound_messages AS m(tenant_id,id,sobject_type,name,sending) VALUES(`+tenant+`,$1,$2,$3,$4)
 ON CONFLICT (tenant_id,lower(sobject_type),lower(name)) DO UPDATE SET sobject_type=excluded.sobject_type,name=excluded.name,sending=m.sending AND NOT $5
 WHERE (m.sobject_type,m.name) IS DISTINCT FROM (excluded.sobject_type,excluded.name) OR (m.sending AND $5)`, id, file.Object, a.Name, send && !known, stop); err != nil {
			return err
		}
	}
	return nil
}

// MessageChange says, for a warning, what a file changes about where a stored
// message goes, what it sends or as whom, and "" when none of it changes. The
// order and the case of the fields don't count, and neither does Id, which is
// always sent. Another API version doesn't count: it only goes into two URLs of
// the envelope (D98-16). A stored message that can't be read may have been any
// other.
func MessageChange(old, file Set, name string) string {
	find := func(s Set) OutboundMessage {
		for n, m := range s.Messages {
			if strings.EqualFold(n, name) {
				return m
			}
		}
		return OutboundMessage{Invalid: true}
	}
	was, is := find(old), find(file)
	if was.Invalid {
		return "The stored message can't be read"
	}
	var changed []string
	if was.Endpoint != is.Endpoint {
		changed = append(changed, "endpoint")
	}
	if !slices.Equal(sentFields(was), sentFields(is)) {
		changed = append(changed, "fields")
	}
	if !strings.EqualFold(was.User, is.User) {
		changed = append(changed, "user to send as")
	}
	if len(changed) == 0 {
		return ""
	}
	return "The " + strings.Join(changed, " and the ") + " changed"
}

func sentFields(m OutboundMessage) []string {
	out := []string{"id"}
	for _, f := range m.Fields {
		out = append(out, strings.ToLower(f))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// RemoveMessage deletes the row of one message, not its definition, and returns
// how many deliveries went with it.
func RemoveMessage(ctx context.Context, tx pgx.Tx, object, name string) (int64, error) {
	return removeMessages(ctx, tx, object, &name)
}

// RemoveMessages is RemoveMessage for all messages of an object.
func RemoveMessages(ctx context.Context, tx pgx.Tx, object string) (int64, error) {
	return removeMessages(ctx, tx, object, nil)
}

func removeMessages(ctx context.Context, tx pgx.Tx, object string, name *string) (int64, error) {
	// A sender locks the message first and then its deliveries (D98-06), so this
	// does too. No save can queue another delivery from here on.
	const which = ` tenant_id=` + tenant + ` AND lower(sobject_type)=lower($1) AND ($2::text IS NULL OR lower(name)=lower($2))`
	if _, err := tx.Exec(ctx, `SELECT FROM sc_flow.outbound_messages WHERE`+which+` ORDER BY id FOR UPDATE`, object, name); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=`+tenant+` AND message_id IN (SELECT id FROM sc_flow.outbound_messages WHERE`+which+`)`, object, name)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM sc_flow.outbound_messages WHERE`+which, object, name)
	return tag.RowsAffected(), err
}

// orphans are the rows whose message is gone: a server that doesn't know the
// table deleted it and left them.
const orphans = ` FROM sc_flow.outbound_messages m WHERE m.tenant_id=` + tenant + ` AND NOT EXISTS(SELECT FROM sc_setup.workflow_actions a
 WHERE a.tenant_id=m.tenant_id AND a.kind='` + outboundKind + `' AND lower(a.sobject_type)=lower(m.sobject_type) AND lower(a.name)=lower(m.name))`

// OrphanMessages tells whether RemoveOrphanMessages has something to remove.
func OrphanMessages(ctx context.Context, tx pgx.Tx) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT`+orphans+`)`).Scan(&found)
	return found, err
}

// RemoveOrphanMessages deletes the rows without a message, with their
// deliveries, so that a later message of that name can't inherit them.
func RemoveOrphanMessages(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE`+orphans)
	return err
}
