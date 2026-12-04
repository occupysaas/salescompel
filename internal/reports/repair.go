package reports

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"strings"
)

// RepairField removes display paths ending in the deleted field or traversing
// a deleted lookup. Semantic paths remain, so running fails rather than widens.
// The supplied object still has the pre-deletion fields.
// spec: rpt-07
func RepairField(ctx context.Context, db pgx.Tx, tenant string, object metadata.Object, field string) error {
	snap, e := metadata.Load(ctx, db, tenant)
	if e != nil {
		return e
	}
	for i, o := range snap.Objects {
		if o.ID == object.ID {
			snap.Objects[i] = object
		}
	}
	rows, e := db.Query(ctx, `SELECT r.id,r.definition FROM sc_ui.reports r JOIN sc_ui.report_objects o ON o.tenant_id=r.tenant_id AND o.report_id=r.id WHERE r.tenant_id=$1 AND o.object_id=$2 FOR UPDATE OF r`, tenant, object.ID)
	if e != nil {
		return e
	}
	type saved struct {
		id  string
		raw []byte
	}
	items, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (saved, error) { var s saved; e := row.Scan(&s.id, &s.raw); return s, e })
	if e != nil {
		return e
	}
	for _, item := range items {
		d, e := decodeDefinition(item.raw, false)
		if e != nil {
			return e
		}
		base, e := snap.Object(d.Object)
		if e != nil {
			continue
		}
		columns := []string{}
		changed := false
		for _, raw := range d.Columns {
			path, e := ResolvePath(snap, base, raw)
			affected := false
			if e == nil {
				affected = path.Object.ID == object.ID && strings.EqualFold(path.Field.Name, field)
				for _, hop := range path.Hops {
					affected = affected || (hop.Object.ID == object.ID && strings.EqualFold(hop.Field.Name, field))
				}
			}
			if affected {
				changed = true
			} else {
				columns = append(columns, raw)
			}
		}
		if !changed {
			continue
		}
		// Change only the columns member, preserving absent/defaulted properties and
		// every semantic member exactly as stored. Keep the conservative object index:
		// remaining broken semantics may still touch the deleted field's object.
		raw, e := json.Marshal(columns)
		if e != nil {
			return e
		}
		if _, e = db.Exec(ctx, `UPDATE sc_ui.reports SET definition=jsonb_set(definition,'{columns}',$3::jsonb),last_modified_date=now() WHERE tenant_id=$1 AND id=$2`, tenant, item.id, raw); e != nil {
			return e
		}
	}
	return nil
}

// RepairObject leaves traversing reports and dashboard references intact.
// spec: rpt-07, dsh-02
func RepairObject(ctx context.Context, db pgx.Tx, tenant string, object metadata.Object) error {
	if _, e := db.Exec(ctx, `DELETE FROM sc_ui.report_objects o USING sc_ui.reports r WHERE o.tenant_id=$1 AND r.tenant_id=o.tenant_id AND r.id=o.report_id AND r.object_id=$2`, tenant, object.ID); e != nil {
		return e
	}
	_, e := db.Exec(ctx, `DELETE FROM sc_ui.reports WHERE tenant_id=$1 AND object_id=$2`, tenant, object.ID)
	return e
}
