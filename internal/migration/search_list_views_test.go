package migration

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func TestSearchListViewsUpgrade(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('search-old'),('search-other')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:11]); e != nil {
		t.Fatal(e)
	}
	// A pre-existing custom object must receive the flag, too.
	if _, e := p.Exec(ctx, `INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) VALUES('custom','search-old','Old__c','Old','Olds',false,'sc_records','old_custom','a00')`); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, `INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA','search-old','IndependentAdmin','System Administrator')`); e != nil {
		t.Fatal(e)
	}
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	seedTenant(t, p, "search-new")
	var unrelatedGrant bool
	if e := p.QueryRow(ctx, "SELECT permissions_manage_public_list_views FROM sc_setup.permission_sets WHERE tenant_id='search-old' AND name='IndependentAdmin'").Scan(&unrelatedGrant); e != nil || unrelatedGrant {
		t.Fatal("unrelated set must retain false", unrelatedGrant, e)
	}
	for _, tenant := range []string{"search-old", "search-new"} {
		if e := inTenant(p, tenant, func(tx pgx.Tx) error {
			s, e := metadata.Load(ctx, tx, tenant)
			if e != nil {
				return e
			}
			for _, o := range s.Objects {
				want := !o.Standard || o.Name == "Account" || o.Name == "Contact" || o.Name == "Opportunity" || o.Name == "Lead" || o.Name == "Product2" || o.Name == "Pricebook2" || o.Name == "Campaign" || o.Name == "Quote" || o.Name == "Task" || o.Name == "Event" || o.Name == "Note"
				if o.Searchable != want {
					t.Errorf("%s %s searchable=%v want %v", tenant, o.Name, o.Searchable, want)
				}
			}
			for _, profile := range []string{"System Administrator", "Standard User", "Read Only", "Minimum Access"} {
				var grant bool
				if e := tx.QueryRow(ctx, `SELECT s.permissions_manage_public_list_views FROM sc_setup.profiles p JOIN sc_setup.permission_sets s ON s.tenant_id=p.tenant_id AND s.id=p.permission_set_id AND s.profile_id=p.id AND s.is_owned_by_profile WHERE p.tenant_id=$1 AND p.name=$2`, tenant, profile).Scan(&grant); e != nil {
					return e
				}
				if grant != (profile == "System Administrator") {
					t.Errorf("%s %s grant=%v", tenant, profile, grant)
				}
			}
			for _, role := range []string{"admin", "restricted"} {
				perms, _, e := policy.RoleProfilePermissions(ctx, tx, tenant, role)
				if e != nil {
					return e
				}
				if perms.System().ManagePublicListViews != (role == "admin") {
					t.Errorf("%s %s loaded permission", tenant, role)
				}
			}
			for _, o := range metadata.SetupObjects() {
				if o.Name != "Profile" && o.Name != "PermissionSet" {
					continue
				}
				for _, want := range o.Fields {
					if want.Name != "PermissionsManagePublicListViews" {
						continue
					}
					var raw []byte
					if e := tx.QueryRow(ctx, `SELECT f.definition FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name=$2 AND f.api_name=$3`, tenant, o.Name, want.Name).Scan(&raw); e != nil {
						return e
					}
					got, e := metadata.DecodeDefinition(raw)
					if e != nil {
						return e
					}
					a, _ := json.Marshal(got)
					b, _ := json.Marshal(want)
					if !reflect.DeepEqual(a, b) {
						t.Errorf("%s %s definition: %s want %s", tenant, o.Name, a, b)
					}
				}
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
	// Only each tenant's standard price book is indexed by the migrations (Plan 39).
	tag, e := p.Exec(ctx, "DELETE FROM sc_search.field_terms t USING public.pricebooks b WHERE b.tenant_id=t.tenant_id AND b.id=t.record_id AND b.is_standard")
	if e != nil || tag.RowsAffected() != 3 {
		t.Fatal("standard price books indexed", tag, e)
	}
	tables := []string{"sc_search.field_terms", "sc_search.backfill", "sc_ui.list_views", "sc_ui.recent_views"}
	inserts := []string{
		`INSERT INTO sc_search.field_terms VALUES($1,'obj','001000000000001AAA','field','name',to_tsvector('simple','needle'))`,
		`INSERT INTO sc_search.backfill VALUES($1,now())`,
		`INSERT INTO sc_ui.list_views(tenant_id,id,object_id,developer_name,label,visibility,filter_scope,filters,columns,sort_field,sort_direction) VALUES($1,'00B000000000001AAA','obj','AllTest','All Test','Everyone','Everything','[]','["Name"]','Name','ASC')`,
		`INSERT INTO sc_ui.recent_views VALUES($1,'005000000000001AAA','obj','001000000000001AAA',now())`,
	}
	for i, table := range tables {
		var rls, force, grants bool
		e := p.QueryRow(ctx, `SELECT relrowsecurity,relforcerowsecurity,has_table_privilege('salescompel_records',oid,'SELECT,INSERT,UPDATE,DELETE') FROM pg_class WHERE oid=$1::regclass`, table).Scan(&rls, &force, &grants)
		if e != nil || !rls || !force || !grants {
			t.Fatal(table, rls, force, grants, e)
		}
		var n int
		wantInitial := 0
		if table == "sc_ui.list_views" {
			wantInitial = 34
		}
		if e = p.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); e != nil || n != wantInitial {
			t.Fatalf("%s initially %d: %v", table, n, e)
		}
		for _, tenant := range []string{"search-old", "search-other"} {
			if _, e = p.Exec(ctx, inserts[i], tenant); e != nil {
				t.Fatal(e)
			}
		}
	}
	runtime := recordsPool(t, p)
	if e := inTenant(runtime, "search-old", func(tx pgx.Tx) error {
		for i, table := range tables {
			var n, foreign int
			if e := tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE tenant_id!='search-old') FROM "+table).Scan(&n, &foreign); e != nil {
				return e
			}
			wantRows := 1
			if table == "sc_ui.list_views" {
				wantRows = 18
			}
			if n != wantRows || foreign != 0 {
				t.Errorf("%s n=%d foreign=%d", table, n, foreign)
			}
			// The runtime role can maintain its own rows but cannot delete another tenant's.
			tag, e := tx.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id='search-other'")
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 0 {
				t.Error("cross-tenant delete", table)
			}
			if _, e = tx.Exec(ctx, "UPDATE "+table+" SET tenant_id=tenant_id"); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, "DELETE FROM "+table); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, inserts[i], "search-old"); e != nil {
				return e
			}
		}
		for i, table := range tables {
			if _, e := tx.Exec(ctx, "SAVEPOINT denied_write"); e != nil {
				return e
			}
			_, e := tx.Exec(ctx, inserts[i], "search-new")
			if sqlState(e) != "42501" {
				t.Errorf("%s cross-tenant insert: %v", table, e)
			}
			if _, e := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT denied_write"); e != nil {
				return e
			}
		}
		if _, e := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','',true)"); e != nil {
			return e
		}
		for _, table := range tables {
			var n int
			if e := tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); e != nil {
				return e
			}
			if n != 0 {
				t.Errorf("%s missing tenant sees %d rows", table, n)
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
