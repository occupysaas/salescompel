package migration

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// Plan 52 storage: the email tables and their bin twins are secured like
// tasks, the usage counter like api_usage, Send Email follows the seeded
// profiles, and an upgraded tenant gets the seeded catalog rows.
func TestActivityEmailMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == "activity email" })
	if at < 0 || manifest()[at].entry.Version != 31 {
		t.Fatal("migration 31 is not activity email")
	}
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('email-old')")
	if err := up(ctx, p, manifest()[:at]); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	same := func(rel, like string) {
		t.Helper()
		var match bool
		err := p.QueryRow(ctx, `SELECT r.relrowsecurity AND r.relforcerowsecurity AND r.relowner=c.relowner AND r.relacl=c.relacl
 FROM pg_class r, pg_class c WHERE r.oid=$1::regclass AND c.oid=$2::regclass`, rel, like).Scan(&match)
		if err != nil || !match {
			t.Errorf("%s RLS, owner and grants differ from %s (%v)", rel, like, err)
		}
	}
	for _, table := range []string{"email_messages", "email_message_relations"} {
		for _, schema := range []string{"public", "sc_bin"} {
			same(schema+"."+table, schema+".tasks")
		}
		assertBinColumns(t, p, "public."+table, "sc_bin."+table)
	}
	same("sc_setup.email_usage", "sc_setup.api_usage")
	for _, index := range [][2]string{{"email_messages", "activity_id"}, {"email_messages", "related_to_id"}, {"email_message_relations", "email_message_id"}, {"email_message_relations", "relation_id"}} {
		var indexed bool
		err := p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_indexes WHERE schemaname='public' AND tablename=$1 AND indexdef LIKE '% (tenant_id, '||$2||')')`, index[0], index[1]).Scan(&indexed)
		if err != nil || !indexed {
			t.Errorf("%s.%s not indexed (%v)", index[0], index[1], err)
		}
	}
	var pk string
	if err := p.QueryRow(ctx, "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='sc_setup.email_usage'::regclass AND contype='p'").Scan(&pk); err != nil || pk != "PRIMARY KEY (tenant_id, day)" {
		t.Errorf("email_usage key %q (%v)", pk, err)
	}
	for _, bad := range []string{
		"UPDATE sc_catalog.settings SET daily_single_emails=0 WHERE tenant_id='email-old'",
		"INSERT INTO sc_setup.email_usage(tenant_id,day) VALUES('email-old','2027-01-01')",
	} {
		if _, err := p.Exec(ctx, bad); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
	var unset bool
	if err := p.QueryRow(ctx, "SELECT daily_single_emails IS NULL FROM sc_catalog.settings WHERE tenant_id='email-old'").Scan(&unset); err != nil || !unset {
		t.Errorf("daily_single_emails unset %t (%v)", unset, err)
	}
	for profile, want := range map[string]bool{"System Administrator": true, "Standard User": true, "Read Only": false, "Minimum Access": false} {
		var got bool
		err := p.QueryRow(ctx, `SELECT s.permissions_email_single FROM sc_setup.profiles pr JOIN sc_setup.permission_sets s
 ON s.tenant_id=pr.tenant_id AND s.id=pr.permission_set_id WHERE pr.tenant_id='email-old' AND pr.name=$1`, profile).Scan(&got)
		if err != nil || got != want {
			t.Errorf("%s Send Email %t (%v)", profile, got, err)
		}
	}
	for _, o := range metadata.StandardObjects() {
		if !metadata.IsEmailObject(o.Name) {
			continue
		}
		var want []string
		for _, f := range o.Fields {
			want = append(want, f.Name)
		}
		rows, err := p.Query(ctx, `SELECT f.api_name FROM sc_catalog.fields f JOIN sc_catalog.objects ob ON ob.tenant_id=f.tenant_id AND ob.id=f.object_id
 WHERE f.tenant_id='email-old' AND ob.api_name=$1 ORDER BY f.ordinal`, o.Name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s upgraded fields %v, want %v (%v)", o.Name, got, want, err)
		}
	}
}
