package records

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
)

// binDB is a committed test tenant for the recycle-bin tests: each write runs
// in its own transaction, as a request would.
type binDB struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	p    Principal
}

func newBinDB(t *testing.T) *binDB {
	t.Helper()
	if testing.Short() {
		t.Skip("database test")
	}
	ctx, pool, p := auditTenant(t)
	return &binDB{t, ctx, pool, p}
}

func (b *binDB) do(fn func(db database)) { b.t.Helper(); inTx(b.t, b.ctx, b.pool, b.p, fn) }

func (b *binDB) create(object string, data map[string]any) string {
	b.t.Helper()
	var id string
	b.do(func(db database) {
		var err error
		if id, err = create(b.ctx, db, b.p, object, data); err != nil {
			b.t.Fatal(object, err)
		}
	})
	return id
}

func (b *binDB) update(object, id string, data map[string]any) {
	b.t.Helper()
	b.do(func(db database) {
		if err := update(b.ctx, db, b.p, object, id, data); err != nil {
			b.t.Fatal(object, err)
		}
	})
}

// attempt runs fn in a transaction that commits only when fn succeeds; a
// failed write rolls back as a request's savepoint does.
func (b *binDB) attempt(fn func(db database) error) error {
	b.t.Helper()
	tx, err := b.pool.Begin(b.ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	defer tx.Rollback(b.ctx)
	if _, err = tx.Exec(b.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", b.p.Tenant); err != nil {
		b.t.Fatal(err)
	}
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(b.ctx); err != nil {
		b.t.Fatal(err)
	}
	return nil
}

func (b *binDB) remove(object, id string) error {
	b.t.Helper()
	return b.attempt(func(db database) error { return deleteRecord(b.ctx, db, b.p, object, id) })
}

func (b *binDB) mustRemove(object, id string) {
	b.t.Helper()
	if err := b.remove(object, id); err != nil {
		b.t.Fatal("delete", object, err)
	}
}

func (b *binDB) object(name string) metadata.Object {
	b.t.Helper()
	o, err := b.p.Catalog.Object(name)
	if err != nil {
		b.t.Fatal(name, err)
	}
	return o
}

// customObjects creates custom objects and fields, then reloads the catalog.
func (b *binDB) customObjects(objects []string, fields []metadata.FieldInput) {
	b.t.Helper()
	for _, name := range objects {
		label := name[:len(name)-3]
		if _, err := metadata.CreateObject(b.ctx, b.pool, b.p.Tenant, metadata.ObjectInput{Name: name, Label: label, PluralLabel: label + "s"}); err != nil {
			b.t.Fatal(name, err)
		}
	}
	for _, in := range fields {
		if _, err := metadata.CreateField(b.ctx, b.pool, b.p.Tenant, in); err != nil {
			b.t.Fatal(in.Name, err)
		}
	}
	b.do(func(db database) {
		catalog, err := metadata.Load(b.ctx, db.(pgx.Tx), b.p.Tenant)
		if err != nil {
			b.t.Fatal(err)
		}
		b.p.Catalog = &catalog
	})
}

// count runs a count query through the owner pool, with the tenant as $1.
func (b *binDB) count(sql string, args ...any) int {
	b.t.Helper()
	var n int
	if err := b.pool.QueryRow(b.ctx, sql, append([]any{b.p.Tenant}, args...)...).Scan(&n); err != nil {
		b.t.Fatal(sql, err)
	}
	return n
}

func (b *binDB) text(sql string, args ...any) string {
	b.t.Helper()
	var s string
	if err := b.pool.QueryRow(b.ctx, sql, append([]any{b.p.Tenant}, args...)...).Scan(&s); err != nil {
		b.t.Fatal(sql, err)
	}
	return s
}

func (b *binDB) live(object, id string) bool {
	b.t.Helper()
	return b.count("SELECT count(*) FROM "+b.object(object).TableSQL()+" WHERE tenant_id=$1 AND id=$2", id) == 1
}

type binEntry struct {
	found                         bool
	root, deletedBy, modifiedBy   string
	links                         []Link
	rawLinks                      *string
	deleted                       bool
	deletedAt, modified, modstamp time.Time
}

func (b *binDB) binRow(object, id string) binEntry {
	b.t.Helper()
	var e binEntry
	var modifiedBy *string
	err := b.pool.QueryRow(b.ctx, "SELECT delete_root,deleted_by_id,last_modified_by_id,restore_links::text,is_deleted,deleted_date,last_modified_date,system_modstamp FROM "+
		metadata.BinTableSQL(b.object(object))+" WHERE tenant_id=$1 AND id=$2", b.p.Tenant, id).
		Scan(&e.root, &e.deletedBy, &modifiedBy, &e.rawLinks, &e.deleted, &e.deletedAt, &e.modified, &e.modstamp)
	if err != nil {
		return binEntry{}
	}
	e.found = true
	if modifiedBy != nil {
		e.modifiedBy = *modifiedBy
	}
	if e.rawLinks != nil {
		if err = json.Unmarshal([]byte(*e.rawLinks), &e.links); err != nil {
			b.t.Fatal(err)
		}
	}
	return e
}

// binCount counts the bin rows of a root across the given objects.
func (b *binDB) binCount(root string, objects ...string) int {
	b.t.Helper()
	n := 0
	for _, o := range objects {
		n += b.count("SELECT count(*) FROM "+metadata.BinTableSQL(b.object(o))+" WHERE tenant_id=$1 AND (delete_root=$2 OR id=$2)", root)
	}
	return n
}

// age moves a root's bin rows back by days.
func (b *binDB) age(root string, days int, objects ...string) {
	b.t.Helper()
	for _, o := range objects {
		if _, err := b.pool.Exec(b.ctx, "UPDATE "+metadata.BinTableSQL(b.object(o))+" SET deleted_date=now()-make_interval(days=>$3) WHERE tenant_id=$1 AND delete_root=$2", b.p.Tenant, root, days); err != nil {
			b.t.Fatal(err)
		}
	}
}

func (b *binDB) standardBook() string {
	b.t.Helper()
	return b.text("SELECT id FROM public.pricebooks WHERE tenant_id=$1 AND is_standard")
}

func numbers(pairs ...string) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = json.Number(pairs[i+1])
	}
	return out
}

func with(data map[string]any, pairs ...any) map[string]any {
	for i := 0; i < len(pairs); i += 2 {
		data[pairs[i].(string)] = pairs[i+1]
	}
	return data
}
