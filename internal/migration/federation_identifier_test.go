package migration

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestFederationIdentifierMigration: a tenant from before the migration
// describes User as one seeded after it does (Plan 124).
func TestFederationIdentifierMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == "federation identifier" })
	if at < 0 {
		t.Fatal("no federation identifier migration in the manifest")
	}
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded')")
	if err := up(ctx, p, manifest()[:at]); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "fresh")
	fields := func(tenant string) string {
		t.Helper()
		rows, err := p.Query(ctx, `SELECT f.ordinal||' '||f.api_name||' '||coalesce(f.physical_column,'')||' '||f.definition::text FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id
			WHERE f.tenant_id=$1 AND o.api_name='User' ORDER BY f.ordinal`, tenant)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, "\n")
	}
	upgraded, fresh := fields("upgraded"), fields("fresh")
	if upgraded != fresh || !strings.Contains(fresh, " FederationIdentifier federation_identifier ") {
		t.Fatalf("User fields\nupgraded %s\nfresh    %s", upgraded, fresh)
	}
}
