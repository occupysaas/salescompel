package migration

import "testing"

func TestFlowCallsMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"sc_flow.interview_failures", "sc_flow.email_outbox", "sc_flow.settings"} {
		var ok bool
		err := p.QueryRow(ctx, `SELECT relrowsecurity AND relforcerowsecurity AND pg_get_userbyid(relowner)='salescompel_owner' AND
 (SELECT bool_and(has_table_privilege('salescompel_records',oid,priv)) FROM unnest(ARRAY['SELECT','INSERT','UPDATE','DELETE']) priv)
 FROM pg_class WHERE oid=$1::regclass`, table).Scan(&ok)
		if err != nil || !ok {
			t.Fatal(table, ok, err)
		}
	}
}
