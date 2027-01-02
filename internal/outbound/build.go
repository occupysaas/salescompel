package outbound

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/workflow"
)

// target is what a message says at the time of a delivery. A redeploy between
// two attempts therefore counts, also for deliveries queued before it.
type target struct {
	off      bool   // The switch is off, or the message is gone.
	failure  string // Why nothing can be sent: ErrorMessage or ErrorUser.
	endpoint string
	version  string // Always with a fraction, such as 65.0.
	user     string // The id of the "User to send as".
	object   string
	columns  []Column
	revision int64 // Of the catalog that all of this was read by.
}

// target reads the switch, the definition and the user of b's message.
func (w *Worker) target(ctx context.Context, tenant string, b *batch) (target, error) {
	var t target
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		// The catalog's lock comes first, as in a save and in a deploy.
		snap, err := metadata.Load(ctx, tx, tenant)
		if err != nil {
			return err
		}
		t.revision = snap.Revision
		var on bool
		err = tx.QueryRow(ctx, "SELECT sending FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND id=$2", tenant, b.message).Scan(&on)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !on {
			t.off = true
			return nil
		}
		t.failure = ErrorMessage
		object, err := snap.Object(b.object)
		if err != nil {
			return nil // The object is gone, and nothing else is wrong.
		}
		set, err := workflow.Load(ctx, tx, object.Name)
		if err != nil {
			return err
		}
		names := slices.Collect(maps.Keys(set.Messages))
		i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, b.name) })
		if i < 0 {
			return nil
		}
		m := set.Messages[names[i]]
		if runs, _ := workflow.CheckOutbound(&snap, object, m); !runs {
			return nil
		}
		if t.columns, err = Columns(object, m.Fields); err != nil {
			return nil
		}
		t.object, t.endpoint, t.version = object.Name, m.Endpoint, m.APIVersion
		if !strings.Contains(t.version, ".") {
			t.version += ".0"
		}
		t.failure = ""
		err = tx.QueryRow(ctx, "SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2) AND is_active", tenant, m.User).Scan(&t.user)
		if errors.Is(err, pgx.ErrNoRows) {
			t.failure = ErrorUser
			return nil
		}
		return err
	})
	return t, err
}

// values reads the records of b as the "User to send as". current is false when
// the catalog has changed since t was read, which could mean another user or
// other fields.
func (w *Worker) values(ctx context.Context, tenant string, t target, b *batch) (values map[string]map[string]any, current bool, err error) {
	fields := make([]string, len(t.columns))
	for i, c := range t.columns {
		fields[i] = c.Name
	}
	wanted := make([]string, len(b.deliveries))
	for i, d := range b.deliveries {
		wanted[i] = d.record
	}
	err = w.Records.Within(ctx, tenant, t.user, func(tx *records.Tx) (err error) {
		values, current, err = tx.OutboundValues(ctx, t.revision, t.object, fields, wanted)
		return err
	})
	return values, current, err
}

func (w *Worker) header(tenant string, t target, b *batch) Header {
	org := w.OrgID(tenant)
	base := strings.TrimRight(w.PublicURL, "/") + "/services/Soap/"
	return Header{OrgID: org, ActionID: b.message, EnterpriseURL: base + "c/" + t.version + "/" + org, PartnerURL: base + "u/" + t.version + "/" + org,
		Object: t.object, Columns: t.columns}
}

// parts is a batch cut into what one envelope holds, what no longer fits into
// it and what can't be written at all.
type parts struct {
	body            []byte
	sent, rest, bad []delivery
}

// build writes one envelope for the deliveries. One whose values can't be
// written doesn't keep the others back.
func build(h Header, ds []delivery, values map[string]map[string]any, limit int) parts {
	note := func(d delivery) []Notification {
		return []Notification{{ID: d.id, RecordID: d.record, Values: values[d.record]}}
	}
	var p parts
	var notes []Notification
	for _, d := range ds {
		notes = append(notes, note(d)...)
	}
	body, n, err := envelope(h, notes, limit)
	if err != nil {
		var good []delivery
		notes = nil
		for _, d := range ds {
			if _, _, err := envelope(h, note(d), limit); err != nil {
				p.bad = append(p.bad, d)
				continue
			}
			good, notes = append(good, d), append(notes, note(d)...)
		}
		if ds = good; len(ds) == 0 {
			return p
		}
		if body, n, err = envelope(h, notes, limit); err != nil {
			return parts{bad: append(p.bad, ds...)}
		}
	}
	p.body, p.sent, p.rest = body, ds[:n], ds[n:]
	return p
}
