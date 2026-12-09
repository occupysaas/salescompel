package migration

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

const productObjectNames = "('Product2','Pricebook2','PricebookEntry','OpportunityLineItem')"

// productUpgrade upgrades two tenants that existed before migration 16.
func productUpgrade(t *testing.T, before func(*pgxpool.Pool)) *pgxpool.Pool {
	t.Helper()
	p := testPool(t)
	ctx := context.Background()
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('prod-old'),('prod-other')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:15]); e != nil {
		t.Fatal(e)
	}
	if before != nil {
		before(p)
	}
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	return p
}

func productExec(t *testing.T, p *pgxpool.Pool, statements ...string) {
	t.Helper()
	for _, sql := range statements {
		if _, e := p.Exec(context.Background(), sql); e != nil {
			t.Fatalf("%s: %v", sql, e)
		}
	}
}

func TestMigrationProductsUpgrade(t *testing.T) {
	p := productUpgrade(t, nil)
	ctx := context.Background()
	productExec(t, p, "INSERT INTO tenants VALUES('prod-new')")
	if e := inTenant(p, "prod-new", func(tx pgx.Tx) error {
		if _, e := metadata.SeedTenant(ctx, tx, "prod-new"); e != nil {
			return e
		}
		return layout.SeedDefaults(ctx, tx, "prod-new")
	}); e != nil {
		t.Fatal(e)
	}
	// Compare logical rows; record and catalog IDs and audit stamps are
	// tenant-specific.
	for _, query := range []string{
		"SELECT jsonb_agg(to_jsonb(o)-'id'-'tenant_id' ORDER BY api_name) FROM sc_catalog.objects o WHERE tenant_id=$1 AND (api_name IN " + productObjectNames + " OR api_name='Opportunity')",
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,f.api_name,f.physical_column,f.definition,f.ordinal) ORDER BY o.api_name,f.ordinal,f.api_name) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND (o.api_name IN " + productObjectNames + " OR o.api_name='Opportunity')",
		"SELECT jsonb_agg(to_jsonb(b)-'id'-'tenant_id'-'created_date'-'created_by_id'-'last_modified_date'-'last_modified_by_id'-'system_modstamp') FROM public.pricebooks b WHERE tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,b.name,f.api_name,t.field_class,t.terms::text)) FROM sc_search.field_terms t JOIN sc_catalog.objects o ON o.tenant_id=t.tenant_id AND o.id=t.object_id JOIN sc_catalog.fields f ON f.tenant_id=t.tenant_id AND f.id=t.field_id JOIN public.pricebooks b ON b.tenant_id=t.tenant_id AND b.id=t.record_id WHERE t.tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,l.name,l.body) ORDER BY o.api_name,l.name) FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.id=l.object_id WHERE l.tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,p.sobject_type,p.permissions_read,p.permissions_create,p.permissions_edit,p.permissions_delete,p.permissions_view_all_records,p.permissions_modify_all_records) ORDER BY pr.name,p.sobject_type) FROM sc_setup.object_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1 AND (p.sobject_type IN " + productObjectNames + " OR p.sobject_type='Opportunity')",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,p.field,p.permissions_read,p.permissions_edit) ORDER BY pr.name,p.field) FROM sc_setup.field_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1 AND (p.sobject_type IN " + productObjectNames + " OR p.sobject_type='Opportunity')",
	} {
		var a, b []byte
		if e := p.QueryRow(ctx, query, "prod-old").Scan(&a); e != nil {
			t.Fatal(e)
		}
		if e := p.QueryRow(ctx, query, "prod-new").Scan(&b); e != nil {
			t.Fatal(e)
		}
		if len(a) == 0 || string(a) != string(b) {
			t.Errorf("%s\n%s != %s", query, a, b)
		}
	}
	// Both tenants use the stored layouts: a default layout is found by its name.
	for _, tenant := range []string{"prod-old", "prod-new"} {
		if e := inTenant(p, tenant, func(tx pgx.Tx) error {
			s, e := metadata.Load(ctx, tx, tenant)
			if e != nil {
				return e
			}
			for _, object := range []string{"Opportunity", "Product2", "Pricebook2"} {
				got, e := layout.Resolve(ctx, tx, s, tenant, "", object)
				if e != nil {
					return e
				}
				if got.Generated || !reflect.DeepEqual(got.Body, layout.DefaultBody(object)) {
					t.Errorf("%s %s layout: %#v", tenant, object, got)
				}
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
	// The grants of D39-03, so that both tenants cannot be wrong together.
	for _, tenant := range []string{"prod-old", "prod-new"} {
		var writable string
		var read int
		if e := p.QueryRow(ctx, "SELECT count(*) FILTER(WHERE p.permissions_read),string_agg(pr.name||':'||p.sobject_type,',') FILTER(WHERE p.permissions_create OR p.permissions_edit OR p.permissions_delete) FROM sc_setup.object_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1 AND p.sobject_type IN "+productObjectNames, tenant).Scan(&read, &writable); e != nil || read != 8 || writable != "Standard User:OpportunityLineItem" {
			t.Errorf("%s grants: read %d, write %s (%v)", tenant, read, writable, e)
		}
	}
	// Seeded IDs are well formed for both tenants.
	for table, prefix := range map[string]string{"public.pricebooks": "01s", "sc_setup.object_permissions": "110", "sc_setup.field_permissions": "01k", "sc_setup.layouts": "00h"} {
		rows, e := p.Query(ctx, "SELECT id FROM "+table+" WHERE tenant_id IN ('prod-old','prod-new')")
		if e != nil {
			t.Fatal(e)
		}
		ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
		if e != nil || len(ids) == 0 {
			t.Fatal(table, e)
		}
		for _, id := range ids {
			if _, e = recordid.Normalize(prefix, id); e != nil {
				t.Errorf("%s %s: %v", table, id, e)
			}
		}
	}
}

func TestMigrationProductsKeepsAccess(t *testing.T) {
	ctx := context.Background()
	const body = "SELECT l.body FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.tenant_id=l.tenant_id AND o.id=l.object_id WHERE l.tenant_id='prod-other' AND o.api_name='Opportunity'"
	var before, after []byte
	p := productUpgrade(t, func(p *pgxpool.Pool) {
		productExec(t, p,
			"INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA','prod-old','Custom','Custom')",
			"INSERT INTO sc_setup.object_permissions(id,tenant_id,parent_id,sobject_type,permissions_read,permissions_edit) VALUES('110000000000001AAA','prod-old','0PS000000000001AAA','Opportunity',true,true)",
			// A custom profile with its own set, one statement because each needs the other.
			"WITH p AS (INSERT INTO sc_setup.profiles(id,tenant_id,name,permission_set_id) VALUES('00e000000000001AAA','prod-old','Custom Profile','0PS000000000002AAA')) INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label,is_owned_by_profile,profile_id,permissions_api_enabled) VALUES('0PS000000000002AAA','prod-old','X00e000000000001AAA','Custom Profile',true,'00e000000000001AAA',true)",
			"UPDATE sc_setup.layouts l SET body=jsonb_set(l.body,'{detailSections,0,heading}','\"Custom heading\"') FROM sc_catalog.objects o WHERE o.id=l.object_id AND o.api_name='Opportunity' AND l.tenant_id='prod-other'",
		)
		if e := p.QueryRow(ctx, body).Scan(&before); e != nil {
			t.Fatal(e)
		}
	})
	for set, want := range map[string]int{"0PS000000000001AAA": 1, "0PS000000000002AAA": 0} {
		var objects, fields int
		if e := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_setup.object_permissions WHERE parent_id=$1),(SELECT count(*) FROM sc_setup.field_permissions WHERE parent_id=$1)", set).Scan(&objects, &fields); e != nil || objects != want || fields != 0 {
			t.Errorf("custom set %s: object grants %d, field grants %d (%v)", set, objects, fields, e)
		}
	}
	// The same upgrade did grant the seeded profiles.
	var granted int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM sc_setup.field_permissions WHERE tenant_id='prod-old' AND field='Opportunity.Pricebook2Id'").Scan(&granted); e != nil || granted != 2 {
		t.Errorf("seeded Opportunity.Pricebook2Id grants: %d (%v)", granted, e)
	}
	if e := p.QueryRow(ctx, body).Scan(&after); e != nil || len(before) == 0 || string(before) != string(after) {
		t.Errorf("edited layout changed (%v):\n%s\n%s", e, before, after)
	}
}

func TestMigrationProductsRLS(t *testing.T) {
	p := productUpgrade(t, nil)
	ctx := context.Background()
	tables := []string{"public.products", "public.pricebooks", "public.pricebook_entries", "public.opportunity_line_items"}
	for _, table := range tables {
		var rls, force, read, insert, update, del bool
		e := p.QueryRow(ctx, "SELECT relrowsecurity,relforcerowsecurity,has_table_privilege('salescompel_records',oid,'SELECT'),has_table_privilege('salescompel_records',oid,'INSERT'),has_table_privilege('salescompel_records',oid,'UPDATE'),has_table_privilege('salescompel_records',oid,'DELETE') FROM pg_class WHERE oid=$1::regclass", table).Scan(&rls, &force, &read, &insert, &update, &del)
		if e != nil || !rls || !force || !read || !insert || !update || !del {
			t.Fatal(table, rls, force, read, insert, update, del, e)
		}
	}
	// One row per table and tenant; the price book is the seeded standard one.
	for _, tenant := range []string{"prod-old", "prod-other"} {
		for _, sql := range []string{
			"INSERT INTO products(tenant_id,id,name) VALUES($1,'01t000000000001AAA','Widget')",
			"INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name) SELECT tenant_id,'01u000000000001AAA',id,'01t000000000001AAA','Widget' FROM pricebooks WHERE tenant_id=$1 AND is_standard",
			"INSERT INTO opportunities(tenant_id,id,name,close_date,stage_name) VALUES($1,'006000000000001AAA','Deal','2027-01-01','Qualify')",
			"INSERT INTO opportunity_line_items(tenant_id,id,opportunity_id,pricebook_entry_id,name,quantity) VALUES($1,'00k000000000001AAA','006000000000001AAA','01u000000000001AAA','Deal Widget',1)",
		} {
			if _, e := p.Exec(ctx, sql, tenant); e != nil {
				t.Fatalf("%s: %v", sql, e)
			}
		}
	}
	runtime := recordsPool(t, p)
	for _, table := range tables {
		var n, foreign int
		if e := runtime.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); e != nil || n != 0 {
			t.Errorf("%s rows without a tenant context: %d (%v)", table, n, e)
		}
		if e := inTenant(runtime, "prod-old", func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE tenant_id!='prod-old') FROM "+table).Scan(&n, &foreign)
		}); e != nil || n != 1 || foreign != 0 {
			t.Errorf("%s: %d rows, %d foreign (%v)", table, n, foreign, e)
		}
	}
	for _, sql := range []string{
		"INSERT INTO products(tenant_id,id,name) VALUES('prod-other','01t000000000002AAA','Intruder')",
		"INSERT INTO pricebooks(tenant_id,id,name) VALUES('prod-other','01s000000000002AAA','Intruder')",
		"INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name) VALUES('prod-other','01u000000000002AAA','01s000000000002AAA','01t000000000001AAA','Intruder')",
		"INSERT INTO opportunity_line_items(tenant_id,id,opportunity_id,pricebook_entry_id,name,quantity) VALUES('prod-other','00k000000000002AAA','006000000000001AAA','01u000000000001AAA','Intruder',1)",
	} {
		if e := inTenant(runtime, "prod-old", func(tx pgx.Tx) error { _, e := tx.Exec(ctx, sql); return e }); sqlState(e) != "42501" {
			t.Errorf("cross-tenant insert: %s: %v", sql, e)
		}
	}
}

func TestMigrationProductsConstraints(t *testing.T) {
	p := productUpgrade(t, nil)
	ctx := context.Background()
	// Product 1 and price book 1 are in use; 2 and 3 are not.
	productExec(t, p,
		"INSERT INTO products(tenant_id,id,name) VALUES('prod-old','01t000000000001AAA','Used'),('prod-old','01t000000000002AAA','Unused'),('prod-old','01t000000000003AAA','Listed'),('prod-other','01t000000000009AAA','Foreign')",
		"INSERT INTO pricebooks(tenant_id,id,name) VALUES('prod-old','01s000000000001AAA','Used'),('prod-old','01s000000000002AAA','Unused')",
		"INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name) VALUES('prod-old','01u000000000001AAA','01s000000000001AAA','01t000000000001AAA','Used'),('prod-old','01u000000000002AAA','01s000000000002AAA','01t000000000002AAA','Unused'),('prod-old','01u000000000003AAA','01s000000000002AAA','01t000000000003AAA','Listed')",
		"INSERT INTO opportunities(tenant_id,id,name,close_date,stage_name,pricebook2_id) VALUES('prod-old','006000000000001AAA','Deal','2027-01-01','Qualify','01s000000000001AAA')",
		"INSERT INTO opportunity_line_items(tenant_id,id,opportunity_id,pricebook_entry_id,product2_id,name,quantity) VALUES('prod-old','00k000000000001AAA','006000000000001AAA','01u000000000001AAA','01t000000000001AAA','Deal Used',1)",
	)
	for _, c := range []struct{ name, sql, code, constraint string }{
		{"second standard price book", "INSERT INTO pricebooks(tenant_id,id,name,is_standard) VALUES('prod-old','01s000000000003AAA','Second',true)", "23505", "pricebooks_standard"},
		{"second entry", "INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name) VALUES('prod-old','01u000000000004AAA','01s000000000001AAA','01t000000000001AAA','Used')", "23505", ""},
		{"used entry", "DELETE FROM pricebook_entries WHERE tenant_id='prod-old' AND id='01u000000000001AAA'", "23503", "fk_opportunity_line_items_pricebook_entry_id"},
		{"used product", "DELETE FROM products WHERE tenant_id='prod-old' AND id='01t000000000001AAA'", "23503", "fk_opportunity_line_items_product2_id"},
		{"used price book", "DELETE FROM pricebooks WHERE tenant_id='prod-old' AND id='01s000000000001AAA'", "23503", "fk_opportunities_pricebook2_id"},
		{"another tenant's product", "INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name) VALUES('prod-old','01u000000000004AAA','01s000000000001AAA','01t000000000009AAA','Foreign')", "23503", "fk_pricebook_entries_product2_id"},
		{"zero quantity", "UPDATE opportunity_line_items SET quantity=0", "23514", ""},
		{"discount above 100", "UPDATE opportunity_line_items SET discount=100.01", "23514", ""},
		{"negative sales price", "UPDATE opportunity_line_items SET unit_price=-0.01", "23514", ""},
		{"negative list price", "UPDATE pricebook_entries SET unit_price=-0.01", "23514", ""},
	} {
		_, e := p.Exec(ctx, c.sql)
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != c.code || (c.constraint != "" && pe.ConstraintName != c.constraint) {
			t.Errorf("%s: %v", c.name, e)
		}
	}
	// A tenant with used products can still be removed as a whole.
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, "DELETE FROM tenants WHERE id='prod-old'"); e != nil {
		t.Errorf("tenant delete: %v", e)
	}
	if e = tx.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	// Each step removes its children and nothing else.
	for _, c := range []struct {
		sql                             string
		products, books, entries, lines int
	}{
		{"DELETE FROM products WHERE tenant_id='prod-old' AND id='01t000000000002AAA'", 2, 3, 2, 1},
		{"DELETE FROM pricebooks WHERE tenant_id='prod-old' AND id='01s000000000002AAA'", 2, 2, 1, 1},
		{"DELETE FROM opportunities WHERE tenant_id='prod-old'", 2, 2, 1, 0},
	} {
		productExec(t, p, c.sql)
		var products, books, entries, lines int
		if e := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM products WHERE tenant_id='prod-old'),(SELECT count(*) FROM pricebooks WHERE tenant_id='prod-old'),(SELECT count(*) FROM pricebook_entries WHERE tenant_id='prod-old'),(SELECT count(*) FROM opportunity_line_items WHERE tenant_id='prod-old')").Scan(&products, &books, &entries, &lines); e != nil || products != c.products || books != c.books || entries != c.entries || lines != c.lines {
			t.Errorf("%s: products %d, price books %d, entries %d, lines %d (%v)", c.sql, products, books, entries, lines, e)
		}
	}
}

// A tenant that only has an OAuth app has no catalog yet. The migration must
// leave it alone, so that its first user can still be provisioned.
func TestMigrationProductsSkipsTenantWithoutCatalog(t *testing.T) {
	ctx := context.Background()
	p := productUpgrade(t, func(p *pgxpool.Pool) { productExec(t, p, "INSERT INTO tenants VALUES('prod-app')") })
	var rows int
	if e := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_catalog.objects WHERE tenant_id='prod-app')+(SELECT count(*) FROM public.pricebooks WHERE tenant_id='prod-app')
 +(SELECT count(*) FROM sc_setup.layouts WHERE tenant_id='prod-app')+(SELECT count(*) FROM sc_setup.object_permissions WHERE tenant_id='prod-app')`).Scan(&rows); e != nil || rows != 0 {
		t.Errorf("rows for a tenant without a catalog: %d %v", rows, e)
	}
	if e := inTenant(p, "prod-app", func(tx pgx.Tx) error {
		seeded, e := metadata.SeedTenant(ctx, tx, "prod-app")
		if e == nil && !seeded {
			e = errors.New("tenant was already seeded")
		}
		if e != nil {
			return e
		}
		return layout.SeedDefaults(ctx, tx, "prod-app")
	}); e != nil {
		t.Fatal("provisioning after the upgrade:", e)
	}
}

// A tenant's custom fields keep their place; the new fields come after them.
func TestMigrationProductsFieldsFollowCustomFields(t *testing.T) {
	ctx := context.Background()
	const order = "SELECT array_agg(f.api_name ORDER BY f.ordinal,f.api_name) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id='prod-old' AND o.api_name='Opportunity'"
	var before, after []string
	p := productUpgrade(t, func(p *pgxpool.Pool) {
		// As CreateField stores it: at the number of existing fields.
		for _, name := range []string{"Zulu__c", "Alpha__c"} {
			if _, e := p.Exec(ctx, `INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
 SELECT md5($1::text),o.tenant_id,o.id,$1::text,'f_'||md5($1::text),(SELECT definition FROM sc_catalog.fields f WHERE f.object_id=o.id AND f.api_name='Description'),(SELECT count(*) FROM sc_catalog.fields f WHERE f.object_id=o.id)
 FROM sc_catalog.objects o WHERE o.tenant_id='prod-old' AND o.api_name='Opportunity'`, name); e != nil {
				t.Fatal(e)
			}
		}
		if e := p.QueryRow(ctx, order).Scan(&before); e != nil {
			t.Fatal(e)
		}
	})
	if e := p.QueryRow(ctx, order).Scan(&after); e != nil {
		t.Fatal(e)
	}
	// Plan 30 puts IsDeleted after Id and the other audit fields last.
	want := append(append([]string{before[0], "IsDeleted"}, before[1:]...), "Pricebook2Id", "HasOpportunityLineItem", "CampaignId", "SyncedQuoteId",
		"CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById", "SystemModstamp")
	if !reflect.DeepEqual(after, want) {
		t.Errorf("order = %v, want %v", after, want)
	}
}
