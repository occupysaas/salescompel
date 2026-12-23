package migration

import (
	"slices"
	"testing"
)

func TestPersonAccountsMigration(t *testing.T) {
	ctx := t.Context()
	p := testPool(t)
	all := manifest()
	before := slices.IndexFunc(all, func(c change) bool { return c.entry.Name == "person accounts" })
	if before < 0 {
		before = len(all)
	}
	if err := up(ctx, p, all[:before]); err != nil {
		t.Fatal(err)
	}
	provision := func(id string) {
		t.Helper()
		for _, q := range []string{"INSERT INTO tenants(id) VALUES($1)", "INSERT INTO sc_catalog.settings(tenant_id) VALUES($1)"} {
			if _, err := p.Exec(ctx, q, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	provision("old")
	if _, err := p.Exec(ctx, "INSERT INTO accounts(tenant_id,id,name) VALUES('old','001000000000001AAA','Business')"); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	provision("new")

	assert := func(q string) {
		t.Helper()
		var ok bool
		if err := p.QueryRow(ctx, q).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: got %v, err %v", q, ok, err)
		}
	}
	assert("SELECT count(*)=2 AND bool_and(NOT person_accounts) FROM sc_catalog.settings WHERE tenant_id IN ('old','new')")
	assert("SELECT NOT is_person_account AND person_contact_id IS NULL FROM accounts WHERE tenant_id='old'")

	column := func(table, name, typ string, flag bool) {
		t.Helper()
		var got, def string
		var required, readable bool
		err := p.QueryRow(ctx, `SELECT format_type(a.atttypid,a.atttypmod),a.attnotnull,
 coalesce(pg_get_expr(d.adbin,d.adrelid),''),
 has_column_privilege('salescompel_records',a.attrelid,a.attnum,'SELECT')
 FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
 WHERE a.attrelid=$1::regclass AND a.attname=$2`, table, name).Scan(&got, &required, &def, &readable)
		wantDefault := ""
		if flag {
			wantDefault = "false"
		}
		if err != nil || got != typ || required != flag || def != wantDefault || !readable {
			t.Errorf("%s.%s: type=%q required=%v default=%q readable=%v err=%v, want %q required=%v default=%q and readable", table, name, got, required, def, readable, err, typ, flag, wantDefault)
		}
	}
	column("sc_catalog.settings", "person_accounts", "boolean", true)
	column("sc_setup.record_types", "is_person_type", "boolean", true)
	for _, schema := range []string{"public", "sc_bin"} {
		column(schema+".leads", "company", "character varying(255)", false)
		column(schema+".contacts", "is_person_account", "boolean", true)
		table := schema + ".accounts"
		column(table, "is_person_account", "boolean", true)
		for typ, names := range map[string][]string{
			"character varying(18)":  {"person_contact_id"},
			"character varying(255)": {"first_name", "last_name", "salutation", "person_lead_source", "person_mailing_street"},
			"character varying(80)":  {"person_email", "person_department", "person_mailing_state", "person_mailing_country"},
			"character varying(40)":  {"person_mobile_phone", "person_home_phone", "person_other_phone", "person_mailing_city"},
			"character varying(128)": {"person_title"},
			"character varying(20)":  {"person_mailing_postal_code"},
			"date":                   {"person_birthdate"},
			"boolean":                {"person_has_opted_out_of_email", "person_do_not_call"},
		} {
			for _, name := range names {
				// 0054 makes the live opt-out never blank, false by default.
				column(table, name, typ, schema == "public" && name == "person_has_opted_out_of_email")
			}
		}
	}
	assert(`SELECT indisunique AND indisvalid AND indnkeyatts=2
 AND pg_get_indexdef(indexrelid,1,true)='tenant_id'
 AND pg_get_indexdef(indexrelid,2,true)='person_contact_id'
 AND pg_get_expr(indpred,indrelid,true)='person_contact_id IS NOT NULL'
 FROM pg_index WHERE indrelid='public.accounts'::regclass AND indexrelid='public.ux_accounts_person_contact'::regclass`)
	assert(`SELECT convalidated AND contype='c' AND pg_get_expr(conbin,conrelid,true)='is_person_account = (person_contact_id IS NOT NULL)'
 FROM pg_constraint WHERE conrelid='public.accounts'::regclass AND conname='ck_accounts_person'`)
}
