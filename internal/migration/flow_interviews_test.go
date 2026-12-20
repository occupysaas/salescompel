package migration

import "testing"

func TestFlowInterviewsTable(t *testing.T) {
	ctx := t.Context()
	p := testPool(t)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var ok bool
	err = tx.QueryRow(ctx, `SELECT relrowsecurity AND relforcerowsecurity AND pg_get_userbyid(relowner)='salescompel_owner' AND
 (SELECT bool_and(has_table_privilege('salescompel_records',oid,priv)) FROM unnest(ARRAY['SELECT','INSERT','UPDATE','DELETE']) priv)
 FROM pg_class WHERE oid='sc_flow.interviews'::regclass`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, q := range []string{
		"INSERT INTO tenants(id) VALUES('interview-a'),('interview-b')",
		"INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES('interview-a','def','Example')",
		"SET LOCAL ROLE salescompel_records",
		"SELECT set_config('salescompel.tenant_id','interview-a',true)",
		`INSERT INTO sc_flow.interviews(tenant_id,id,definition_id,version_id,user_id,status,request_id,created_at,updated_at)
 VALUES('interview-a','interview','def','ver','user','running','request',now(),now())`,
		`INSERT INTO sc_flow.interview_failures(tenant_id,id,definition_id,version_id,version_number,flow_name,element,element_kind,code,message,source,run_as,interview_guid,failed_at)
 VALUES('interview-a','failure','def','ver',1,'Example','S1','screens','ERROR','message','screen','user','guid',now())`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		tenant string
		count  int
	}{{"interview-a", 1}, {"interview-b", 0}} {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tc.tenant); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM sc_flow.interviews").Scan(&count); err != nil || count != tc.count {
			t.Fatal(tc.tenant, count, err)
		}
	}
}
