package migration

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
)

// emailDeliverabilityAt is the manifest index of this plan's migration, so
// the tests stay right when it is renumbered at merge.
func emailDeliverabilityAt(t *testing.T) int {
	t.Helper()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == "email deliverability" })
	if at < 0 {
		t.Fatal("no email deliverability migration in the manifest")
	}
	return at
}

func emailSettings(t *testing.T, p *pgxpool.Pool, tenant string) (level, key string) {
	t.Helper()
	if err := p.QueryRow(t.Context(), "SELECT access_level,bounce_key FROM sc_flow.email_settings WHERE tenant_id=$1", tenant).Scan(&level, &key); err != nil {
		t.Fatal(tenant, err)
	}
	return level, key
}

// TestEmailDeliverabilityUpgrade: a tenant from before the migration equals
// one seeded after it, for fields, permissions and layouts (D80-02, D80-15).
func TestEmailDeliverabilityUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded'),('edited')")
	if err := up(ctx, p, manifest()[:emailDeliverabilityAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, `UPDATE sc_setup.layouts SET body=jsonb_set(body,'{relatedLists}','[]') WHERE tenant_id='edited' AND name IN ('Contact Layout','Lead Layout')`)
	layouts := func(tenant string) (out string) {
		t.Helper()
		if err := p.QueryRow(ctx, `SELECT jsonb_object_agg(name,body)::text FROM sc_setup.layouts WHERE tenant_id=$1 AND name IN ('Contact Layout','Lead Layout')`, tenant).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	edited := layouts("edited")
	if !strings.Contains(edited, "Contact Layout") || !strings.Contains(edited, "Lead Layout") {
		t.Fatalf("edited layouts %s", edited)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "fresh")
	if err := inTenant(p, "fresh", func(tx pgx.Tx) error { return layout.SeedDefaults(ctx, tx, "fresh") }); err != nil {
		t.Fatal(err)
	}

	for _, object := range []string{"Contact", "Lead"} {
		fields := func(tenant string) []string {
			t.Helper()
			rows, err := p.Query(ctx, `SELECT f.api_name||' '||coalesce(f.physical_column,'')||' '||f.definition::text FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id
 WHERE f.tenant_id=$1 AND o.api_name=$2 ORDER BY f.ordinal`, tenant, object)
			if err != nil {
				t.Fatal(err)
			}
			out, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		upgraded, fresh := fields("upgraded"), fields("fresh")
		if len(fresh) == 0 || !slices.Equal(upgraded, fresh) {
			t.Errorf("%s fields\nupgraded %s\nfresh    %s", object, strings.Join(upgraded, "\n"), strings.Join(fresh, "\n"))
		}
		for _, name := range []string{"HasOptedOutOfEmail", "EmailBouncedDate", "EmailBouncedReason"} {
			if !slices.ContainsFunc(upgraded, func(f string) bool { return strings.HasPrefix(f, name+" ") }) {
				t.Errorf("%s.%s is missing", object, name)
			}
		}
	}
	for _, profile := range []string{"System Administrator", "Standard User", "Read Only", "Minimum Access"} {
		upgraded, fresh := profileGrants(t, p, "upgraded", profile), profileGrants(t, p, "fresh", profile)
		if !reflect.DeepEqual(upgraded, fresh) {
			t.Errorf("%s grants\nupgraded %v\nfresh    %v", profile, upgraded, fresh)
		}
		granted := slices.ContainsFunc(upgraded, func(g string) bool { return strings.HasPrefix(g, "field Lead.EmailBouncedReason ") })
		if want := profile == "Standard User" || profile == "Read Only"; granted != want {
			t.Errorf("%s granted Lead.EmailBouncedReason: %v", profile, granted)
		}
	}
	for _, tenant := range []string{"upgraded", "fresh"} {
		var bodies map[string]layout.Body
		if err := json.Unmarshal([]byte(layouts(tenant)), &bodies); err != nil {
			t.Fatal(err)
		}
		for _, object := range []string{"Contact", "Lead"} {
			if got := bodies[object+" Layout"]; !reflect.DeepEqual(got, layout.DefaultBody(object)) {
				t.Errorf("%s %s layout %+v", tenant, object, got)
			}
		}
	}
	if got := layouts("edited"); got != edited {
		t.Errorf("an edited layout changed:\n%s\n%s", edited, got)
	}

	keys := map[string]bool{}
	for _, tenant := range []string{"upgraded", "edited", "fresh"} {
		level, key := emailSettings(t, p, tenant)
		if level != "all" || !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(key) || keys[key] {
			t.Errorf("%s level %q key %q (seen %v)", tenant, level, key, keys)
		}
		keys[key] = true
	}
}

// A tenant without a catalog gets its settings from the migration; seeding
// it later neither fails nor resets them (D80-02).
func TestEmailSettingsProvisionAfterUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:emailDeliverabilityAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('bare')")
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	level, key := emailSettings(t, p, "bare")
	if level != "all" {
		t.Fatalf("level %q", level)
	}
	productExec(t, p, "UPDATE sc_flow.email_settings SET access_level='none' WHERE tenant_id='bare'")
	if err := inTenant(p, "bare", func(tx pgx.Tx) error {
		seeded, err := metadata.SeedTenant(ctx, tx, "bare")
		if err == nil && !seeded {
			t.Error("the bare tenant was already seeded")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if l, k := emailSettings(t, p, "bare"); l != "none" || k != key {
		t.Fatalf("seeding changed the settings: %q, key kept %v", l, k == key)
	}
}

// A level is always chosen, never defaulted or misspelt (D80-01), and the
// queue takes list mail only with its person and list (D80-19).
func TestEmailSettingsNoDefault(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('t'),('other')")
	seedTenant(t, p, "seeded")
	productExec(t, p, "INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES('other','system','ffffffffffff')")
	for _, c := range []struct{ sql, code, constraint string }{
		{"INSERT INTO sc_flow.email_settings(tenant_id,bounce_key) VALUES('t','0123456789ab')", "23502", ""},
		{"INSERT INTO sc_flow.email_settings(tenant_id,access_level) VALUES('t','all')", "23502", ""},
		{"INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES('t','open','0123456789ab')", "23514", "email_settings_access_level_check"},
		{"INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES('t','all','0123456789AB')", "23514", "email_settings_bounce_key_check"},
		{"INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES('t','all','ffffffffffff')", "23505", "email_settings_bounce_key_key"},
		{"INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,recipients) VALUES('t','0EO000000000001AAA','list',1)", "23514", "email_outbox_list_check"},
		{"INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,recipients) VALUES('t','0EO000000000001AAA','other',1)", "23514", "email_outbox_kind_check"},
		{"UPDATE sc_catalog.settings SET daily_mass_emails=0 WHERE tenant_id='seeded'", "23514", "settings_daily_mass_emails_check"},
	} {
		_, err := p.Exec(ctx, c.sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != c.code || pg.ConstraintName != c.constraint {
			t.Errorf("%s: %v, want %s %s", c.sql, err, c.code, c.constraint)
		}
	}
	productExec(t, p, "INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,recipients,person_id,list_email_id) VALUES('t','0EO000000000001AAA','list',1,'003000000000001AAA','000000000000001AAA')")
	productExec(t, p, "INSERT INTO sc_setup.email_usage(tenant_id,day,used) VALUES('t','2027-01-01',3)")
	var mass int
	if err := p.QueryRow(ctx, "SELECT mass_used FROM sc_setup.email_usage WHERE tenant_id='t'").Scan(&mass); err != nil || mass != 0 {
		t.Errorf("mass_used %d (%v)", mass, err)
	}
}

// Each new table is closed to other tenants, also for the records login.
func TestEmailDeliverabilityIsolation(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('a'),('b')")
	tables := []struct{ name, insert string }{
		{"email_settings", "(tenant_id,access_level,bounce_key) VALUES($1,'all',CASE $1 WHEN 'a' THEN 'aaaaaaaaaaaa' ELSE 'bbbbbbbbbbbb' END)"},
		{"email_bounce_tokens", "(tenant_id,token_hash,person_id,address) VALUES($1,sha256('x'),'003000000000001AAA','x@example.invalid')"},
		{"list_emails", "(tenant_id,id,created_by,request_id,request_hash,object,template_id,charged_day) VALUES($1,'000000000000001AAA','005000000000001AAA','request1',sha256('x'),'Contact','00X000000000001AAA','2027-01-01')"},
		{"list_email_recipients", "(tenant_id,list_email_id,person_id,status,due_at) VALUES($1,'000000000000001AAA','003000000000001AAA','pending',now())"},
	}
	asRecords := func(tenant string, fn func(pgx.Tx) error) error {
		return inTenant(p, tenant, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); err != nil {
				return err
			}
			return fn(tx)
		})
	}
	for _, table := range tables {
		insert := "INSERT INTO sc_flow." + table.name + table.insert
		// The records login writes its own tenant's row.
		if err := asRecords("a", func(tx pgx.Tx) error { _, err := tx.Exec(ctx, insert, "a"); return err }); err != nil {
			t.Fatal(table.name, err)
		}
		for tenant, want := range map[string]int{"a": 1, "b": 0} {
			var n int
			if err := asRecords(tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(context.Background(), "SELECT count(*) FROM sc_flow."+table.name).Scan(&n)
			}); err != nil || n != want {
				t.Errorf("%s as %s: %d rows, want %d (%v)", table.name, tenant, n, want, err)
			}
		}
		if err := asRecords("b", func(tx pgx.Tx) error { _, err := tx.Exec(ctx, insert, "a"); return err }); sqlState(err) != "42501" {
			t.Errorf("%s: insert for another tenant: %v", table.name, err)
		}
		// Another tenant's update or delete reaches no row. Should the records
		// login lose the right to a statement, it must be refused with 42501
		// instead; which rights it has is pinned by
		// TestRuntimeRejectsUnsafeFlowTables.
		for verb, sql := range map[string]string{
			"UPDATE": "UPDATE sc_flow." + table.name + " SET tenant_id=tenant_id WHERE tenant_id='a'",
			"DELETE": "DELETE FROM sc_flow." + table.name + " WHERE tenant_id='a'",
		} {
			var allowed bool
			if err := p.QueryRow(ctx, "SELECT has_table_privilege('salescompel_records',$1::text,$2::text)", "sc_flow."+table.name, verb).Scan(&allowed); err != nil {
				t.Fatal(err)
			}
			var n int64 = -1
			err := asRecords("b", func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, sql)
				n = tag.RowsAffected()
				return err
			})
			if allowed && (err != nil || n != 0) || !allowed && sqlState(err) != "42501" {
				t.Errorf("%s: %s of another tenant's row: %d rows, %v (allowed %v)", table.name, verb, n, err, allowed)
			}
		}
		var n int
		if err := asRecords("a", func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), "SELECT count(*) FROM sc_flow."+table.name).Scan(&n)
		}); err != nil || n != 1 {
			t.Errorf("%s: after the other tenant's writes %d rows, want 1 (%v)", table.name, n, err)
		}
	}
}

// The bin twins gain the columns, and a record binned before the upgrade gets
// an opt-out of false, so it can still be restored. A person account from
// before gets the opt-out of its contact, false; a business account, live or
// binned, gets false too (D80-23).
func TestPersonEmailBinColumns(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:emailDeliverabilityAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('bin')")
	for table, id := range map[string]string{"contacts": "003000000000001AAA", "leads": "00Q000000000001AAA"} {
		productExec(t, p, "INSERT INTO sc_bin."+table+"(tenant_id,id,deleted_date,deleted_by_id,delete_root) VALUES('bin','"+id+"',now(),'005000000000001AAA','"+id+"')")
	}
	productExec(t, p, `INSERT INTO public.accounts(tenant_id,id,name,is_person_account,person_contact_id) VALUES
 ('bin','001000000000001AAA','Jo Lee',true,'003000000000002AAA'),('bin','001000000000002AAA','Acme',false,NULL)`)
	productExec(t, p, `INSERT INTO sc_bin.accounts(tenant_id,id,name,is_person_account,person_contact_id,deleted_date,deleted_by_id,delete_root) VALUES
 ('bin','001000000000003AAA','Al Kim',true,'003000000000003AAA',now(),'005000000000001AAA','001000000000003AAA'),
 ('bin','001000000000004AAA','Beta',false,NULL,now(),'005000000000001AAA','001000000000004AAA')`)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"contacts", "leads"} {
		assertBinColumns(t, p, "public."+table, "sc_bin."+table)
		var optedOut *bool
		if err := p.QueryRow(ctx, "SELECT has_opted_out_of_email FROM sc_bin."+table+" WHERE tenant_id='bin'").Scan(&optedOut); err != nil || optedOut == nil || *optedOut {
			t.Errorf("%s binned before the upgrade: opt-out %v (%v)", table, optedOut, err)
		}
	}
	assertBinColumns(t, p, "public.accounts", "sc_bin.accounts")
	for id, want := range map[string]string{"001000000000001AAA": "false", "001000000000002AAA": "false", "001000000000003AAA": "false", "001000000000004AAA": "false"} {
		var got string
		err := p.QueryRow(ctx, `SELECT coalesce(person_has_opted_out_of_email::text,'null') FROM (SELECT id,person_has_opted_out_of_email FROM public.accounts
 UNION ALL SELECT id,person_has_opted_out_of_email FROM sc_bin.accounts) a WHERE id=$1`, id).Scan(&got)
		if err != nil || got != want {
			t.Errorf("account %s opt-out %s, want %s (%v)", id, got, want, err)
		}
	}
	for _, schema := range []string{"public", "sc_bin"} {
		var types string
		if err := p.QueryRow(ctx, `SELECT string_agg(column_name||' '||data_type||coalesce('('||character_maximum_length||')','')||' '||is_nullable||' '||coalesce(column_default,'-'),', ' ORDER BY column_name)
 FROM information_schema.columns WHERE table_schema=$1 AND table_name='accounts' AND column_name IN ('person_email_bounced_date','person_email_bounced_reason','person_has_opted_out_of_email')`, schema).Scan(&types); err != nil {
			t.Fatal(err)
		}
		// The live opt-out is never blank; its bin column stays nullable, as
		// the bin convention (0020) has it for the record's own columns.
		optOut := "person_has_opted_out_of_email boolean NO false"
		if schema == "sc_bin" {
			optOut = "person_has_opted_out_of_email boolean YES -"
		}
		if want := "person_email_bounced_date timestamp with time zone YES -, person_email_bounced_reason character varying(255) YES -, " + optOut; types != want {
			t.Errorf("%s.accounts: %s, want %s", schema, types, want)
		}
	}
}
