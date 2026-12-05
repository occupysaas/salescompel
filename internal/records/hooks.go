package records

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
)

// Hook runs inside the record's transaction (and any enclosing savepoint).
// Before receives validated caller values and may add system-written fields.
// After receives the stored row, and the locked pre-update row or nil on create.
type Hook struct {
	ValidationError func(data map[string]any, err error) error
	Before          func(ctx context.Context, db database, p Principal, op string, id string, data map[string]any) error
	After           func(ctx context.Context, db database, p Principal, op string, id string, before, data map[string]any) error
}

// Registration happens during package initialization, before requests run.
var hooks = map[string]Hook{}

func registerHook(object string, h Hook) { hooks[object] = h }

func hookCreate(ctx context.Context, db database, p Principal, object string, data map[string]any) (string, error) {
	return hookedWrite(ctx, db, p, "create", object, "", data)
}

func hookUpdate(ctx context.Context, db database, p Principal, object, id string, data map[string]any) error {
	_, err := hookedWrite(ctx, db, p, "update", object, id, data)
	return err
}

func hookedWrite(ctx context.Context, db database, p Principal, op, object, id string, data map[string]any) (string, error) {
	h, registered := hooks[object]
	if !registered {
		if op == "create" {
			return insertRecord(ctx, db, p, object, data, id, nil)
		}
		return id, updateRecord(ctx, db, p, object, id, data, nil)
	}
	o, err := p.Catalog.Object(object)
	if err != nil {
		return "", err
	}
	if op == "update" {
		id, err = normalizeID(p, object, id)
		if err != nil {
			return "", dbError(pgx.ErrNoRows)
		}
	}
	data, err = canonicalFields(p, object, data)
	if err != nil {
		return "", err
	}
	data, err = normalizeReferences(p, object, data)
	if err != nil {
		return "", err
	}
	var hidden map[string]any
	if op == "create" {
		hidden = defaultsFor(p, o, data)
	}
	if err = Validate(p, object, data, op == "create"); err != nil {
		if h.ValidationError != nil {
			err = h.ValidationError(data, err)
		}
		return "", err
	}
	caller := maps.Clone(data)
	maps.Copy(data, hidden) // stored like hook-added values, below
	if h.Before != nil {
		if err = h.Before(ctx, db, p, op, id, data); err != nil {
			return "", err
		}
	}
	// Before acquires parent locks before the snapshot locks a child row.
	var before map[string]any
	if op == "update" && h.After != nil {
		before, err = hookRow(ctx, db, p, o, id, true)
		if err != nil {
			return "", err
		}
	}
	// Hook-added values bypass caller field permissions and writable flags,
	// but retain the catalog's type coercion. Never mutate the caller's map.
	extra := map[string]any{}
	for _, f := range o.Fields {
		v, exists := data[f.Name]
		if _, supplied := caller[f.Name]; !exists || supplied {
			continue
		}
		value, _, e := coerce(f, v)
		if e != nil {
			return "", e
		}
		extra[f.Column] = value
		delete(data, f.Name)
	}
	if op == "create" {
		id, err = insertRecord(ctx, db, p, object, data, id, extra)
	} else {
		err = updateRecord(ctx, db, p, object, id, data, extra)
	}
	if err != nil {
		return "", err
	}
	if h.After != nil {
		current, e := hookRow(ctx, db, p, o, id, false)
		if e != nil {
			return "", e
		}
		if err = h.After(ctx, db, p, op, id, before, current); err != nil {
			return "", err
		}
	}
	return id, nil
}

// hookRow reads internal values without applying caller FLS. JSON numbers
// retain their decimal spelling, including amounts beyond float64 precision.
func hookRow(ctx context.Context, db database, p Principal, o Object, id string, lock bool) (map[string]any, error) {
	suffix := ""
	if lock {
		// The lock an UPDATE takes itself. FOR UPDATE would also hold up the
		// foreign key check of a lookup to this row, and can deadlock with it.
		suffix = " FOR NO KEY UPDATE"
	}
	var raw []byte
	if err := db.QueryRow(ctx, "SELECT to_jsonb(r) FROM "+o.TableSQL()+" r WHERE tenant_id=$1 AND id=$2"+suffix, p.Tenant, id).Scan(&raw); err != nil {
		return nil, dbError(err)
	}
	var physical map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&physical); err != nil {
		return nil, dbError(err)
	}
	row := map[string]any{}
	for _, f := range o.Fields {
		row[f.Name] = physical[f.Column]
	}
	return row, nil
}

func systemWriteError(object, op string) error {
	if policy.SystemWrittenObject(object) {
		verb := map[string]string{"create": "inserted", "update": "updated", "upsert": "updated", "delete": "deleted"}[op]
		return invalid("CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY", "entity type cannot be "+verb+": Opportunity History")
	}
	return nil
}
