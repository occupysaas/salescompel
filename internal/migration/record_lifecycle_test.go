package migration

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// A tenant that existed before Plan 30 upgrades to record lifecycle storage:
// bin twins, backfilled audit columns, the six catalog fields, the Account
// cascade, the API usage counter and the daily request setting.
func TestRecordLifecycleUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	const admin, owner, custom = "005000000000009AAA", "005000000000002AAA", "o_" + "0123456789abcdef0123456789abcdef"
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, `INSERT INTO tenants VALUES('life');
		INSERT INTO users(id,tenant_id,username,username_canonical,password_hash,role) VALUES
		('`+owner+`','life','owner@example.com','owner@example.com','h','restricted'),
		('`+admin+`','life','admin@example.com','admin@example.com','h','admin')`)
	if e := up(ctx, p, manifest()[:19]); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "SELECT set_config('salescompel.tenant_id','life',false)",
		"CREATE TABLE sc_records."+custom+"(tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,id varchar(18) NOT NULL,name varchar(80) NOT NULL,owner_id varchar(18),PRIMARY KEY(tenant_id,id))",
		"INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) VALUES('"+custom+"','life','Project__c','Project','Projects',false,'sc_records','"+custom+"','a00')")
	name := metadata.Field{Name: "Name", Column: "name", Length: 80, Createable: true, Updateable: true, NameField: true, Options: metadata.Options{Kind: fieldtype.Text}}
	for i, f := range []metadata.Field{metadata.Complete(metadata.Field{Name: "Id", Column: "id", Options: metadata.Options{Kind: fieldtype.Id}}), metadata.Complete(name), metadata.OwnerField()} {
		raw, _ := metadata.EncodeDefinition(f)
		productExec(t, p, fmt.Sprintf("INSERT INTO sc_catalog.fields VALUES('custom-%d','life','%s','%s','%s','%s',%d)", i, custom, f.Name, f.Column, raw, i))
	}
	productExec(t, p,
		"INSERT INTO accounts(tenant_id,id,name,owner_id) VALUES('life','001000000000001AAA','Acme','"+owner+"')",
		"INSERT INTO contacts(tenant_id,id,last_name,account_id,owner_id) VALUES('life','003000000000001AAA','Ada','001000000000001AAA','"+owner+"')",
		"INSERT INTO opportunities(tenant_id,id,name,account_id,owner_id,close_date,stage_name) VALUES('life','006000000000001AAA','Deal','001000000000001AAA','"+owner+"','2027-01-01','Prospecting')",
		"INSERT INTO opportunity_contact_roles(tenant_id,id,opportunity_id,contact_id) VALUES('life','00K000000000001AAA','006000000000001AAA','003000000000001AAA')",
		"INSERT INTO opportunity_history(tenant_id,id,opportunity_id,stage_name,close_date,created_by_id,created_date) VALUES('life','008000000000001AAA','006000000000001AAA','Prospecting','2027-01-01','"+owner+"','2020-01-02T03:04:05Z')",
		"INSERT INTO sc_records."+custom+" VALUES('life','a00000000000001AAA','Alpha','"+owner+"')")
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}

	// Every record object has a bin twin with the live columns plus the bin
	// columns, and only the tenant foreign key.
	rows, e := p.Query(ctx, "SELECT api_name,physical_schema,physical_table FROM sc_catalog.objects WHERE tenant_id='life' AND physical_schema<>'sc_setup' ORDER BY api_name")
	if e != nil {
		t.Fatal(e)
	}
	type object struct{ Name, Schema, Table string }
	objects, e := pgx.CollectRows(rows, pgx.RowToStructByPos[object])
	if e != nil || len(objects) != 25 { // includes files, activities, notes and email
		t.Fatalf("record objects %d: %v", len(objects), e)
	}
	for _, o := range objects {
		live, bin := pgx.Identifier{o.Schema, o.Table}.Sanitize(), pgx.Identifier{"sc_bin", o.Table}.Sanitize()
		assertBinColumns(t, p, live, bin)
		var fks []string
		if e = p.QueryRow(ctx, "SELECT coalesce(array_agg(pg_get_constraintdef(oid) ORDER BY 1) FILTER(WHERE contype IN ('f','u','c')),'{}') FROM pg_constraint WHERE conrelid=$1::regclass", bin).Scan(&fks); e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(fks, []string{"FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE"}) {
			t.Errorf("%s bin constraints %v", o.Name, fks)
		}
	}

	// Backfill: one timestamp per row, owner (or the first System
	// Administrator for unowned objects) as creator and last modifier.
	for _, c := range []struct{ table, id, by, created string }{
		{"public.accounts", "001000000000001AAA", owner, ""},
		{"public.contacts", "003000000000001AAA", owner, ""},
		{"public.opportunities", "006000000000001AAA", owner, ""},
		{"public.opportunity_contact_roles", "00K000000000001AAA", admin, ""},
		{"public.opportunity_history", "008000000000001AAA", owner, "2020-01-02 03:04:05+00"},
		{"sc_records." + custom, "a00000000000001AAA", owner, ""},
	} {
		var created, by, modifiedBy string
		var same, deleted bool
		e := p.QueryRow(ctx, "SELECT created_date::text,created_date=last_modified_date AND created_date=system_modstamp,created_by_id,last_modified_by_id,is_deleted FROM "+c.table+" WHERE tenant_id='life' AND id=$1", c.id).Scan(&created, &same, &by, &modifiedBy, &deleted)
		if e != nil || !same || by != c.by || modifiedBy != c.by || deleted || c.created != "" && created != c.created {
			t.Errorf("%s: created %s same %v by %s/%s deleted %v: %v", c.table, created, same, by, modifiedBy, deleted, e)
		}
	}

	// The six catalog fields: IsDeleted right after Id, the others last,
	// ordinals contiguous; added definitions equal the seed's.
	audit := map[string]string{}
	for _, f := range metadata.AuditFields() {
		raw, _ := metadata.EncodeDefinition(f)
		audit[f.Name] = string(raw)
	}
	for _, o := range objects {
		r, e := p.Query(ctx, "SELECT f.api_name,f.ordinal FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE f.tenant_id='life' AND o.api_name=$1 ORDER BY f.ordinal", o.Name)
		if e != nil {
			t.Fatal(e)
		}
		type field struct {
			Name    string
			Ordinal int
		}
		fields, e := pgx.CollectRows(r, pgx.RowToStructByPos[field])
		if e != nil {
			t.Fatal(e)
		}
		found := map[string]bool{}
		for i, f := range fields {
			if f.Ordinal != i {
				t.Errorf("%s.%s ordinal %d at %d", o.Name, f.Name, f.Ordinal, i)
			}
			found[f.Name] = true
			if f.Name == "IsDeleted" && (i == 0 || fields[i-1].Name != "Id") {
				t.Errorf("%s.IsDeleted at %d", o.Name, i)
			}
		}
		for name, def := range audit {
			if !found[name] {
				t.Errorf("%s lacks %s", o.Name, name)
				continue
			}
			var same, defaulted bool
			if e := p.QueryRow(ctx, "SELECT f.definition=$3::jsonb,(f.definition->'field'->>'defaultedOnCreate')::boolean FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE f.tenant_id='life' AND o.api_name=$1 AND f.api_name=$2", o.Name, name, def).Scan(&same, &defaulted); e != nil {
				t.Fatal(e)
			}
			kept := o.Name == "OpportunityHistory" && (name == "CreatedById" || name == "CreatedDate") || o.Name == "CampaignMember" && name == "CreatedDate"
			if !defaulted || !kept && !same {
				t.Errorf("%s.%s definition same %v defaulted %v", o.Name, name, same, defaulted)
			}
		}
	}

	// Contact.AccountId and Opportunity.AccountId cascade in the catalog.
	var cascades int
	if e = p.QueryRow(ctx, `SELECT count(*) FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id
 WHERE f.tenant_id='life' AND o.api_name IN ('Contact','Opportunity') AND f.api_name='AccountId' AND f.definition->'options'->>'deleteBehavior'='Cascade' AND (f.definition->'field'->>'cascadeDelete')::boolean`).Scan(&cascades); e != nil || cascades != 2 {
		t.Fatalf("cascading AccountId fields %d: %v", cascades, e)
	}

	// API usage counter and the daily request setting.
	var rls, force bool
	var policy string
	var daily int
	if e = p.QueryRow(ctx, `SELECT c.relrowsecurity,c.relforcerowsecurity,(SELECT string_agg(policyname,',') FROM pg_policies WHERE schemaname='sc_setup' AND tablename='api_usage'),
 (SELECT daily_api_requests FROM sc_catalog.settings WHERE tenant_id='life') FROM pg_class c WHERE c.oid='sc_setup.api_usage'::regclass`).Scan(&rls, &force, &policy, &daily); e != nil || !rls || !force || policy != "tenant_isolation" || daily != 15000 {
		t.Fatalf("api_usage rls %v force %v policy %q daily %d: %v", rls, force, policy, daily, e)
	}
	productExec(t, p, "INSERT INTO sc_setup.api_usage(tenant_id,day) VALUES('life','2027-01-01')")
	var requests int64
	if e = p.QueryRow(ctx, "SELECT requests FROM sc_setup.api_usage WHERE tenant_id='life'").Scan(&requests); e != nil || requests != 0 {
		t.Fatalf("api_usage default %d: %v", requests, e)
	}

	// Deleting a tenant removes its bin rows.
	productExec(t, p, "INSERT INTO tenants VALUES('gone')", "SELECT set_config('salescompel.tenant_id','gone',false)",
		"INSERT INTO sc_bin.accounts(tenant_id,id,deleted_date,deleted_by_id,delete_root) VALUES('gone','001000000000002AAA',now(),'"+admin+"','001000000000002AAA')",
		"DELETE FROM tenants WHERE id='gone'")
	var left int
	if e = p.QueryRow(ctx, "SELECT count(*) FROM sc_bin.accounts WHERE tenant_id='gone'").Scan(&left); e != nil || left != 0 {
		t.Fatalf("bin rows after tenant delete %d: %v", left, e)
	}
}

func assertBinColumns(t *testing.T, p *pgxpool.Pool, live, bin string) {
	t.Helper()
	ctx := t.Context()
	columns := func(rel string) []string {
		r, e := p.Query(ctx, "SELECT attname||' '||format_type(atttypid,atttypmod) FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0 AND NOT attisdropped ORDER BY attnum", rel)
		if e != nil {
			t.Fatal(e)
		}
		out, e := pgx.CollectRows(r, pgx.RowTo[string])
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	want := append(columns(live), "deleted_date timestamp with time zone", "deleted_by_id character varying(18)", "delete_root character varying(18)", "restore_links jsonb")
	// Plan 54 appends currency_iso_code to live and bin tables of upgraded
	// tenants, so positions differ; the bin copy names its columns.
	got := columns(bin)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s bin columns %v, want %v", live, got, want)
	}
}
