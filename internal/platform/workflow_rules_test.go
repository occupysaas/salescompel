package platform

import "testing"

// Exercise startup's full privilege matrix for both runtime logins.
func TestWorkflowTablesSafe(t *testing.T) {
	owner := testStore(t)
	ctx := t.Context()
	for _, table := range []string{"workflow_rules", "workflow_actions", "workflow_time_triggers", "workflow_action_refs"} {
		var present bool
		if err := owner.pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "sc_setup."+table).Scan(&present); err != nil || !present {
			t.Fatal(table, err)
		}
	}
	urls := limitedURLs(t)
	store, err := OpenRuntime(ctx, StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
}
