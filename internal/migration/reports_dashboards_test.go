package migration

import (
	"context"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// spec: fld-01, fld-03
func TestReportsDashboardsUpgrade(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('reports-old'),('reports-other')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:13]); e != nil {
		t.Fatal(e)
	}
	// A custom set with an administrator label must not gain profile defaults.
	if _, e := p.Exec(ctx, `INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA','reports-old','IndependentAdmin','System Administrator')`); e != nil {
		t.Fatal(e)
	}
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	var version int
	if e := p.QueryRow(ctx, "SELECT max(version) FROM sc_control.schema_migrations").Scan(&version); e != nil || version != int(manifest()[len(manifest())-1].entry.Version) {
		t.Fatalf("upgrade version=%d: %v", version, e)
	}
	seedTenant(t, p, "reports-new")
	names := []string{"RunReports", "CreateCustomizeReports", "CreateCustomizeDashboards", "ManageReportsInPubFolders", "ManageDashbdsInPubFolders"}
	columns := `permissions_run_reports,permissions_create_customize_reports,permissions_create_customize_dashboards,permissions_manage_reports_in_pub_folders,permissions_manage_dashbds_in_pub_folders`
	for _, tenant := range []string{"reports-old", "reports-new"} {
		if tenant == "reports-new" {
			if _, e := p.Exec(ctx, `INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA',$1,'IndependentAdmin','System Administrator')`, tenant); e != nil {
				t.Fatal(e)
			}
		}
		if e := inTenant(p, tenant, func(tx pgx.Tx) error {
			defaults := map[string][5]bool{
				"System Administrator": {true, true, true, true, true},
				"Standard User":        {true, true, false, false, false},
				"Read Only":            {true, false, false, false, false},
				"Minimum Access":       {},
			}
			for profile, want := range defaults {
				var got [5]bool
				e := tx.QueryRow(ctx, `SELECT `+columns+` FROM sc_setup.profiles p JOIN sc_setup.permission_sets s ON s.tenant_id=p.tenant_id AND s.id=p.permission_set_id AND s.profile_id=p.id AND s.is_owned_by_profile WHERE p.tenant_id=$1 AND p.name=$2`, tenant, profile).Scan(&got[0], &got[1], &got[2], &got[3], &got[4])
				if e != nil {
					return e
				}
				if got != want {
					t.Errorf("%s %s defaults=%v want %v", tenant, profile, got, want)
				}
			}
			var custom [5]bool
			if e := tx.QueryRow(ctx, `SELECT `+columns+` FROM sc_setup.permission_sets WHERE tenant_id=$1 AND name='IndependentAdmin'`, tenant).Scan(&custom[0], &custom[1], &custom[2], &custom[3], &custom[4]); e != nil {
				return e
			}
			if custom != [5]bool{} {
				t.Errorf("%s custom permissions=%v", tenant, custom)
			}
			for role, profile := range map[string]string{"admin": "System Administrator", "restricted": "Standard User"} {
				perms, _, e := policy.RoleProfilePermissions(ctx, tx, tenant, role)
				if e != nil {
					return e
				}
				got := reflect.ValueOf(perms.System())
				for i, name := range names {
					f := got.FieldByName(name)
					if !f.IsValid() || f.Bool() != defaults[profile][i] {
						t.Errorf("%s %s loaded %s", tenant, role, name)
					}
				}
			}
			// Upgrade metadata must match fresh seeding, including writable flags.
			for _, object := range metadata.SetupObjects() {
				if object.Name != "Profile" && object.Name != "PermissionSet" {
					continue
				}
				for _, name := range names {
					var raw []byte
					var column string
					if e := tx.QueryRow(ctx, `SELECT f.definition,f.physical_column FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name=$2 AND f.api_name=$3`, tenant, object.Name, "Permissions"+name).Scan(&raw, &column); e != nil {
						return e
					}
					got, e := metadata.DecodeDefinition(raw)
					if e != nil {
						return e
					}
					got.Column = column
					found := false
					for _, want := range object.Fields {
						if want.Name == "Permissions"+name {
							found = true
							if !reflect.DeepEqual(got, want) {
								t.Errorf("%s %s %s definition=%+v want %+v", tenant, object.Name, name, got, want)
							}
						}
					}
					if !found {
						t.Errorf("%s missing seeded definition", name)
					}
				}
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
	tables := []string{"sc_ui.reports", "sc_ui.dashboards", "sc_ui.dashboard_reports", "sc_ui.report_objects"}
	inserts := []string{
		`INSERT INTO sc_ui.reports(tenant_id,id,developer_name,label,object_id,format,definition,folder,owner_user_id) VALUES($1,'00O000000000001AAA','Test','Test','obj','Tabular','{}','Private','005000000000001AAA')`,
		`INSERT INTO sc_ui.dashboards(tenant_id,id,developer_name,label,components,folder,owner_user_id) VALUES($1,'01Z000000000001AAA','Test','Test','[]','Public','005000000000001AAA')`,
		`INSERT INTO sc_ui.dashboard_reports VALUES($1,'01Z000000000001AAA','00O000000000001AAA')`,
		`INSERT INTO sc_ui.report_objects VALUES($1,'00O000000000001AAA','obj')`,
	}
	for i, table := range tables {
		var rls, force, grants bool
		e := p.QueryRow(ctx, `SELECT relrowsecurity,relforcerowsecurity,has_table_privilege('salescompel_records',oid,'SELECT,INSERT,UPDATE,DELETE') FROM pg_class WHERE oid=$1::regclass`, table).Scan(&rls, &force, &grants)
		if e != nil || !rls || !force || !grants {
			t.Fatal(table, rls, force, grants, e)
		}
		var n int
		if e = p.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); e != nil || n != 0 {
			t.Fatalf("%s initially %d: %v", table, n, e)
		}
		for _, tenant := range []string{"reports-old", "reports-other"} {
			if _, e = p.Exec(ctx, inserts[i], tenant); e != nil {
				t.Fatal(e)
			}
		}
	}
	runtime := recordsPool(t, p)
	if e := inTenant(runtime, "reports-old", func(tx pgx.Tx) error {
		for i, table := range tables {
			var n, foreign int
			if e := tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE tenant_id!='reports-old') FROM "+table).Scan(&n, &foreign); e != nil {
				return e
			}
			if n != 1 || foreign != 0 {
				t.Errorf("%s n=%d foreign=%d", table, n, foreign)
			}
			// The runtime role can maintain its own rows but cannot delete another tenant's.
			tag, e := tx.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id='reports-other'")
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
			if _, e = tx.Exec(ctx, inserts[i], "reports-old"); e != nil {
				return e
			}
		}
		for i, table := range tables {
			if _, e := tx.Exec(ctx, "SAVEPOINT denied_write"); e != nil {
				return e
			}
			_, e := tx.Exec(ctx, inserts[i], "reports-new")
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

// spec: fld-03, fld-02
func TestReportsDashboardsStorageConstraints(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, `INSERT INTO tenants VALUES('storage-a'),('storage-b')`); e != nil {
		t.Fatal(e)
	}
	report := `INSERT INTO sc_ui.reports(tenant_id,id,developer_name,label,object_id,format,definition,folder,owner_user_id) VALUES($1,$2,$3,'Report','obj',$4,'{}',$5,'005000000000001AAA')`
	dashboard := `INSERT INTO sc_ui.dashboards(tenant_id,id,developer_name,label,components,folder,owner_user_id) VALUES($1,$2,$3,'Dashboard','[]',$4,'005000000000001AAA')`
	for _, tenant := range []string{"storage-a", "storage-b"} {
		if _, e := p.Exec(ctx, report, tenant, "00O000000000001AAA", "Same", "Summary", "Public"); e != nil {
			t.Fatal(e)
		}
		if _, e := p.Exec(ctx, dashboard, tenant, "01Z000000000001AAA", "Same", "Private"); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct {
		query string
		args  []any
		code  string
	}{
		{report, []any{"storage-a", "00O000000000002AAA", "Same", "Tabular", "Private"}, "23505"},
		{report, []any{"storage-a", "00O000000000001AAA", "Other", "Tabular", "Private"}, "23505"},
		{report, []any{"storage-a", "001000000000002AAA", "Other", "Tabular", "Private"}, "23514"},
		{report, []any{"storage-a", "00Oshort", "Other", "Tabular", "Private"}, "23514"},
		{report, []any{"storage-a", "00O000000000002AAA", "Other", "Matrix", "Private"}, "23514"},
		{report, []any{"storage-a", "00O000000000002AAA", "Other", "Tabular", "Everyone"}, "23514"},
		{dashboard, []any{"storage-a", "01Z000000000002AAA", "Same", "Public"}, "23505"},
		{dashboard, []any{"storage-a", "01Z000000000001AAA", "Other", "Public"}, "23505"},
		{dashboard, []any{"storage-a", "001000000000002AAA", "Other", "Public"}, "23514"},
		{dashboard, []any{"storage-a", "01Zshort", "Other", "Public"}, "23514"},
		{dashboard, []any{"storage-a", "01Z000000000002AAA", "Other", "Everyone"}, "23514"},
	} {
		_, e := p.Exec(ctx, tc.query, tc.args...)
		if sqlState(e) != tc.code {
			t.Errorf("args=%v error=%v want SQLSTATE %s", tc.args, e, tc.code)
		}
	}
	for _, table := range []string{"reports", "dashboards"} {
		var hasAudit bool
		if e := p.QueryRow(ctx, `SELECT created_date IS NOT NULL AND last_modified_date IS NOT NULL AND created_by_id IS NULL AND last_modified_by_id IS NULL FROM sc_ui.`+table+` WHERE tenant_id='storage-a'`).Scan(&hasAudit); e != nil || !hasAudit {
			t.Fatal(table, hasAudit, e)
		}
	}
	var lastRunNull bool
	if e := p.QueryRow(ctx, `SELECT last_run_date IS NULL FROM sc_ui.reports WHERE tenant_id='storage-a'`).Scan(&lastRunNull); e != nil || !lastRunNull {
		t.Fatal(lastRunNull, e)
	}
	for _, table := range []string{"dashboard_reports", "report_objects"} {
		var indexed bool
		column := "report_id"
		if table == "report_objects" {
			column = "object_id"
		}
		if e := p.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname='sc_ui' AND tablename=$1 AND indexdef LIKE $2)`, table, "% (tenant_id, "+column+")").Scan(&indexed); e != nil || !indexed {
			t.Fatal(table, "missing reverse index", e)
		}
	}
	if _, e := p.Exec(ctx, `INSERT INTO sc_ui.dashboard_reports VALUES('storage-a','01Z000000000001AAA','00O000000000001AAA'); DELETE FROM sc_ui.reports WHERE tenant_id='storage-a'`); e != nil {
		t.Fatal(e)
	}
	var references int
	if e := p.QueryRow(ctx, `SELECT count(*) FROM sc_ui.dashboard_reports WHERE tenant_id='storage-a'`).Scan(&references); e != nil || references != 1 {
		t.Fatal("deleted report must leave dashboard reference", references, e)
	}
}
