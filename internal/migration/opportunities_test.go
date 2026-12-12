package migration

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
)

func opportunityUpgrade(t *testing.T, before func(*pgxpool.Pool)) *pgxpool.Pool {
	t.Helper()
	p := testPool(t)
	ctx := context.Background()
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('opp-old'),('opp-other')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:9]); e != nil {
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

func TestMigrationOpportunitiesUpgrade(t *testing.T) {
	p := opportunityUpgrade(t, nil)
	ctx := context.Background()
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('opp-new')"); e != nil {
		t.Fatal(e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = metadata.SeedTenant(ctx, tx, "opp-new"); e != nil {
		t.Fatal(e)
	}
	if e = layout.SeedDefaults(ctx, tx, "opp-new"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	// The seeded definitions, audit fields included (Plan 30).
	var objects []metadata.Object
	for _, o := range metadata.StandardObjects() {
		switch o.Name {
		case "Opportunity", "OpportunityContactRole", "OpportunityHistory", "OpportunityStage", "OpportunityShare":
			objects = append(objects, o)
		}
	}
	for _, tenant := range []string{"opp-old", "opp-new"} {
		for _, o := range objects {
			var label, plural, schema, table, prefix string
			var standard bool
			e = p.QueryRow(ctx, "SELECT label,plural_label,physical_schema,physical_table,prefix,standard FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name=$2", tenant, o.Name).Scan(&label, &plural, &schema, &table, &prefix, &standard)
			if e != nil || label != o.Label || plural != o.PluralLabel || schema != o.Schema || table != o.Table || prefix != o.Prefix || !standard {
				t.Fatal(tenant, o.Name, label, plural, schema, table, prefix, e)
			}
			var count int
			if e = p.QueryRow(ctx, "SELECT count(*) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name=$2", tenant, o.Name).Scan(&count); e != nil || count != len(o.Fields) {
				t.Fatal(count, e)
			}
			for i, f := range o.Fields {
				var raw []byte
				var column string
				var ordinal int
				e = p.QueryRow(ctx, "SELECT f.definition,f.physical_column,f.ordinal FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name=$2 AND f.api_name=$3", tenant, o.Name, f.Name).Scan(&raw, &column, &ordinal)
				want, err := metadata.EncodeDefinition(f)
				var a, b any
				json.Unmarshal(raw, &a)
				json.Unmarshal(want, &b)
				if e != nil || err != nil || !reflect.DeepEqual(a, b) || column != f.Column || ordinal != i {
					t.Fatalf("%s %s.%s: %s != %s (%v, %v)", tenant, o.Name, f.Name, raw, want, e, err)
				}
			}
		}
	}
	// Compare logical rows; record and catalog IDs are tenant-specific.
	for _, query := range []string{
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,s.internal_access) ORDER BY o.api_name) FROM sc_sharing.object_settings s JOIN sc_catalog.objects o ON o.tenant_id=s.tenant_id AND o.id=s.object_id WHERE s.tenant_id=$1 AND o.api_name='Opportunity'",
		"SELECT jsonb_agg(to_jsonb(s)-'id'-'tenant_id' ORDER BY sort_order,api_name) FROM sc_setup.opportunity_stages s WHERE tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(o.api_name,l.name,l.body) ORDER BY o.api_name) FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.id=l.object_id WHERE l.tenant_id=$1",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,p.sobject_type,p.permissions_read,p.permissions_create,p.permissions_edit,p.permissions_delete) ORDER BY pr.name,p.sobject_type) FROM sc_setup.object_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1 AND p.sobject_type LIKE 'Opportunity%'",
		"SELECT jsonb_agg(jsonb_build_array(pr.name,p.field,p.permissions_read,p.permissions_edit) ORDER BY pr.name,p.field) FROM sc_setup.field_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id WHERE p.tenant_id=$1 AND p.sobject_type LIKE 'Opportunity%'",
	} {
		var a, b []byte
		if e = p.QueryRow(ctx, query, "opp-old").Scan(&a); e != nil {
			t.Fatal(e)
		}
		if e = p.QueryRow(ctx, query, "opp-new").Scan(&b); e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(a, b) || len(a) == 0 {
			t.Fatalf("%s\n%s != %s", query, a, b)
		}
	}
	// Load must preserve query-only flags, including public history.
	tx, e = p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','opp-new',true)"); e != nil {
		t.Fatal(e)
	}
	snap, e := metadata.Load(ctx, tx, "opp-new")
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"OpportunityHistory", "OpportunityStage"} {
		o, e := snap.Object(name)
		if e != nil || o.Createable || o.Updateable || o.Deletable || !o.Queryable {
			t.Fatal(o, e)
		}
	}
}

func TestMigrationOpportunitiesKeepsAccess(t *testing.T) {
	ctx := context.Background()
	p := opportunityUpgrade(t, func(p *pgxpool.Pool) {
		for _, sql := range []string{
			"INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA','opp-old','Custom','Custom')",
			"INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level) SELECT 'opp-old','00r000000000001AAA',id,'001000000000001AAA','005000000000001AAA','Read' FROM sc_catalog.objects WHERE tenant_id='opp-old' AND api_name='Account'",
			"INSERT INTO sc_sharing.owner_rules(tenant_id,id,object_id,name,source_group_id,target_group_id,access_level) SELECT 'opp-old','rule',o.id,'Legacy',g.id,g.id,'Read' FROM sc_catalog.objects o JOIN sc_setup.groups g ON g.tenant_id=o.tenant_id WHERE o.tenant_id='opp-old' AND o.api_name='Account' AND g.type='Organization'",
			"UPDATE sc_setup.layouts SET body=jsonb_set(body,'{detailSections,0,heading}','\"Custom heading\"') WHERE tenant_id='opp-other'",
		} {
			if _, e := p.Exec(ctx, sql); e != nil {
				t.Fatal(e)
			}
		}
	})
	var unchanged bool
	var level string
	var n int
	if e := p.QueryRow(ctx, "SELECT opportunity_access_level IS NULL AND access_level='Read' FROM sc_sharing.shares WHERE tenant_id='opp-old'").Scan(&unchanged); e != nil || !unchanged {
		t.Fatal(unchanged, e)
	}
	if e := p.QueryRow(ctx, "SELECT opportunity_access_level FROM sc_sharing.owner_rules WHERE tenant_id='opp-old'").Scan(&level); e != nil || level != "None" {
		t.Fatal(level, e)
	}
	if e := p.QueryRow(ctx, "SELECT count(*) FROM sc_setup.object_permissions WHERE parent_id='0PS000000000001AAA' AND sobject_type LIKE 'Opportunity%'").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if e := p.QueryRow(ctx, "SELECT count(*) FROM sc_setup.field_permissions WHERE parent_id='0PS000000000001AAA' AND sobject_type LIKE 'Opportunity%'").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if e := p.QueryRow(ctx, "SELECT count(*) FROM sc_setup.layouts WHERE tenant_id='opp-other' AND body->'detailSections'->0->>'heading'='Custom heading'").Scan(&n); e != nil || n != 2 {
		t.Fatal(n, e)
	}
	if e := p.QueryRow(ctx, `SELECT count(*) FROM sc_setup.layouts l
 JOIN sc_catalog.objects o ON o.tenant_id=l.tenant_id AND o.id=l.object_id
 WHERE l.tenant_id='opp-other' AND o.api_name IN ('Account','Contact')
 AND EXISTS (SELECT FROM jsonb_array_elements(l.body->'relatedLists') r
  WHERE r->>'relationship'=CASE o.api_name WHEN 'Account' THEN 'Opportunities' ELSE 'OpportunityContactRoles' END)`).Scan(&n); e != nil || n != 0 {
		t.Fatal("new related lists appended to edited layouts:", n, e)
	}
}

func TestMigrationOpportunitiesRLS(t *testing.T) {
	p := opportunityUpgrade(t, nil)
	ctx := context.Background()
	for _, table := range []string{"public.opportunities", "public.opportunity_contact_roles", "public.opportunity_history", "sc_setup.opportunity_stages"} {
		var rls, force, read, insert, update, del bool
		e := p.QueryRow(ctx, "SELECT relrowsecurity,relforcerowsecurity,has_table_privilege('salescompel_records',oid,'SELECT'),has_table_privilege('salescompel_records',oid,'INSERT'),has_table_privilege('salescompel_records',oid,'UPDATE'),has_table_privilege('salescompel_records',oid,'DELETE') FROM pg_class WHERE oid=$1::regclass", table).Scan(&rls, &force, &read, &insert, &update, &del)
		history, stage := table == "public.opportunity_history", table == "sc_setup.opportunity_stages"
		if e != nil || !rls || !force || !read || insert == stage || update != (!history && !stage) || del != update {
			t.Fatal(table, rls, force, read, insert, update, del, e)
		}
	}
	for _, tenant := range []string{"opp-old", "opp-other"} {
		if _, e := p.Exec(ctx, "INSERT INTO opportunities(tenant_id,id,name,close_date,stage_name) VALUES($1,'006000000000001AAA','Deal','2027-01-01','Qualify')", tenant); e != nil {
			t.Fatal(e)
		}
		if _, e := p.Exec(ctx, "INSERT INTO contacts(tenant_id,id,last_name) VALUES($1,'003000000000001AAA','Buyer')", tenant); e != nil {
			t.Fatal(e)
		}
		if _, e := p.Exec(ctx, "INSERT INTO opportunity_contact_roles(tenant_id,id,opportunity_id,contact_id) VALUES($1,'00K000000000001AAA','006000000000001AAA','003000000000001AAA')", tenant); e != nil {
			t.Fatal(e)
		}
		if _, e := p.Exec(ctx, "INSERT INTO opportunity_history(tenant_id,id,opportunity_id,stage_name,close_date) VALUES($1,'008000000000001AAA','006000000000001AAA','Qualify','2027-01-01')", tenant); e != nil {
			t.Fatal(e)
		}
	}
	runtime := recordsPool(t, p)
	tx, e := runtime.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','opp-old',true)"); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"public.opportunities", "public.opportunity_contact_roles", "public.opportunity_history", "sc_setup.opportunity_stages"} {
		var n, foreign int
		want := 1
		if table == "sc_setup.opportunity_stages" {
			want = 14
		}
		if e = tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE tenant_id!='opp-old') FROM "+table).Scan(&n, &foreign); e != nil || n != want || foreign != 0 {
			t.Fatal(table, n, foreign, e)
		}
	}
}

// Exercise every tenant under the same forced RLS that applies to an operator.
func TestMigrationOpportunitiesOwnerUpgrade(t *testing.T) {
	ctx := context.Background()
	p := opportunityUpgrade(t, func(p *pgxpool.Pool) {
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
	for _, tenant := range []string{"opp-old", "opp-other"} {
		var objects, stages, grants, layouts int
		e := p.QueryRow(ctx, `SELECT
   (SELECT count(*) FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name LIKE 'Opportunity%'),
   (SELECT count(*) FROM sc_setup.opportunity_stages WHERE tenant_id=$1),
   (SELECT count(*) FROM sc_setup.object_permissions WHERE tenant_id=$1 AND sobject_type LIKE 'Opportunity%'),
   (SELECT count(*) FROM sc_setup.layouts WHERE tenant_id=$1)`, tenant).Scan(&objects, &stages, &grants, &layouts)
		if e != nil || objects != 6 || stages != 14 || grants != 6 || layouts != 11 {
			t.Fatal(tenant, objects, stages, grants, layouts, e)
		}
	}
}

func TestMigrationOpportunityStagesPreservesIDs(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('stages-old'),('stages-other')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:10]); e != nil {
		t.Fatal(e)
	}
	var before []byte
	const ids = `SELECT jsonb_object_agg(CASE api_name WHEN 'ID Decision Makers' THEN 'Id. Decision Makers' ELSE api_name END,id) FROM sc_setup.opportunity_stages WHERE tenant_id=$1`
	if e := p.QueryRow(ctx, ids, "stages-old").Scan(&before); e != nil {
		t.Fatal(e)
	}
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	var kept []byte
	if e := p.QueryRow(ctx, `SELECT jsonb_object_agg(api_name,id) FROM sc_setup.opportunity_stages WHERE tenant_id=$1 AND api_name NOT IN ('Qualify','Meet & Present','Propose','Negotiate')`, "stages-old").Scan(&kept); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, kept) {
		t.Fatalf("IDs changed: %s != %s", before, kept)
	}
	for _, tenant := range []string{"stages-old", "stages-other"} {
		var total, active, nulls int
		if e := p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE is_active), count(*) FILTER (WHERE NOT is_active AND sort_order IS NULL AND default_probability IS NULL AND forecast_category_name='Closed') FROM sc_setup.opportunity_stages WHERE tenant_id=$1`, tenant).Scan(&total, &active, &nulls); e != nil || total != 14 || active != 6 || nulls != 8 {
			t.Fatal(total, active, nulls, e)
		}
	}
}
