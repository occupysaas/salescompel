package metadata_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	. "salescompel/internal/metadata"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func lifecyclePool(t *testing.T, tenant string) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	p := catalogPool(t)
	seed(t, p, tenant)
	return p
}

func lifecycleSnapshot(t *testing.T, p *pgxpool.Pool, tenant string) Snapshot {
	t.Helper()
	var s Snapshot
	if e := OwnerTx(t.Context(), p, tenant, func(tx pgx.Tx) error {
		var e error
		s, e = Load(t.Context(), tx, tenant)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	return s
}

type physicalColumn struct{ Name, Type string }

func physicalColumns(t *testing.T, p *pgxpool.Pool, table string) []physicalColumn {
	t.Helper()
	rows, e := p.Query(t.Context(), `SELECT attname,format_type(atttypid,atttypmod)||' '||attcollation FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0 AND NOT attisdropped ORDER BY attname`, table)
	if e != nil {
		t.Fatal(table, e)
	}
	out, e := pgx.CollectRows(rows, pgx.RowToStructByPos[physicalColumn])
	if e != nil {
		t.Fatal(table, e)
	}
	return out
}

func TestBinTablesMatchLive(t *testing.T) {
	const tenant = "bins"
	p := lifecyclePool(t, tenant)
	ctx := t.Context()
	for _, in := range []ObjectInput{{Name: "Parent__c", Label: "Parent", PluralLabel: "Parents"}, {Name: "Project__c", Label: "Project", PluralLabel: "Projects"}} {
		if _, e := CreateObject(ctx, p, tenant, in); e != nil {
			t.Fatal(e)
		}
	}
	var text Field
	for _, in := range []FieldInput{
		{Object: "Project__c", Name: "Code__c", Label: "Code", Type: "Text", Length: 20},
		{Object: "Project__c", Name: "Size__c", Label: "Size", Type: "Number"},
		{Object: "Project__c", Name: "Done__c", Label: "Done", Type: "Checkbox"},
		{Object: "Project__c", Name: "Account__c", Label: "Account", Type: "Lookup", ReferenceTo: "Account"},
		{Object: "Project__c", Name: "Parent__c", Label: "Parent", Type: "MasterDetail", ReferenceTo: "Parent__c"},
		{Object: "Account", Name: "Region__c", Label: "Region", Type: "Text", Length: 40},
	} {
		f, e := CreateField(ctx, p, tenant, in)
		if e != nil {
			t.Fatal(in.Name, e)
		}
		if in.Name == "Code__c" {
			text = f
		}
	}
	project, e := lifecycleSnapshot(t, p, tenant).Object("Project__c")
	if e != nil {
		t.Fatal(e)
	}
	if e = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		return AlterRecordColumn(ctx, tx, project, ColumnOp{Kind: "type", Column: text.Column, Type: "varchar(120)"})
	}); e != nil {
		t.Fatal(e)
	}
	if e = DeleteField(ctx, p, tenant, "Project__c", "Size__c"); e != nil {
		t.Fatal(e)
	}
	bin := []physicalColumn{{"delete_root", "character varying(18) 100"}, {"deleted_by_id", "character varying(18) 100"}, {"deleted_date", "timestamp with time zone 0"}, {"restore_links", "jsonb 0"}}
	recyclable := 0
	for _, o := range lifecycleSnapshot(t, p, tenant).Objects {
		if !Recyclable(o) {
			// RecentlyViewed has no table of its own (view_dates.go); the flow
			// views are read-only views over sc_catalog (flow_views.go).
			if o.Schema != SetupSchema && o.Name != RecentlyViewedObject && !IsFlowView(o.Name) {
				t.Fatalf("%s in %s is not recyclable", o.Name, o.Schema)
			}
			continue
		}
		recyclable++
		live := physicalColumns(t, p, o.TableSQL())
		want := append(append([]physicalColumn{}, live...), bin...)
		sort.Slice(want, func(i, j int) bool { return want[i].Name < want[j].Name })
		if got := physicalColumns(t, p, BinTableSQL(o)); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s bin columns\n got %v\nwant %v", o.Name, got, want)
		}
		var foreign, tenantKey, unique, checks, indexes int
		var notNull []string
		var rls, force bool
		if e = p.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM pg_constraint WHERE conrelid=c.oid AND contype='f' AND NOT (confrelid='public.tenants'::regclass AND confdeltype='c' AND conkey=ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid=c.oid AND attname='tenant_id')]::smallint[])),
 (SELECT count(*) FROM pg_constraint WHERE conrelid=c.oid AND contype='f' AND confrelid='public.tenants'::regclass AND confdeltype='c' AND conkey=ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid=c.oid AND attname='tenant_id')]::smallint[]),
 (SELECT count(*) FROM pg_index WHERE indrelid=c.oid AND indisunique AND NOT indisprimary),
 (SELECT count(*) FROM pg_constraint WHERE conrelid=c.oid AND contype IN ('c','u','x')),
 (SELECT count(*) FROM pg_index i WHERE i.indrelid=c.oid AND NOT i.indisunique AND (SELECT array_agg(a.attname::text ORDER BY k.n) FROM unnest(i.indkey) WITH ORDINALITY k(attnum,n) JOIN pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.attnum) IN (ARRAY['tenant_id','deleted_date'],ARRAY['tenant_id','delete_root'])),
 ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=c.oid AND attnum>0 AND NOT attisdropped AND attnotnull ORDER BY attname),
 c.relrowsecurity,c.relforcerowsecurity
 FROM pg_class c WHERE c.oid=$1::regclass`, BinTableSQL(o)).Scan(&foreign, &tenantKey, &unique, &checks, &indexes, &notNull, &rls, &force); e != nil {
			t.Fatal(o.Name, e)
		}
		if foreign != 0 || tenantKey != 1 || unique != 0 || checks != 0 || indexes != 2 || !rls || !force {
			t.Fatalf("%s bin constraints: fk=%d tenant fk=%d unique=%d checks=%d indexes=%d rls=%v/%v", o.Name, foreign, tenantKey, unique, checks, indexes, rls, force)
		}
		wantNotNull := []string{"delete_root", "deleted_by_id", "deleted_date", "id", "tenant_id"}
		if o.Name == "Account" || o.Name == "Contact" {
			wantNotNull = append(wantNotNull, "is_person_account")
			sort.Strings(wantNotNull)
		}
		if !reflect.DeepEqual(notNull, wantNotNull) {
			t.Fatalf("%s bin NOT NULL columns %v", o.Name, notNull)
		}
		if e = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
			cols, e := LiveColumns(ctx, tx, o)
			if e != nil {
				return e
			}
			if len(cols) != len(live) || cols[0] != "tenant_id" || cols[1] != "id" {
				t.Fatalf("%s live columns %v", o.Name, cols)
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
	if recyclable < 16 {
		t.Fatalf("only %d recyclable objects", recyclable)
	}
	if e = DeleteObject(ctx, p, tenant, "Project__c"); e != nil {
		t.Fatal(e)
	}
	var gone bool
	if e = p.QueryRow(ctx, "SELECT to_regclass($1) IS NULL", BinTableSQL(project)).Scan(&gone); e != nil || !gone {
		t.Fatalf("bin table survived its object: %v %v", gone, e)
	}
}

func TestAuditFieldsOnEveryRecordObject(t *testing.T) {
	const tenant = "audit"
	p := lifecyclePool(t, tenant)
	if _, e := CreateObject(t.Context(), p, tenant, ObjectInput{Name: "Audited__c", Label: "Audited", PluralLabel: "Auditeds"}); e != nil {
		t.Fatal(e)
	}
	names := []string{"CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById", "SystemModstamp", "IsDeleted"}
	if got := AuditFields(); len(got) != len(names) {
		t.Fatalf("AuditFields() = %d fields", len(got))
	}
	// Setup objects keep exactly their own definitions (RecordType has its
	// own audit fields).
	own := map[string]bool{}
	for _, o := range SetupObjects() {
		for _, f := range o.Fields {
			own[o.Name+"."+f.Name] = true
		}
	}
	custom := false
	for _, o := range lifecycleSnapshot(t, p, tenant).Objects {
		custom = custom || o.Name == "Audited__c"
		live := map[string]bool{}
		for _, c := range physicalColumns(t, p, o.TableSQL()) {
			live[c.Name] = true
		}
		for _, name := range names {
			var f *Field
			for i := range o.Fields {
				if o.Fields[i].Name == name {
					f = &o.Fields[i]
				}
			}
			if !Recyclable(o) {
				if f != nil && !own[o.Name+"."+name] {
					t.Fatalf("setup object %s has %s", o.Name, name)
				}
				continue
			}
			if f == nil {
				t.Fatalf("%s lacks %s", o.Name, name)
			}
			if f.Createable || f.Updateable || !f.Filterable || !f.Sortable || f.Nillable || !f.DefaultedOnCreate || !live[f.Column] {
				t.Fatalf("%s.%s flags %+v", o.Name, name, *f)
			}
			if name == "CreatedById" || name == "LastModifiedById" {
				rel := name[:len(name)-2]
				if !reflect.DeepEqual(f.ReferenceTo, []string{"User"}) || f.RelationshipName == nil || *f.RelationshipName != rel || f.Length != 18 {
					t.Fatalf("%s.%s reference %+v", o.Name, name, *f)
				}
			}
		}
	}
	if !custom {
		t.Fatal("custom object not loaded")
	}
}

func TestDescribeLifecycleFlags(t *testing.T) {
	const tenant = "flags"
	p := lifecyclePool(t, tenant)
	if _, e := CreateObject(t.Context(), p, tenant, ObjectInput{Name: "Flagged__c", Label: "Flagged", PluralLabel: "Flaggeds"}); e != nil {
		t.Fatal(e)
	}
	s := lifecycleSnapshot(t, p, tenant)
	for name, want := range map[string]bool{"Account": true, "Flagged__c": true, "User": false} {
		o, e := s.Object(name)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := json.Marshal(o)
		if e != nil {
			t.Fatal(e)
		}
		var d map[string]any
		if e = json.Unmarshal(raw, &d); e != nil {
			t.Fatal(e)
		}
		if d["undeletable"] != want || d["replicateable"] != want {
			t.Fatalf("%s undeletable=%v replicateable=%v, want %v", name, d["undeletable"], d["replicateable"], want)
		}
	}
}

func TestAccountChildrenCascade(t *testing.T) {
	const tenant = "cascade"
	p := lifecyclePool(t, tenant)
	s := lifecycleSnapshot(t, p, tenant)
	for _, object := range []string{"Contact", "Opportunity"} {
		f, e := s.Field(object, "AccountId")
		if e != nil {
			t.Fatal(e)
		}
		if f.Options.DeleteBehavior != "Cascade" || !f.CascadeDelete || f.RestrictedDelete {
			t.Fatalf("%s.AccountId %+v", object, f)
		}
		o, _ := s.Object(object)
		var action string
		if e = p.QueryRow(context.Background(), `SELECT string_agg(confdeltype::text,',') FROM pg_constraint WHERE conrelid=$1::regclass AND contype='f' AND confrelid='public.accounts'::regclass AND conkey=ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid=$1::regclass AND attname='tenant_id'),(SELECT attnum FROM pg_attribute WHERE attrelid=$1::regclass AND attname='account_id')]::smallint[]`, o.TableSQL()).Scan(&action); e != nil {
			t.Fatal(e)
		}
		if action != "c" {
			t.Fatalf("%s account foreign key action %q, want cascade", object, action)
		}
	}
}
