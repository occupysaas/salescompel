package records

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"salescompel/internal/contract"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// MultipleMatchError is the answer to an upsert whose key matches more than
// one record the caller can read. IDs are sorted. REST turns it into a 300
// with the record URLs; Bulk into DUPLICATE_EXTERNAL_ID (D32-23).
type MultipleMatchError struct{ IDs []string }

func (e *MultipleMatchError) Error() string {
	return fmt.Sprintf("external ID matches %d records", len(e.IDs))
}

// IsExternalKey reports whether field may key an upsert on o: Id, or a field
// marked External ID or unique. SalesCompel has no idLookup flag, so indexed
// standard fields such as Contact.Email are not keys (gap G32-11).
func IsExternalKey(o metadata.Object, field string) bool {
	if strings.EqualFold(field, "Id") {
		return true
	}
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, field) {
			return f.ExternalID || f.Unique
		}
	}
	return false
}

const legacyKeyField = "Compat_Key__c"

func badKeyField(name string) error {
	return problem(404, "NOT_FOUND", "Provided external ID field does not exist or is not accessible: "+name)
}

// UpsertBodyError rejects a body that carries the key field itself. The
// Account Compat_Key__c messages stay as Plan 11 fixed them; other fields
// answer as observed (D32-23).
func UpsertBodyError(field string, data map[string]any) error {
	for name, v := range data {
		if !strings.EqualFold(name, field) || v == nil {
			continue
		}
		switch v.(type) {
		case map[string]any, []any:
			return invalid("JSON_PARSER_ERROR", "External ID requires a scalar value or null")
		}
		if strings.EqualFold(field, legacyKeyField) {
			return invalid("INVALID_FIELD", "External ID value must be supplied in the upsert URL")
		}
		return invalid("INVALID_FIELD", "The "+field+" field should not be specified in the sobject data.")
	}
	return nil
}

// keyLockName is the text the key lock hashes, so keys that match each other
// share a lock. A number key locks on its coerced decimal ("10" and "10.0"
// match the same row); any other key on the value folded as Account
// external IDs always were.
func keyLockName(tenant, object string, key Field, value string) (string, bool) {
	c, err := canonicalExternalID(value)
	switch key.Kind() {
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent:
		if v, _, cerr := coerce(key, value); cerr == nil {
			c, err = "", nil
			if d, ok := v.(string); ok {
				c = d
			}
		}
	}
	if err != nil || c == "" {
		return "", false
	}
	return tenant + "\x1f" + object + "\x1f" + key.Name + "\x1f" + c, true
}

// LockExternalKeys takes the per-key upsert locks for every valid value in
// sorted order, so concurrent batches that share keys cannot deadlock.
// UpsertBy takes the same locks again later in the transaction, which
// PostgreSQL allows. Invalid values, an object the caller can't write and a
// field that is no key for them are skipped: those upserts fail on their own,
// and must not hold up anyone else's (F48-14). spec: col-01
func (t *Tx) LockExternalKeys(ctx context.Context, object, fieldName string, values []string) error {
	o, err := writeAccess(t.principal, object, "upsert", nil)
	if err != nil {
		return nil
	}
	key := Field{Name: "Id"}
	if !strings.EqualFold(fieldName, "Id") {
		f, ferr := field(t.principal, o.Name, fieldName)
		if ferr != nil || !IsExternalKey(o, f.Name) {
			return nil
		}
		key = f
	}
	var names []string
	seen := map[string]bool{}
	for _, v := range values {
		if n, ok := keyLockName(t.principal.Tenant, o.Name, key, v); ok && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if _, err := t.db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", n); err != nil {
			return dbError(err)
		}
	}
	return nil
}

// UpsertBy creates or updates the record of object whose field equals value:
// no match creates, one readable match updates, several readable matches
// fail with MultipleMatchError, and matches the caller can't read alone are
// DUPLICATE_VALUE. Matches the caller can't read never change the answer
// once a readable one exists.
// field is Id or an External ID or unique field. check runs on an existing
// row after it is locked, before any write; a new row is created without it.
func (t *Tx) UpsertBy(ctx context.Context, object, fieldName, value string, data map[string]any, check Precondition) (string, bool, error) {
	p := t.principal
	o, err := writeAccess(p, object, "upsert", data)
	if err != nil {
		return "", false, err
	}
	byID := strings.EqualFold(fieldName, "Id")
	var key Field
	if byID {
		fieldName = "Id"
	} else {
		var ferr error
		if key, ferr = field(p, o.Name, fieldName); ferr != nil || !IsExternalKey(o, key.Name) {
			return "", false, badKeyField(fieldName)
		}
		fieldName = key.Name
	}
	if data, err = canonicalFields(p, o.Name, data); err != nil {
		return "", false, err
	}
	if err = UpsertBodyError(fieldName, data); err != nil {
		return "", false, err
	}
	copyData := maps.Clone(data)
	if copyData == nil {
		copyData = map[string]any{}
	}
	var canonical string
	switch {
	case byID && strings.TrimSpace(value) == "":
		// A blank Id creates (D32-22).
	case byID:
		if value, err = normalizeID(p, o.Name, strings.TrimSpace(value)); err != nil {
			return "", false, &APIError{Status: 400, Code: "MALFORMED_ID", Message: "Id in upsert is not valid", Fields: []string{}}
		}
	default:
		copyData[fieldName] = value
		if canonical, err = canonicalExternalID(value); err != nil || canonical == "" {
			return "", false, fieldProblem("INVALID_FIELD", "External ID must not be blank", fieldName)
		}
	}
	if err = Validate(p, o.Name, copyData, false); err != nil {
		return "", false, err
	}
	tx, err := t.db.Begin(ctx)
	if err != nil {
		return "", false, dbError(err)
	}
	defer tx.Rollback(ctx)
	if lock, ok := keyLockName(p.Tenant, o.Name, key, value); ok && !byID {
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", lock); err != nil {
			return "", false, dbError(err)
		}
	}
	recheck, err := lockUpsertParent(ctx, tx, p, o, byID, key, value, canonical, copyData)
	if err != nil {
		return "", false, dbErrorPreserve(err)
	}
	rollupCheck, err := lockUpsertRollup(ctx, tx, p, o, byID, key, value, canonical, copyData)
	if err != nil {
		return "", false, dbErrorPreserve(err)
	}
	readable, matches, err := matchKey(ctx, tx, p, o, byID, key, value, canonical)
	if err != nil {
		return "", false, dbErrorPreserve(err)
	}
	if err = recheck(readable); err != nil {
		return "", false, err
	}
	if err = rollupCheck(readable); err != nil {
		return "", false, err
	}
	var id string
	created := false
	switch {
	case len(readable) == 0 && byID && value != "":
		return "", false, errNoResource // also for a record the caller can't read
	case matches == 0:
		created = true
		id, err = create(ctx, tx, p, o.Name, copyData)
	case len(readable) == 0:
		// Matches the caller can't read are duplicates, never updates (D34-29).
		return "", false, fieldProblem("DUPLICATE_VALUE", "External ID already exists", fieldName)
	case len(readable) > 1:
		// Only readable matches decide ambiguity, so a hidden match beside
		// them changes neither this answer nor the update below (G48-07).
		sort.Strings(readable) // byte order; the database's ORDER BY follows its collation
		return "", false, &MultipleMatchError{IDs: readable}
	default:
		id = readable[0]
		delete(copyData, fieldName)
		pc := &pendingCheck{object: o.Name, id: id, check: check}
		err = update(context.WithValue(ctx, preconditionKey{}, pc), tx, p, o.Name, id, copyData)
		if pc.refused != nil {
			return "", false, pc.refused // the precondition's own answer
		}
	}
	if err != nil {
		var api *APIError
		if !created && errors.As(err, &api) && api.Code == contract.ValidationException {
			return id, false, err
		}
		return "", false, dbErrorPreserve(err)
	}
	return id, created, dbError(tx.Commit(ctx))
}

// matchKey finds the live rows the key matches: the IDs of those the caller
// can read, locked, and the number of all. A row the caller can't read is
// neither locked nor waited for (F48-14). Access is checked again once the
// locks are held, since it may have ended while the statement waited. The
// count comes last, from a newer snapshot: the locked rows can't leave it, and
// a row that arrives in between counts as a match the caller can't read, never
// as room to create.
// Text keys compare case-insensitively, as Salesforce's external IDs do.
func matchKey(ctx context.Context, db database, p Principal, o Object, byID bool, key Field, value, canonical string) (readable []string, matches int, err error) {
	if byID && value == "" {
		return nil, 0, nil
	}
	from, access, args, err := keyRows(p, o, byID, key, value, canonical)
	if err != nil {
		return nil, 0, err
	}
	rows, err := db.Query(ctx, "SELECT r.id"+from+access+" ORDER BY r.id FOR UPDATE OF r", args...)
	if err != nil {
		return nil, 0, err
	}
	locked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, 0, err
	}
	for _, id := range locked {
		read, _, aerr := recordAccess(ctx, db, p, o, id, soql.LevelRead)
		if aerr != nil {
			return nil, 0, aerr
		}
		if read {
			readable = append(readable, id)
		}
	}
	err = db.QueryRow(ctx, "SELECT count(*)"+from, args[:2]...).Scan(&matches)
	return readable, matches, err
}

// keyRows is the FROM and WHERE of the live rows r the key matches, which
// uses the first two args, and the condition that the caller can read them.
func keyRows(p Principal, o Object, byID bool, key Field, value, canonical string) (from, access string, args []any, err error) {
	var where string
	var arg any
	switch {
	case byID:
		where, arg = "r.id=$2", value
	case o.Name == "Account" && key.Name == legacyKeyField:
		where, arg = "r.compat_key_canonical=$2", canonical
	default:
		v, cast, cerr := coerce(key, value)
		if cerr != nil {
			return "", "", nil, cerr
		}
		col := "r." + pgx.Identifier{key.Column}.Sanitize()
		if s, ok := v.(string); ok && cast == "" {
			where, arg = "lower("+col+")=lower($2)", s
		} else {
			where, arg = col+"=$2"+cast, v
		}
	}
	from = " FROM " + o.TableSQL() + " r WHERE r.tenant_id=$1 AND " + where
	args = []any{p.Tenant, arg}
	if c := soql.SharingClause(&p, "r", o, soql.LevelRead, func(v any) int { args = append(args, v); return len(args) }); c != "" {
		access = " AND COALESCE(" + c + ",FALSE)"
	}
	return from, access, args, nil
}
