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
// It puts values for columns outside the catalog in extra, by column name.
// After receives the stored row, and the locked pre-update row or nil on create.
// BeforeDelete runs after the access check; AfterDelete receives the deleted row.
// PrepareDelete is mutually exclusive with BeforeDelete and AfterDelete.
// Neither delete callback runs for rows that a foreign key removes; those
// rows use cascadeDeletes (bin_cascade.go). Load says what the hook does on
// a data load (load_mode.go); registerHook refuses a hook without one.
type Hook struct {
	// PrepareDelete captures related row ids before a cascade and returns its post-delete action.
	PrepareDelete   func(context.Context, database, Principal, string) (func() error, error)
	ValidationError func(data map[string]any, err error) error
	Before          func(ctx context.Context, db database, p Principal, op string, id string, data, extra map[string]any) error
	After           func(ctx context.Context, db database, p Principal, op string, id string, before, data map[string]any) error
	BeforeDelete    func(ctx context.Context, db database, p Principal, id string) error
	AfterDelete     func(ctx context.Context, db database, p Principal, id string, before map[string]any) error
	Load            LoadBehavior
}

// Registration happens during package initialization, before requests run.
var hooks = map[string]Hook{}

func init() {
	registerHook("Event", Hook{Before: eventBefore, Load: LoadSkip})
	registerHook("Note", Hook{ValidationError: noteValidationError, Load: LoadKeep})
	registerHook("Task", Hook{Before: taskBefore, Load: LoadSkip})
	registerHook("EmailMessage", Hook{Before: emailMessageBefore, PrepareDelete: emailMessageDelete, Load: LoadKeep})
	registerHook("EmailMessageRelation", Hook{Before: emailRelationBefore, Load: LoadKeep})
}

func registerHook(object string, h Hook) {
	if h.Load == LoadUnset {
		panic(object + ": hook declares no load behavior")
	}
	if h.PrepareDelete != nil && (h.BeforeDelete != nil || h.AfterDelete != nil) {
		panic(object + ": PrepareDelete cannot be combined with BeforeDelete or AfterDelete")
	}
	hooks[object] = h
}

func hookUpdate(ctx context.Context, db database, p Principal, object, id string, data map[string]any) error {
	_, err := hookedWrite(ctx, db, p, "update", object, id, data)
	return err
}

// hookedWrite creates (op "create") or updates a record. A create's id is
// empty, or a load-mode record ID that takeLoadID checked; Before sees an
// empty id on every create.
func hookedWrite(ctx context.Context, db database, p Principal, op, object, id string, data map[string]any) (string, error) {
	h, registered := hooks[object]
	if !registered || h.Before == nil && h.After == nil && h.ValidationError == nil {
		// Delete-only hooks leave writes on the plain path.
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
		given := maps.Clone(data)
		if err = formulaDefaults(ctx, db, p, o, data); err != nil {
			return "", err
		}
		hidden = defaultsFor(p, o, data, given)
		defaultCurrency(p, o, data)
	}
	if err = Validate(p, object, data, op == "create"); err != nil {
		if h.ValidationError != nil {
			err = h.ValidationError(data, err)
		}
		return "", err
	}
	caller := maps.Clone(data)
	maps.Copy(data, hidden) // stored like hook-added values, below
	extra := map[string]any{}
	if h.Before != nil {
		hookID := id
		if op == "create" {
			hookID = ""
		}
		if err = h.Before(ctx, db, p, op, hookID, data, extra); err != nil {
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
		// Only this insert: a hook's own creates get their defaults.
		id, err = insertRecord(withoutDefaultFormulas(ctx), db, p, object, data, id, extra)
	} else {
		err = updateRecordFrom(ctx, db, p, object, id, data, extra, before)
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

// hookDelete runs the object's BeforeDelete and returns its AfterDelete, to be
// called once the row is gone, or nil.
func hookDelete(ctx context.Context, db database, p Principal, o Object, id string) (func() error, error) {
	h := hooks[o.Name]
	if h.BeforeDelete == nil && h.AfterDelete == nil && h.PrepareDelete == nil {
		return nil, nil
	}
	id, err := normalizeID(p, o.Name, id)
	if err != nil {
		return nil, dbError(pgx.ErrNoRows)
	}
	if h.PrepareDelete != nil {
		return h.PrepareDelete(ctx, db, p, id)
	}
	if h.BeforeDelete != nil {
		if err = h.BeforeDelete(ctx, db, p, id); err != nil {
			return nil, err
		}
	}
	if h.AfterDelete == nil {
		return nil, nil
	}
	before, err := hookRow(ctx, db, p, o, id, true)
	if err != nil {
		return nil, err
	}
	return func() error { return h.AfterDelete(ctx, db, p, id, before) }, nil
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
