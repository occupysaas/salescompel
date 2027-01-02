package platform

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestExternalServicePrivileges: the migrated External Service (Plan 105) and
// outbound message tables (Plan 98) pass the runtime privilege check for both
// logins, and the check refuses an identity grant on any of them or row-level
// security not forced or off.
func TestExternalServicePrivileges(t *testing.T) {
	owner := testStore(t)
	urls := limitedURLs(t)
	ctx := context.Background()
	groups := []string{"salescompel_records", "salescompel_identity"}
	logins := []*pgxpool.Pool{loginPool(t, urls[0]), loginPool(t, urls[1])}
	// refused runs the check on login i as runtimeTablesSafe does when a
	// runtime pool opens.
	refused := func(t *testing.T, i int) bool {
		t.Helper()
		safe, e := runtimeTablesSafe(ctx, logins[i], groups[i])
		if e != nil {
			t.Fatal(e)
		}
		return !safe
	}
	if refused(t, 0) || refused(t, 1) {
		t.Fatal("the migrated grants are refused")
	}
	type change struct {
		do, undo string
		refused  [2]bool // the records login, the identity login
	}
	var changes []change
	for _, table := range []string{"sc_setup.external_service_registrations", "sc_setup.external_service_operations",
		"sc_flow.outbound_messages", "sc_flow.outbound_deliveries"} {
		changes = append(changes,
			change{"GRANT SELECT ON " + table + " TO salescompel_identity", "REVOKE SELECT ON " + table + " FROM salescompel_identity", [2]bool{false, true}},
			change{"ALTER TABLE " + table + " NO FORCE ROW LEVEL SECURITY", "ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY", [2]bool{true, true}},
			change{"ALTER TABLE " + table + " DISABLE ROW LEVEL SECURITY", "ALTER TABLE " + table + " ENABLE ROW LEVEL SECURITY", [2]bool{true, true}},
		)
	}
	for _, c := range changes {
		t.Run(c.do, func(t *testing.T) {
			if _, e := owner.pool.Exec(ctx, c.do); e != nil {
				t.Fatal(e)
			}
			defer func() {
				if _, e := owner.pool.Exec(ctx, c.undo); e != nil {
					t.Errorf("%s: %v", c.undo, e)
				}
			}()
			if got := [2]bool{refused(t, 0), refused(t, 1)}; got != c.refused {
				t.Errorf("records and identity refused: %v, want %v", got, c.refused)
			}
		})
	}
	if refused(t, 0) || refused(t, 1) {
		t.Fatal("the migrated grants are refused after the changes were undone")
	}
}
