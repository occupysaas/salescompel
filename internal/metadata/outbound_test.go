package metadata_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A catalog names the tenant's own messages that passed their last check,
// whatever their switch says.
func TestOutboundMessageSnapshot(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	const tenant, other = "outbound", "outboundother"
	seed(t, p, tenant)
	seed(t, p, other)
	if snap := loadCatalog(t, p, tenant); snap.OutboundMessages != nil {
		t.Fatalf("a tenant without messages has %v", snap.OutboundMessages)
	}
	store := func(tenant, id, name string, sending bool, runs any) {
		t.Helper()
		inTenant(t, p, tenant, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx, "INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending,runs) VALUES($1,$2,'Account',$3,$4,$5)",
				tenant, id, name, sending, runs); err != nil {
				t.Fatal(name, err)
			}
		})
	}
	store(tenant, "04k000000000001AAA", "Sent", true, true)
	store(tenant, "04k000000000002AAA", "Off", false, true)
	store(tenant, "04k000000000003AAA", "Broken", true, false)
	store(tenant, "04k000000000004AAA", "Unchecked", true, nil)
	store(tenant, "04k000000000006AAA", "Orphan", true, true)
	store(other, "04k000000000005AAA", "Theirs", true, true)
	// Names match in any case. Only the orphan has no definition.
	for owner, names := range map[string][]string{tenant: {"sENT", "Off", "Broken", "Unchecked"}, other: {"Theirs", "Orphan"}} {
		inTenant(t, p, owner, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx, `INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source)
 SELECT $1,'aCCOUNT','OutboundMessage',n,'{}','' FROM unnest($2::text[]) n`, owner, names); err != nil {
				t.Fatal(err)
			}
		})
	}
	snap := loadCatalog(t, p, tenant)
	for _, c := range []struct{ object, name, want string }{
		{"Account", "Sent", "Sent"},
		{"aCCOUNT", "sENT", "Sent"},
		{"Account", "Off", "Off"},
		{"Account", "Broken", ""},
		{"Account", "Unchecked", ""},
		{"Account", "Theirs", ""},
		{"Account", "Orphan", ""},
		{"Contact", "Sent", ""},
	} {
		if got, ok := snap.OutboundMessage(c.object, c.name); got != c.want || ok != (c.want != "") {
			t.Errorf("%s.%s: %q %t, want %q", c.object, c.name, got, ok, c.want)
		}
	}
	if n := len(snap.OutboundMessages["account"]); n != 2 || len(snap.OutboundMessages) != 1 {
		t.Errorf("the catalog holds %v", snap.OutboundMessages)
	}
}
