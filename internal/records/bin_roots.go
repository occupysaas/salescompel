package records

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// BinRoot is one entry of the Recycle Bin: a deleted record (not the rows
// deleted with it), its object and name, when and by whom it was deleted.
type BinRoot struct {
	ID, Object, Name string
	DeletedDate      time.Time
	DeletedByID      string
}

const (
	binRootsDefault = 50
	binRootsMax     = 200
)

// BinRoots lists the bin roots the caller may restore (the Undelete access
// rule), newest first, within the retention. after is the cursor a previous
// page returned; the returned cursor is empty on the last page. limit is 50
// when not positive and at most 200.
func (t *Tx) BinRoots(ctx context.Context, limit int, after string) ([]BinRoot, string, error) {
	p := t.principal
	if limit <= 0 {
		limit = binRootsDefault
	}
	limit = min(limit, binRootsMax)
	args := []any{p.Tenant}
	add := func(v any) int { args = append(args, v); return len(args) }
	keyset := ""
	if after != "" {
		at, id, ok := strings.Cut(after, "/")
		when, err := time.Parse(time.RFC3339Nano, at)
		if !ok || err != nil {
			return nil, "", invalid("INVALID_QUERY_LOCATOR", "invalid recycle bin cursor")
		}
		keyset = " AND (r.deleted_date,r.id)<($" + strconv.Itoa(add(when)) + "::timestamptz,$" + strconv.Itoa(add(id)) + "::varchar)"
	}
	var objects []Object
	var parts []string
	for _, o := range p.Catalog.Objects {
		if !metadata.Recyclable(o) || metadata.IsSetupObject(o.Name) || !Readable(p, o.Name) || !p.Perms.Object(o.Name).Delete {
			continue
		}
		name := "NULL::text"
		for _, f := range o.Fields {
			if f.NameField {
				name = "r." + pgx.Identifier{f.Column}.Sanitize() + "::text"
				break
			}
		}
		read, restore := binAccessSQL(p, o, add)
		parts = append(parts, "SELECT "+strconv.Itoa(len(objects))+" AS o,r.id,"+name+" AS name,r.deleted_date,r.deleted_by_id FROM "+metadata.BinTableSQL(o)+
			" r WHERE r.tenant_id=$1 AND r.id=r.delete_root AND r.deleted_date>=now()-interval '"+binRetention+"'"+keyset+" AND "+read+" AND "+restore)
		objects = append(objects, o)
	}
	if len(parts) == 0 {
		return []BinRoot{}, "", nil
	}
	rows, err := t.db.Query(ctx, "SELECT o,id,name,deleted_date,deleted_by_id FROM ("+strings.Join(parts, " UNION ALL ")+
		") b ORDER BY deleted_date DESC,id DESC LIMIT $"+strconv.Itoa(add(limit+1)), args...)
	if err != nil {
		return nil, "", dbError(err)
	}
	out := []BinRoot{}
	var i int
	var r BinRoot
	var name *string
	_, err = pgx.ForEachRow(rows, []any{&i, &r.ID, &name, &r.DeletedDate, &r.DeletedByID}, func() error {
		r.Object, r.Name = objects[i].Name, ""
		if name != nil {
			r.Name = *name
		}
		out = append(out, r)
		return nil
	})
	if err != nil {
		return nil, "", dbError(err)
	}
	if len(out) <= limit {
		return out, "", nil
	}
	out = out[:limit]
	last := out[limit-1]
	return out, last.DeletedDate.UTC().Format(time.RFC3339Nano) + "/" + last.ID, nil
}
