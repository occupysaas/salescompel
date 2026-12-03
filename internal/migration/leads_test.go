package migration

import (
	"context"
	"encoding/json"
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

// leadUpgrade upgrades two tenants that existed before migration 12.
func leadUpgrade(t *testing.T, before func(*pgxpool.Pool)) *pgxpool.Pool {
	t.Helper()
	p := testPool(t)
	ctx := context.Background()
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('lead-old'),('lead-other')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:11]); e != nil {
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

func TestMigrationLeadsUpgrade(t *testing.T) {
	p := leadUpgrade(t, nil)
	ctx := context.Background()
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('lead-new')"); e != nil {
		t.Fatal(e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = metadata.SeedTenant(ctx, tx, "lead-new"); e != nil {
		t.Fatal(e)
	}
	if e = layout.SeedDefaults(ctx, tx, "lead-new"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	checked := 0
	for _, o := range metadata.StandardObjects() {
		if o.Name != "Lead" && o.Name != "LeadStatus" && o.Name != "LeadShare" {
			continue
		}
		checked++
		for _, tenant := range []string{"lead-old", "lead-new"} {
			var got metadata.Object
			if e = p.QueryRow(ctx, "SELECT label,plural_label,physical_schema,physical_table,prefix,standard FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name=$2", tenant, o.Name).Scan(&got.Label, &got.PluralLabel, &got.Schema, &got.Table, &got.Prefix, &got.Standard); e != nil {
				t.Fatal(tenant, o.Name, e)
			}
			if got.Label != o.Label || got.PluralLabel != o.PluralLabel || got.Schema != o.Schema || got.Table != o.Table || got.Prefix != o.Prefix || !got.Standard {
				t.Fatal(tenant, o.Name, got)
			}
			rows, e := p.Query(ctx, "SELECT f.api_name,f.physical_column,f.definition FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name=$2 ORDER BY f.ordinal", tenant, o.Name)
			if e != nil {
				t.Fatal(e)
			}
			i := 0
			for rows.Next() {
				var name, column string
				var raw []byte
				if e = rows.Scan(&name, &column, &raw); e != nil {
					t.Fatal(e)
				}
				if i >= len(o.Fields) {
					t.Fatalf("%s %s: extra field %s", tenant, o.Name, name)
				}
				want, e := metadata.EncodeDefinition(o.Fields[i])
				var a, b any
				json.Unmarshal(raw, &a)
				json.Unmarshal(want, &b)
				if e != nil || name != o.Fields[i].Name || column != o.Fields[i].Column || !reflect.DeepEqual(a, b) {
					t.Fatalf("%s %s.%s: %s != %s (%v)", tenant, o.Name, name, raw, want, e)
				}
				i++
			}
			if e = rows.Err(); e != nil || i != len(o.Fields) {
				t.Fatal(tenant, o.Name, i, e)
			}
		}
	}
	// The fields added to existing objects keep the new-tenant position.
	for _, name := range []string{"Account", "Contact", "Profile", "PermissionSet"} {
		const fields = "SELECT jsonb_agg(jsonb_build_array(f.api_name,f.physical_column,f.definition,f.ordinal) ORDER BY f.ordinal,f.api_name) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name=$2"
		var a, b []byte
		if e = p.QueryRow(ctx, fields, "lead-old", name).Scan(&a); e != nil {
			t.Fatal(e)
		}
		if e = p.QueryRow(ctx, fields, "lead-new", name).Scan(&b); e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(a, b) || len(a) == 0 {
			t.Fatalf("%s fields differ:\n%s\n%s", name, a, b)
		}
	}
	if checked != 3 {
		t.Fatal("objects checked:", checked)
	}
	// Compare logical rows; record and catalog IDs are tenant-specific.
	for _, query := range []string{
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,s.internal_access) ORDER BY o.api_name) FROM sc_sharing.object_settings s JOIN sc_catalog.objects o ON o.tenant_id=s.tenant_id AND o.id=s.object_id WHERE s.tenant_id=$1 AND o.api_name='Lead'",
		"SELECT jsonb_agg(to_jsonb(s)-'id'-'tenant_id' ORDER BY sort_order) FROM sc_setup.lead_statuses s WHERE tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,l.name,l.body) ORDER BY o.api_name) FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.id=l.object_id WHERE l.tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,p.sobject_type,p.permissions_read,p.permissions_create,p.permissions_edit,p.permissions_delete) ORDER BY pr.name) FROM sc_setup.object_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1 AND p.sobject_type LIKE 'Lead%'",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,s.permissions_convert_leads) ORDER BY pr.name) FROM sc_setup.permission_sets s JOIN sc_setup.profiles pr ON pr.tenant_id=s.tenant_id AND pr.permission_set_id=s.id WHERE s.tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,p.field,p.permissions_read,p.permissions_edit) ORDER BY pr.name,p.field) FROM sc_setup.field_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1",
	} {
		var a, b []byte
		if e = p.QueryRow(ctx, query, "lead-old").Scan(&a); e != nil {
			t.Fatal(e)
		}
		if e = p.QueryRow(ctx, query, "lead-new").Scan(&b); e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(a, b) || len(a) == 0 {
			t.Fatalf("%s\n%s != %s", query, a, b)
		}
	}
	// Seeded IDs are well formed for both tenants.
	for table, prefix := range map[string]string{"sc_setup.lead_statuses": "01L", "sc_setup.object_permissions": "110", "sc_setup.field_permissions": "01k", "sc_setup.layouts": "00h"} {
		rows, e := p.Query(ctx, "SELECT id FROM "+table+" WHERE tenant_id IN ('lead-old','lead-new')")
		if e != nil {
			t.Fatal(e)
		}
		ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
		if e != nil || len(ids) == 0 {
			t.Fatal(table, e)
		}
		for _, id := range ids {
			if _, e = recordid.Normalize(prefix, id); e != nil {
				t.Fatalf("%s %s: %v", table, id, e)
			}
		}
	}
}

func TestMigrationLeadsKeepsAccess(t *testing.T) {
	ctx := context.Background()
	const state = `SELECT jsonb_build_array(
 (SELECT jsonb_agg(to_jsonb(s)-'permissions_convert_leads' ORDER BY id) FROM sc_setup.permission_sets s),
 (SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM sc_setup.object_permissions s WHERE sobject_type NOT LIKE 'Lead%'),
 (SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM sc_setup.field_permissions s WHERE sobject_type NOT LIKE 'Lead%' AND field NOT IN ('Account.Rating','Account.AccountSource','Contact.LeadSource','Contact.Fax')),
 (SELECT jsonb_agg(to_jsonb(s) ORDER BY tenant_id,id) FROM sc_sharing.shares s),
 (SELECT jsonb_agg(to_jsonb(s) ORDER BY s.tenant_id,s.object_id) FROM sc_sharing.object_settings s JOIN sc_catalog.objects o ON o.id=s.object_id WHERE o.api_name<>'Lead'),
 (SELECT jsonb_agg(to_jsonb(l) ORDER BY l.tenant_id,l.id) FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.id=l.object_id WHERE o.api_name<>'Lead' AND (o.api_name NOT IN ('Account','Contact') OR l.tenant_id='lead-other')))`
	var before, after []byte
	p := leadUpgrade(t, func(p *pgxpool.Pool) {
		for _, sql := range []string{
			"INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA','lead-old','Custom','Custom')",
			// A custom profile with its own set, one statement because each needs the other.
			"WITH p AS (INSERT INTO sc_setup.profiles(id,tenant_id,name,permission_set_id) VALUES('00e000000000001AAA','lead-old','Custom Profile','0PS000000000002AAA')) INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label,is_owned_by_profile,profile_id,permissions_api_enabled,permissions_modify_all_data) VALUES('0PS000000000002AAA','lead-old','X00e000000000001AAA','Custom Profile',true,'00e000000000001AAA',true,true)",
			"INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level) SELECT 'lead-old','00r000000000001AAA',id,'001000000000001AAA','005000000000001AAA','Read' FROM sc_catalog.objects WHERE tenant_id='lead-old' AND api_name='Account'",
			"UPDATE sc_setup.layouts SET body=jsonb_set(body,'{detailSections,0,heading}','\"Custom heading\"') WHERE tenant_id='lead-other'",
		} {
			if _, e := p.Exec(ctx, sql); e != nil {
				t.Fatal(e)
			}
		}
		if e := p.QueryRow(ctx, state).Scan(&before); e != nil {
			t.Fatal(e)
		}
	})
	if e := p.QueryRow(ctx, state).Scan(&after); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("access changed:\n%s\n%s", before, after)
	}
	var n int
	if e := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_setup.object_permissions WHERE parent_id IN ('0PS000000000001AAA','0PS000000000002AAA'))+(SELECT count(*) FROM sc_setup.field_permissions WHERE parent_id IN ('0PS000000000001AAA','0PS000000000002AAA'))").Scan(&n); e != nil || n != 0 {
		t.Fatal("custom profile or permission set gained grants:", n, e)
	}
	// Convert Leads: exactly the two seeded profiles of each tenant.
	var convert string
	if e := p.QueryRow(ctx, "SELECT string_agg(s.tenant_id||':'||coalesce(pr.name,s.name),',' ORDER BY s.tenant_id,pr.name) FROM sc_setup.permission_sets s LEFT JOIN sc_setup.profiles pr ON pr.tenant_id=s.tenant_id AND pr.permission_set_id=s.id WHERE s.permissions_convert_leads").Scan(&convert); e != nil || convert != "lead-old:Standard User,lead-old:System Administrator,lead-other:Standard User,lead-other:System Administrator" {
		t.Fatal("convert leads:", convert, e)
	}
}

func TestMigrationLeadsRLS(t *testing.T) {
	p := leadUpgrade(t, nil)
	ctx := context.Background()
	for _, table := range []string{"public.leads", "sc_setup.lead_statuses"} {
		var rls, force, read, insert, update, del bool
		e := p.QueryRow(ctx, "SELECT relrowsecurity,relforcerowsecurity,has_table_privilege('salescompel_records',oid,'SELECT'),has_table_privilege('salescompel_records',oid,'INSERT'),has_table_privilege('salescompel_records',oid,'UPDATE'),has_table_privilege('salescompel_records',oid,'DELETE') FROM pg_class WHERE oid=$1::regclass", table).Scan(&rls, &force, &read, &insert, &update, &del)
		writable := table == "public.leads"
		if e != nil || !rls || !force || !read || insert != writable || update != writable || del != writable {
			t.Fatal(table, rls, force, read, insert, update, del, e)
		}
	}
	for _, tenant := range []string{"lead-old", "lead-other"} {
		if _, e := p.Exec(ctx, "INSERT INTO leads(tenant_id,id,last_name,company,status,owner_id) VALUES($1,'00Q000000000001AAA','Prospect','Acme','Open','005000000000001AAA')", tenant); e != nil {
			t.Fatal(e)
		}
	}
	runtime := recordsPool(t, p)
	tx, e := runtime.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	var n int
	for _, table := range []string{"public.leads", "sc_setup.lead_statuses", "sc_setup.lead_shares"} {
		if e = tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); e != nil || n != 0 {
			t.Fatal("rows without a tenant context:", table, n, e)
		}
	}
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','lead-old',true)"); e != nil {
		t.Fatal(e)
	}
	for table, want := range map[string]int{"public.leads": 1, "sc_setup.lead_statuses": 4, "sc_setup.lead_shares": 1} {
		var foreign int
		if e = tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE tenant_id!='lead-old') FROM "+table).Scan(&n, &foreign); e != nil || n != want || foreign != 0 {
			t.Fatal(table, n, foreign, e)
		}
	}
	var pe *pgconn.PgError
	if _, e = tx.Exec(ctx, "INSERT INTO leads(tenant_id,id,last_name,company,status) VALUES('lead-other','00Q000000000002AAA','Intruder','Acme','Open')"); !errors.As(e, &pe) || pe.Code != "42501" {
		t.Fatalf("cross-tenant insert: %v", e)
	}
}

// Deleting what a lead became clears only that reference (D37-07).
func TestMigrationLeadConversionReferences(t *testing.T) {
	p := leadUpgrade(t, nil)
	ctx := context.Background()
	for _, sql := range []string{
		"INSERT INTO accounts(tenant_id,id,name) VALUES('lead-old','001000000000001AAA','Acme')",
		"INSERT INTO contacts(tenant_id,id,last_name) VALUES('lead-old','003000000000001AAA','Prospect')",
		"INSERT INTO opportunities(tenant_id,id,name,close_date,stage_name) VALUES('lead-old','006000000000001AAA','Acme','2027-01-01','Qualify')",
		"INSERT INTO leads(tenant_id,id,first_name,last_name,company,status,is_converted,converted_date,converted_account_id,converted_contact_id,converted_opportunity_id) VALUES('lead-old','00Q000000000001AAA','Pat','Prospect','Acme','Qualified',true,'2026-12-03','001000000000001AAA','003000000000001AAA','006000000000001AAA')",
	} {
		if _, e := p.Exec(ctx, sql); e != nil {
			t.Fatal(e)
		}
	}
	var pe *pgconn.PgError
	if _, e := p.Exec(ctx, "INSERT INTO leads(tenant_id,id,last_name,company,status,converted_account_id) VALUES('lead-other','00Q000000000002AAA','X','Y','Open','001000000000001AAA')"); !errors.As(e, &pe) || pe.Code != "23503" {
		t.Fatalf("cross-tenant reference: %v", e)
	}
	for _, sql := range []string{"INSERT INTO leads(tenant_id,id,last_name,company,status) VALUES('lead-old','00Q000000000003AAA',' ','Y','Open')", "INSERT INTO leads(tenant_id,id,last_name,company,status) VALUES('lead-old','00Q000000000003AAA','X',' ','Open')"} {
		if _, e := p.Exec(ctx, sql); !errors.As(e, &pe) || pe.Code != "23514" {
			t.Fatalf("blank required value: %v", e)
		}
	}
	for i, table := range []string{"opportunities", "contacts", "accounts"} {
		if _, e := p.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id='lead-old'"); e != nil {
			t.Fatal(table, e)
		}
		var name string
		var converted bool
		var left int
		if e := p.QueryRow(ctx, "SELECT name,is_converted,num_nonnulls(converted_account_id,converted_contact_id,converted_opportunity_id) FROM leads WHERE tenant_id='lead-old' AND id='00Q000000000001AAA'").Scan(&name, &converted, &left); e != nil || name != "Pat Prospect" || !converted || left != 2-i {
			t.Fatal(table, name, converted, left, e)
		}
	}
	if _, e := p.Exec(ctx, "DELETE FROM tenants WHERE id='lead-old'"); e != nil {
		t.Fatal(e)
	}
}

// Exercise every tenant under the same forced RLS that applies to an operator.
func TestMigrationLeadsOwnerUpgrade(t *testing.T) {
	ctx := context.Background()
	p := leadUpgrade(t, func(p *pgxpool.Pool) {
		var database string
		if e := p.QueryRow(ctx, "SELECT current_database()").Scan(&database); e != nil {
			t.Fatal(e)
		}
		if _, e := p.Exec(ctx, "GRANT CREATE ON DATABASE "+pgx.Identifier{database}.Sanitize()+" TO salescompel_owner"); e != nil {
			t.Fatal(e)
		}
		cfg := p.Config().Copy()
		cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
			_, e := c.Exec(ctx, "SET ROLE salescompel_owner")
			return e
		}
		scoped, e := pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		defer scoped.Close()
		if e = Up(ctx, scoped); e != nil {
			t.Fatal(e)
		}
	})
	for _, tenant := range []string{"lead-old", "lead-other"} {
		var objects, statuses, grants, layouts int
		e := p.QueryRow(ctx, `SELECT
   (SELECT count(*) FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name IN ('Lead','LeadStatus','LeadShare')),
   (SELECT count(*) FROM sc_setup.lead_statuses WHERE tenant_id=$1),
   (SELECT count(*) FROM sc_setup.object_permissions WHERE tenant_id=$1 AND sobject_type='Lead'),
   (SELECT count(*) FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.id=l.object_id WHERE l.tenant_id=$1 AND o.api_name='Lead')`, tenant).Scan(&objects, &statuses, &grants, &layouts)
		if e != nil || objects != 3 || statuses != 4 || grants != 2 || layouts != 1 {
			t.Fatal(tenant, objects, statuses, grants, layouts, e)
		}
	}
}

// A tenant that only has an OAuth app has no catalog yet. The migration must
// leave it alone, so that its first user can still be provisioned.
func TestMigrationLeadsSkipsTenantWithoutCatalog(t *testing.T) {
	ctx := context.Background()
	p := leadUpgrade(t, func(p *pgxpool.Pool) {
		if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('lead-app')"); e != nil {
			t.Fatal(e)
		}
	})
	var rows int
	if e := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_catalog.objects WHERE tenant_id='lead-app')+(SELECT count(*) FROM sc_setup.lead_statuses WHERE tenant_id='lead-app')
 +(SELECT count(*) FROM sc_setup.layouts WHERE tenant_id='lead-app')+(SELECT count(*) FROM sc_sharing.object_settings WHERE tenant_id='lead-app')`).Scan(&rows); e != nil || rows != 0 {
		t.Errorf("rows for a tenant without a catalog: %d %v", rows, e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if seeded, e := metadata.SeedTenant(ctx, tx, "lead-app"); e != nil || !seeded {
		t.Fatal("provisioning after the upgrade:", seeded, e)
	}
	if e = layout.SeedDefaults(ctx, tx, "lead-app"); e != nil {
		t.Fatal(e)
	}
}

// A tenant's custom fields keep their place; the new fields come after them.
func TestMigrationLeadsFieldsFollowCustomFields(t *testing.T) {
	ctx := context.Background()
	const order = "SELECT array_agg(f.api_name ORDER BY f.ordinal,f.api_name) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id='lead-old' AND o.api_name=$1"
	added := map[string][]string{"Account": {"Rating", "AccountSource"}, "Contact": {"LeadSource", "Fax"}}
	before := map[string][]string{}
	p := leadUpgrade(t, func(p *pgxpool.Pool) {
		for object := range added {
			// As CreateField stores it: at the number of existing fields.
			for _, name := range []string{"Zulu__c", "Alpha__c"} {
				if _, e := p.Exec(ctx, `INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal)
 SELECT md5($1||$2),o.tenant_id,o.id,$2,'f_'||md5($1||$2),(SELECT definition FROM sc_catalog.fields f WHERE f.object_id=o.id AND f.api_name='Description'),(SELECT count(*) FROM sc_catalog.fields f WHERE f.object_id=o.id)
 FROM sc_catalog.objects o WHERE o.tenant_id='lead-old' AND o.api_name=$1`, object, name); e != nil {
					t.Fatal(e)
				}
			}
			var names []string
			if e := p.QueryRow(ctx, order, object).Scan(&names); e != nil {
				t.Fatal(e)
			}
			before[object] = names
		}
	})
	for object, fields := range added {
		var after []string
		if e := p.QueryRow(ctx, order, object).Scan(&after); e != nil {
			t.Fatal(e)
		}
		if want := append(append([]string{}, before[object]...), fields...); !reflect.DeepEqual(after, want) {
			t.Errorf("%s order = %v, want %v", object, after, want)
		}
	}
}
