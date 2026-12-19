package migration_test

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
	"salescompel/internal/platform"
)

// Exercise startup's full privilege matrix for both runtime logins.
func TestWorkflowTablesSafe(t *testing.T) {
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"workflow_rules", "workflow_actions", "workflow_time_triggers", "workflow_action_refs"} {
		var present bool
		if err = pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "sc_setup."+table).Scan(&present); err != nil || !present {
			t.Fatal(table, err)
		}
	}
	store, err := platform.OpenRuntime(ctx, platform.StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
}
