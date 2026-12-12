package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/metadata"
	"salescompel/internal/search"
)

func searchCount(t *testing.T, db search.DB, tenant, id string) int {
	t.Helper()
	var n int
	if e := db.QueryRow(context.Background(), "SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=$2", tenant, id).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func searchMatch(t *testing.T, s *Store, p Principal, id, field, term string) bool {
	t.Helper()
	var yes bool
	e := s.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT FROM sc_search.field_terms t JOIN sc_catalog.fields f ON f.tenant_id=t.tenant_id AND f.id=t.field_id WHERE t.tenant_id=$1 AND t.record_id=$2 AND f.api_name=$3 AND terms @@ plainto_tsquery('simple',$4))`, p.Tenant, id, field, term).Scan(&yes)
	if e != nil {
		t.Fatal(e)
	}
	return yes
}
func TestSearchIndexFollowsTransactions(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	var rolled string
	sentinel := errors.New("rollback")
	e := s.within(ctx, p, func(st *Store, p Principal) error {
		var e error
		rolled, e = st.Create(ctx, p, "Account", map[string]any{"Name": "Rolledmarker"})
		if e != nil {
			return e
		}
		if searchCount(t, st.tx, p.Tenant, rolled) == 0 {
			t.Fatal("create not indexed inside transaction")
		}
		return sentinel
	})
	if !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
	if searchCount(t, s.pool, p.Tenant, rolled) != 0 {
		t.Fatal("rollback left index")
	}
	id, e := s.Create(ctx, p, "Account", map[string]any{"Name": "Oldmarker"})
	if e != nil {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, id, "Name", "Oldmarker") {
		t.Fatal("missing create")
	}
	if e = s.Update(ctx, p, "Account", id, map[string]any{"Name": "Newmarker"}); e != nil {
		t.Fatal(e)
	}
	if searchMatch(t, s, p, id, "Name", "Oldmarker") || !searchMatch(t, s, p, id, "Name", "Newmarker") {
		t.Fatal("stale update")
	}
	cid, e := s.Create(ctx, p, "Contact", map[string]any{"FirstName": "Jane", "LastName": "Oldmarker"})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Update(ctx, p, "Contact", cid, map[string]any{"LastName": "Newmarker"}); e != nil {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, cid, "Name", "Jane Newmarker") || searchMatch(t, s, p, cid, "Name", "Oldmarker") {
		t.Fatal("generated name stale")
	}
	out, e := s.Composite(ctx, p, partial(collCreate("atomic", true, "Failedsubmarker", ""), sub31("POST", "sobjects/Account", "ok", map[string]any{"Name": "Keptmarker"})))
	if e != nil || out.CompositeResponse[0].HTTPStatusCode != 200 || out.CompositeResponse[1].HTTPStatusCode != 201 {
		t.Fatal(out, e)
	}
	var n int
	if e = s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND terms @@ to_tsquery('simple','failedsubmarker')", p.Tenant).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
func TestSearchIndexDelete(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	o, e := metadata.CreateObject(ctx, s.pool, p.Tenant, metadata.ObjectInput{Name: "Child__c", Label: "Child", PluralLabel: "Children"})
	if e != nil {
		t.Fatal(e)
	}
	defer s.pool.Exec(ctx, "DROP TABLE IF EXISTS "+o.TableSQL())
	_, e = metadata.CreateField(ctx, s.pool, p.Tenant, metadata.FieldInput{Object: o.Name, Name: "Parent__c", Label: "Parent", Type: "MasterDetail", ReferenceTo: "Account"})
	if e != nil {
		t.Fatal(e)
	}
	id, e := s.Create(ctx, p, "Account", map[string]any{"Name": "Master"})
	if e != nil {
		t.Fatal(e)
	}
	child, e := s.Create(ctx, p, o.Name, map[string]any{"Name": "Child", "Parent__c": id})
	if e != nil {
		t.Fatal(e)
	}
	if searchCount(t, s.pool, p.Tenant, child) == 0 {
		t.Fatal("child missing index")
	}
	// Locking the traversed master prevents a child arriving between collection
	// and DELETE and leaving an orphaned index row.
	if e = s.within(ctx, p, func(st *Store, p Principal) error {
		snap, err := metadata.Load(ctx, st.tx, p.Tenant)
		if err != nil {
			return err
		}
		account, _ := snap.Object("Account")
		if _, err = search.Descendants(ctx, st.tx, p.Tenant, snap, account, id); err != nil {
			return err
		}
		concurrent, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer concurrent.Rollback(ctx)
		if _, err = concurrent.Exec(ctx, "SET LOCAL lock_timeout='100ms'"); err != nil {
			return err
		}
		// A row lock conflicts with PostgreSQL's FK key-share lock on this master.
		_, err = concurrent.Exec(ctx, "SELECT id FROM accounts WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", p.Tenant, id)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "55P03" {
			t.Fatalf("master was not locked during cascade collection: %v", err)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e = s.Delete(ctx, p, "Account", id); e != nil {
		t.Fatal(e)
	}
	for _, rid := range []string{id, child} {
		if searchCount(t, s.pool, p.Tenant, rid) != 0 {
			t.Fatal("delete left index", rid)
		}
	}
}
func TestSearchIndexCatalogChanges(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	o, e := metadata.CreateObject(ctx, s.pool, p.Tenant, metadata.ObjectInput{Name: "Indexed__c", Label: "Indexed", PluralLabel: "Indexed"})
	if e != nil {
		t.Fatal(e)
	}
	defer s.pool.Exec(ctx, "DROP TABLE IF EXISTS "+o.TableSQL())
	id, e := s.Create(ctx, p, o.Name, map[string]any{"Name": "Existing"})
	if e != nil {
		t.Fatal(e)
	}
	f, e := metadata.CreateField(ctx, s.pool, p.Tenant, metadata.FieldInput{Object: o.Name, Name: "Text__c", Label: "Text", Type: "Text", Length: 80})
	if e != nil {
		t.Fatal(e)
	}
	// Text fields start NULL: populate old values directly and exercise IndexField.
	if _, e = s.pool.Exec(ctx, "UPDATE "+o.TableSQL()+" SET "+pgx.Identifier{f.Column}.Sanitize()+"='Defaultmarker' WHERE tenant_id=$1", p.Tenant); e != nil {
		t.Fatal(e)
	}
	if e = s.within(ctx, p, func(st *Store, p Principal) error { return search.IndexField(ctx, st.tx, p.Tenant, o, f) }); e != nil {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, id, f.Name, "Defaultmarker") {
		t.Fatal("existing field values not indexed")
	}
	af, e := metadata.CreateField(ctx, s.pool, p.Tenant, metadata.FieldInput{Object: o.Name, Name: "Serial__c", Label: "Serial", Type: "AutoNumber", DisplayFormat: "Serial-{000}", StartingNumber: 1})
	if e != nil {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, id, af.Name, "Serial") {
		t.Fatal("new field's populated values not indexed")
	}
	if e = metadata.DeleteField(ctx, s.pool, p.Tenant, o.Name, f.Name); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND field_id=$2", p.Tenant, f.ID).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if _, e = s.pool.Exec(ctx, `INSERT INTO sc_ui.list_views(tenant_id,id,object_id,developer_name,label,visibility,filter_scope,filters,columns,sort_field,sort_direction) VALUES($1,'00B000000000000AAA',$2,'All','All','Everyone','Everything','[]','["Name"]','Name','ASC');`, p.Tenant, o.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.pool.Exec(ctx, "INSERT INTO sc_ui.recent_views VALUES($1,'alice',$2,$3,now()) ON CONFLICT DO NOTHING", p.Tenant, o.ID, id); e != nil {
		t.Fatal(e)
	}
	if e = metadata.DeleteObject(ctx, s.pool, p.Tenant, o.Name); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"sc_search.field_terms", "sc_ui.list_views", "sc_ui.recent_views"} {
		if e = s.pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE tenant_id=$1 AND object_id=$2", p.Tenant, o.ID).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
}
func TestSearchBackfill(t *testing.T) {
	s := testStore(t)
	p, other := principals(t, s)
	ctx := context.Background()
	for i, principal := range []Principal{p, other} {
		// Model an upgraded tenant, unlike a newly provisioned catalog.
		if _, e := s.pool.Exec(ctx, "DELETE FROM sc_search.backfill WHERE tenant_id=$1", principal.Tenant); e != nil {
			t.Fatal(e)
		}
		// More than one batch, with no preexisting index rows. The seeded standard
		// price book (Plan 39) is indexed with the catalog, so its row goes first.
		if _, e := s.pool.Exec(ctx, "DELETE FROM sc_search.field_terms WHERE tenant_id=$1", principal.Tenant); e != nil {
			t.Fatal(e)
		}
		_, e := s.pool.Exec(ctx, `INSERT INTO accounts(tenant_id,id,name) SELECT $1,'001'||lpad(n::text,12,'0')||'AAA',$2 FROM generate_series(1,1001) n`, principal.Tenant, fmt.Sprintf("Backfill%d", i))
		if e != nil {
			t.Fatal(e)
		}
	}
	runtime, e := OpenRuntime(ctx, StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	var log bytes.Buffer
	if e = runtime.BackfillSearch(ctx, &log); e != nil {
		t.Fatal(e)
	}
	for _, principal := range []Principal{p, other} {
		var count int
		if e = s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND field_class='name'", principal.Tenant).Scan(&count); e != nil || count != 1002 {
			t.Fatal(count, e)
		}
		if e = s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_search.backfill WHERE tenant_id=$1", principal.Tenant).Scan(&count); e != nil || count != 1 {
			t.Fatal(count, e)
		}
		if !strings.Contains(log.String(), principal.Tenant) {
			t.Fatal("missing progress", log.String())
		}
	}
	// Completion must prevent even a missing term from being repaired again.
	if _, e = s.pool.Exec(ctx, "DELETE FROM sc_search.field_terms WHERE tenant_id=$1", p.Tenant); e != nil {
		t.Fatal(e)
	}
	log.Reset()
	if e = runtime.BackfillSearch(ctx, &log); e != nil {
		t.Fatal(e)
	}
	if searchCount(t, s.pool, p.Tenant, "001000000000001AAA") != 0 || log.Len() != 0 {
		t.Fatal("second backfill did work", log.String())
	}
	// No tenant context may expose record data or index rows on the runtime pool.
	var n int
	if e = runtime.pool.QueryRow(ctx, "SELECT count(*) FROM sc_search.field_terms").Scan(&n); e != nil || n != 0 {
		t.Fatal("RLS", n, e)
	}
}
