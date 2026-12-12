package migration

import "testing"

func TestActivitiesMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:23]); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"tasks", "events", "notes"} {
		t.Run(table, func(t *testing.T) {
			for _, schema := range []string{"public", "sc_bin"} {
				rel := schema + "." + table
				var secured bool
				err := p.QueryRow(ctx, `SELECT r.relrowsecurity AND r.relforcerowsecurity AND r.relowner=c.relowner AND r.relacl=c.relacl
 FROM pg_class r, pg_class c WHERE r.oid=$1::regclass AND c.oid=$2::regclass`, rel, schema+".campaigns").Scan(&secured)
				if err != nil || !secured {
					t.Fatalf("%s RLS, owner and campaign grants: match=%t err=%v", rel, secured, err)
				}
			}
			assertBinColumns(t, p, "public."+table, "sc_bin."+table)
			links := []string{"who_id", "what_id", "account_id"}
			if table == "notes" {
				links = []string{"parent_id"}
			}
			for _, link := range links {
				var indexed, hasFK bool
				err := p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_indexes WHERE schemaname='public' AND tablename=$1 AND indexdef LIKE '% (tenant_id, '||$2||')'),
 EXISTS(SELECT FROM pg_constraint c JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey)
 WHERE c.contype='f' AND c.conrelid=to_regclass('public.'||$1) AND a.attname=$2)`, table, link).Scan(&indexed, &hasFK)
				if err != nil || !indexed || hasFK {
					t.Errorf("%s.%s indexed=%t foreign key=%t err=%v", table, link, indexed, hasFK, err)
				}
			}
		})
	}
}
