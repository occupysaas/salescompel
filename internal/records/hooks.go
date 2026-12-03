package records

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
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

// hookCreateWith is hookCreate with system-written values. They pass no caller
// permission, writable flag or lookup check, so the calling code must have
// established that the caller may make them.
func hookCreateWith(ctx context.Context, db database, p Principal, object string, data, system map[string]any) (string, error) {
	return hookedWriteWith(ctx, db, p, "create", object, "", data, system)
}

func hookUpdate(ctx context.Context, db database, p Principal, object, id string, data map[string]any) error {
	_, err := hookedWrite(ctx, db, p, "update", object, id, data)
	return err
}

func hookedWrite(ctx context.Context, db database, p Principal, op, object, id string, data map[string]any) (string, error) {
	return hookedWriteWith(ctx, db, p, op, object, id, data, nil)
}

func hookedWriteWith(ctx context.Context, db database, p Principal, op, object, id string, data, system map[string]any) (string, error) {
	extra, err := systemColumns(p, object, system)
	if err != nil {
		return "", err
	}
	h, registered := hooks[object]
	if !registered {
		if op == "create" {
			return insertRecord(ctx, db, p, object, data, id, extra)
		}
		return id, updateRecord(ctx, db, p, object, id, data, extra)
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
	if op == "create" {
		applyDefaults(o, data)
	}
	if err = Validate(p, object, data, op == "create"); err != nil {
		if h.ValidationError != nil {
			err = h.ValidationError(data, err)
		}
		return "", err
	}
	caller := maps.Clone(data)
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
	if extra == nil {
		extra = map[string]any{}
	}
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

// systemColumns coerces system-written values to their physical columns.
func systemColumns(p Principal, object string, system map[string]any) (map[string]any, error) {
	if len(system) == 0 {
		return nil, nil
	}
	o, err := p.Catalog.Object(object)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for name, v := range system {
		f, ok := objectField(o, name)
		if !ok {
			return nil, problem(500, "SERVER_UNAVAILABLE", "Unknown system field")
		}
		if out[f.Column], _, err = coerce(f, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// insertSystemRecord inserts a record made only of system-written values. Like
// hookCreateWith, it checks nothing about the caller.
func insertSystemRecord(ctx context.Context, db database, p Principal, o Object, values map[string]any) (string, error) {
	system, err := systemColumns(p, o.Name, values)
	if err != nil {
		return "", err
	}
	id, err := recordid.New(o.Prefix)
	if err != nil {
		return "", dbError(err)
	}
	cols, args, _ := appendExtra([]string{"tenant_id", "id"}, []any{p.Tenant, id}, []string{"", ""}, system)
	marks := make([]string, len(args))
	for i := range marks {
		marks[i] = "$" + itoa(i+1)
	}
	_, err = db.Exec(ctx, "INSERT INTO "+o.TableSQL()+" ("+strings.Join(cols, ",")+") VALUES ("+strings.Join(marks, ",")+")", args...)
	return id, dbError(err)
}

// hookRow reads internal values without applying caller FLS. JSON numbers
// retain their decimal spelling, including amounts beyond float64 precision.
func hookRow(ctx context.Context, db database, p Principal, o Object, id string, lock bool) (map[string]any, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	return storedRow(ctx, db, p, o, id, suffix)
}

// storedRow is hookRow with the given row lock clause.
func storedRow(ctx context.Context, db database, p Principal, o Object, id, suffix string) (map[string]any, error) {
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
