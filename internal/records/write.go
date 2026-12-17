package records

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
	"sort"
	"strings"
)

type database interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func table(p Principal, object string) string {
	if p.Catalog != nil {
		o, e := p.Catalog.Object(object)
		if e == nil {
			return o.TableSQL()
		}
		return "invalid_object"
	}
	if object == "Account" {
		return "accounts"
	}
	return "invalid_object"
}

// columns returns quoted columns, SQL parameters and per-parameter casts.
// Unknown fields and values that do not coerce fail the write.
func columns(p Principal, object string, data map[string]any) ([]string, []any, []string, error) {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	cols, values, casts := []string{}, []any{}, []string{}
	for _, k := range keys {
		f, fErr := field(p, object, k)
		if fErr != nil {
			return nil, nil, nil, fErr
		}
		v, cast, coerceErr := coerce(f, data[k])
		if coerceErr != nil {
			return nil, nil, nil, coerceErr
		}
		if strings.EqualFold(object, "Account") && f.Name == "Compat_Key__c" && f.ExternalID {
			var canonical any
			if text, ok := v.(string); ok {
				key, cErr := canonicalExternalID(text)
				if cErr != nil {
					key = ""
				}
				if key != "" {
					canonical = key
				} else {
					v = nil
				}
			}
			cols = append(cols, pgx.Identifier{"compat_key_canonical"}.Sanitize())
			values = append(values, canonical)
			casts = append(casts, "")
		}
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
		values = append(values, v)
		casts = append(casts, cast)
	}
	return cols, values, casts, nil
}

func create(ctx context.Context, db database, p Principal, object string, data map[string]any) (string, error) {
	return createWithMask(ctx, db, p, maskFull, object, data)
}

func createWithMask(ctx context.Context, db database, p Principal, mask stageMask, object string, data map[string]any) (string, error) {
	s := newSaveState(db, p, "create", object, "", data, mask)
	return s.run(ctx)
}

// insertRecord writes a new row. id is generated when empty; extra holds
// physical columns supplied by setup writes or validated system hooks.
func insertRecord(ctx context.Context, db database, p Principal, mask stageMask, object string, data map[string]any, id string, extra map[string]any) (string, error) {
	s := newSaveState(db, p, "create", object, id, data, mask)
	s.extra = extra
	return s.run(ctx)
}

func appendExtra(cols []string, values []any, casts []string, extra map[string]any) ([]string, []any, []string) {
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		cols, values, casts = append(cols, pgx.Identifier{k}.Sanitize()), append(values, extra[k]), append(casts, "")
	}
	return cols, values, casts
}

func update(ctx context.Context, db database, p Principal, object, id string, data map[string]any) error {
	return updateWithMask(ctx, db, p, maskFull, object, id, data)
}

func updateWithMask(ctx context.Context, db database, p Principal, mask stageMask, object, id string, data map[string]any) error {
	s := newSaveState(db, p, "update", object, id, data, mask)
	_, err := s.run(ctx)
	return err
}

// updateRecord changes one row; extra is as for insertRecord.
func updateRecord(ctx context.Context, db database, p Principal, mask stageMask, object, id string, data map[string]any, extra map[string]any) error {
	s := newSaveState(db, p, "update", object, id, data, mask)
	s.extra = extra
	_, err := s.run(ctx)
	return err
}

// Read returns one record. fields, from REST ?fields=, limits the columns;
// a hidden or unknown name is INVALID_FIELD (D33-03). Without fields every
// readable field is returned.
func (s *Tx) Read(ctx context.Context, object, id string, fields ...string) (map[string]any, error) {
	p := s.principal
	d, err := Describe(p, object)
	if err != nil {
		return nil, err
	}
	names, err := readColumns(p, d, fields)
	if err != nil {
		return nil, err
	}
	id, err = normalizeID(p, object, id)
	if err != nil {
		return nil, errNoResource
	}
	text := "SELECT " + strings.Join(names, ",") + " FROM " + object + " WHERE Id = '" + id + "' LIMIT 1"
	res, err := s.Query(ctx, text, soql.Options{BatchSize: 1})
	if err != nil {
		return nil, err
	}
	if res.TotalSize == 0 {
		return nil, errNoResource // also for a record in the bin (D30-13)
	}
	return res.Records[0], nil
}

// SelectFields resolves the fields a Collections retrieve names, through the
// same permission-aware lookup as Read (D33-03), and adds Id, which retrieve
// uses to put each row back at its requested position.
func SelectFields(p Principal, object string, fields []string) ([]string, error) {
	d, err := Describe(p, object)
	if err != nil {
		return nil, err
	}
	names, err := readColumns(p, d, fields)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if n == "Id" {
			return names, nil
		}
	}
	return append(names, "Id"), nil
}
func (s *Tx) UpsertAccount(ctx context.Context, key string, data map[string]any) (string, bool, error) {
	return s.UpsertAccountIf(ctx, key, data, nil)
}

// UpsertAccountIf is UpsertAccount with a precondition on an existing row:
// check runs after the row is locked and readable, before any write. A new
// row is created without it (D30-23).
func (s *Tx) UpsertAccountIf(ctx context.Context, key string, data map[string]any, check Precondition) (string, bool, error) {
	return s.UpsertBy(ctx, "Account", legacyKeyField, key, data, check)
}

// errNoResource is REST's answer for a GET of an unknown or deleted record.
var errNoResource = problem(404, "NOT_FOUND", "The requested resource does not exist")

// errObjectNotFound is REST's answer for an unknown object, also given for
// a hidden one (D33-02) so the two can't be told apart on any write path.
var errObjectNotFound = problem(404, "NOT_FOUND", "Object not found")

// errInsufficientAccess is the 403 for a missing object permission (D33-06),
// Manage Users (D33-08), a profile-owned row (D33-21) or an operation the
// object doesn't support (D33-31).
var errInsufficientAccess = problem(403, "INSUFFICIENT_ACCESS_OR_READONLY", "insufficient access rights on object id")

// writeAccess checks a write against the object and its operation flags,
// then, outside the setup objects (whose rules are in setupWrite), the
// object permission for op and the field permissions for data. op is
// create, update, delete or upsert (create or edit).
func writeAccess(p Principal, object, op string, data map[string]any) (Object, error) {
	o, err := p.Catalog.Object(object)
	if err != nil || !Readable(p, o.Name) {
		return Object{}, errObjectNotFound // D33-02
	}
	if loadSystemWrite(p, o, op) {
		return o, nil
	}
	if err := systemWriteError(o.Name, op); err != nil {
		return Object{}, err
	}
	if !(op == "create" && o.Createable || op == "update" && o.Updateable || op == "delete" && o.Deletable || op == "upsert" && (o.Createable || o.Updateable)) {
		return Object{}, errInsufficientAccess // D33-31
	}
	if metadata.IsSetupObject(o.Name) {
		return o, nil
	}
	a := p.Perms.Object(o.Name)
	if !(op == "create" && a.Create || op == "update" && a.Edit || op == "delete" && a.Delete || op == "upsert" && (a.Create || a.Edit)) {
		return Object{}, errInsufficientAccess // D33-06
	}
	return o, fieldWriteAccess(p, o, data)
}

// fieldWriteAccess refuses a field the caller can't read as nonexistent
// (D33-04) and a readable one they can't edit (D33-05). Names the catalog
// doesn't know, and fields no one can write, are left to Validate.
func fieldWriteAccess(p Principal, o Object, data map[string]any) error {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, f := range o.Fields {
			if !strings.EqualFold(f.Name, k) {
				continue
			}
			if !p.Perms.FieldRead(o.Name, f) {
				return fieldProblem("INVALID_FIELD", "No such column '"+k+"' on sobject of type "+o.Name, k) // D33-04
			}
			if (f.Createable || f.Updateable) && !p.Perms.FieldEdit(o.Name, f) {
				return fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: "+f.Name+
					". Please check the security settings of this field and verify that it is read-only for this user.", f.Name) // D33-05
			}
		}
	}
	return nil
}

func accountObject(p Principal) Object {
	o, _ := p.Catalog.Object("Account")
	return o
}
