// Package searchindex is the metadata-independent index core shared by catalog
// administration and the public search package, avoiding an import cycle.
package searchindex

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type FieldClass string

const (
	ClassName  FieldClass = "name"
	ClassEmail FieldClass = "email"
	ClassPhone FieldClass = "phone"
	ClassOther FieldClass = "other"
)

type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Field and Object contain only the physical identifiers and searchable fields.
// TableSQL must be a quoted identifier produced by the catalog.
type Field struct {
	ID, Column string
	Class      FieldClass
}
type Object struct {
	ID, TableSQL string
	Fields       []Field
}

// Document implements the F8/F9 token additions. Keeping the original text also
// preserves the simple text-search parser's handling of punctuation and phrases.
func Document(class FieldClass, value string) string {
	value = strings.ToLower(value)
	if value == "" {
		return ""
	}
	parts := []string{value}
	switch class {
	case ClassEmail:
		if local, domain, ok := strings.Cut(value, "@"); ok {
			parts = append(parts, local, domain)
		}
		parts = append(parts, strings.FieldsFunc(value, func(r rune) bool { return r == '@' || r == '.' })...)
	case ClassPhone:
		groups := strings.FieldsFunc(value, func(r rune) bool { return r < '0' || r > '9' })
		parts = append(parts, groups...)
		for i := range groups {
			parts = append(parts, strings.Join(groups[i:], ""))
		}
	}
	return strings.Join(parts, " ")
}

func Remove(ctx context.Context, db DB, tenant string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, e := db.Exec(ctx, "DELETE FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=ANY($2)", tenant, ids)
	return e
}
func DropField(ctx context.Context, db DB, tenant, objectID, fieldID string) error {
	_, e := db.Exec(ctx, "DELETE FROM sc_search.field_terms WHERE tenant_id=$1 AND object_id=$2 AND field_id=$3", tenant, objectID, fieldID)
	return e
}
func put(ctx context.Context, db DB, tenant string, o Object, id string, f Field, value string) error {
	if value == "" {
		return nil
	}
	_, e := db.Exec(ctx, `INSERT INTO sc_search.field_terms(tenant_id,object_id,record_id,field_id,field_class,terms) VALUES($1,$2,$3,$4,$5,to_tsvector('simple',$6))`, tenant, o.ID, id, f.ID, string(f.Class), Document(f.Class, value))
	return e
}

// Person Contacts are searchable only through their Account. The physical
// flag exists even when the tenant has not enabled person accounts.
func (o Object) searchableRowSQL() string {
	if o.TableSQL == (pgx.Identifier{"public", "contacts"}).Sanitize() {
		return "NOT is_person_account"
	}
	return "TRUE"
}

func SyncRecord(ctx context.Context, db DB, tenant string, o Object, id string) error {
	cols := make([]string, len(o.Fields))
	dest := make([]any, len(o.Fields))
	values := make([]string, len(o.Fields))
	for i, f := range o.Fields {
		cols[i] = "coalesce(" + pgx.Identifier{f.Column}.Sanitize() + "::text,'')"
		dest[i] = &values[i]
	}
	searchable := true
	if len(cols) > 0 {
		cols = append(cols, o.searchableRowSQL())
		dest = append(dest, &searchable)
		if e := db.QueryRow(ctx, "SELECT "+strings.Join(cols, ",")+" FROM "+o.TableSQL+" WHERE tenant_id=$1 AND id=$2", tenant, id).Scan(dest...); e != nil {
			return e
		}
	}
	if e := Remove(ctx, db, tenant, []string{id}); e != nil {
		return e
	}
	if !searchable {
		return nil
	}
	for i, f := range o.Fields {
		if e := put(ctx, db, tenant, o, id, f, values[i]); e != nil {
			return e
		}
	}
	return nil
}

// IndexField replaces a field's index in bounded batches, on the caller's
// transaction. No cursor stays open while writes use the same connection.
func IndexField(ctx context.Context, db DB, tenant string, o Object, f Field) error {
	if e := DropField(ctx, db, tenant, o.ID, f.ID); e != nil {
		return e
	}
	if f.Class == "" {
		return nil
	}
	after := ""
	for {
		rows, e := db.Query(ctx, "SELECT id,coalesce("+pgx.Identifier{f.Column}.Sanitize()+"::text,'') FROM "+o.TableSQL+" WHERE tenant_id=$1 AND id>$2 AND "+o.searchableRowSQL()+" ORDER BY id LIMIT 1000", tenant, after)
		if e != nil {
			return e
		}
		type value struct{ id, text string }
		batch, e := pgx.CollectRows(rows, func(r pgx.CollectableRow) (value, error) { var v value; e := r.Scan(&v.id, &v.text); return v, e })
		if e != nil {
			return e
		}
		for _, v := range batch {
			if e := put(ctx, db, tenant, o, v.id, f, v.text); e != nil {
				return e
			}
		}
		if len(batch) < 1000 {
			return nil
		}
		after = batch[len(batch)-1].id
	}
}
