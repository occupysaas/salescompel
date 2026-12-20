package migration

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
)

// TestUpgradeSkipsTenantWithoutCatalog verifies that a tenant inserted without
// a catalog (such as when creating an OAuth app before the first user) at any
// post-catalog migration does not break subsequent upgrades and can still be
// provisioned cleanly afterwards via SeedTenant and layout.SeedDefaults.
func TestUpgradeSkipsTenantWithoutCatalog(t *testing.T) {
	ctx := context.Background()
	all := manifest()
	for n := 2; n < len(all); n++ {
		n := n
		t.Run(fmt.Sprintf("added_at_schema_%d", n), func(t *testing.T) {
			p := testPool(t)
			if e := up(ctx, p, all[:1]); e != nil {
				t.Fatal(e)
			}
			// Keep a normal seeded tenant alongside the bare tenant so the test
			// also verifies upgrades still populate provisioned tenants.
			if _, e := p.Exec(ctx, "INSERT INTO tenants(id) VALUES('seeded-tenant')"); e != nil {
				t.Fatal(e)
			}
			if e := up(ctx, p, all[:n]); e != nil {
				t.Fatalf("migrate to %d: %v", n, e)
			}
			const bare = "oauth-only-tenant"
			if _, e := p.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", bare); e != nil {
				t.Fatalf("insert bare tenant at %d: %v", n, e)
			}
			if e := Up(ctx, p); e != nil {
				t.Fatalf("upgrade from %d with bare tenant: %v", n, e)
			}
			var leaked int
			if e := p.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM sc_catalog.revisions WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_catalog.objects WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_catalog.fields WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.revisions WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.profiles WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.permission_sets WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.groups WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.opportunity_stages WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.lead_statuses WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.layouts WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_setup.object_permissions WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_sharing.object_settings WHERE tenant_id=$1) +
				(SELECT count(*) FROM sc_ui.list_views WHERE tenant_id=$1) +
				(SELECT count(*) FROM public.pricebooks WHERE tenant_id=$1)`, bare).Scan(&leaked); e != nil || leaked != 0 {
				t.Fatalf("bare tenant received %d catalog/setup rows during upgrade from %d (err=%v)", leaked, n, e)
			}
			if e := inTenant(p, bare, func(tx pgx.Tx) error {
				seeded, err := metadata.SeedTenant(ctx, tx, bare)
				if err != nil {
					return err
				}
				if !seeded {
					return errors.New("expected bare tenant to be newly seeded")
				}
				return layout.SeedDefaults(ctx, tx, bare)
			}); e != nil {
				t.Fatalf("provision bare tenant after upgrade from %d: %v", n, e)
			}
		})
	}
}

func TestHistoricalMigrationChecksumsAccepted(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	legacy := map[int64]string{
		7:  "bdcc4cb24b54a61b64ce77bc36ed521427ab7300c4a436b3d54c4362d417fa8d",
		8:  "0e3af41845e4f421a789ff34994c9bd44c6a88dfe84a13c12d9efb4302e8f935",
		10: "59f09ce71f373809f37fcd1608feabbe7d2a8bb9e38cdeed13fa7eb3a60b1b21",
		11: "f0dfabbe874322c22cededcb16abe13d62ce02e585141535aeb39408fafd0c1c",
		15: "df2d454fc051b96ead56599eb5676c003362a2a1f49ae8ff415428990d84dc82",
		40: "e9e2ead52272d92e3c4511c2d2246ed8dd0d3dabbeab038b71e2d7b3d9bb940c",
	}
	for ver, sum := range legacy {
		if _, e := p.Exec(ctx, "UPDATE sc_control.schema_migrations SET checksum=$1 WHERE version=$2", sum, ver); e != nil {
			t.Fatal(e)
		}
	}
	if e := CheckHead(ctx, p); e != nil {
		t.Fatalf("CheckHead rejected pre-fix checksums: %v", e)
	}
	if e := Up(ctx, p); e != nil {
		t.Fatalf("Up rejected pre-fix checksums: %v", e)
	}
	if _, e := p.Exec(ctx, "UPDATE sc_control.schema_migrations SET checksum='tampered' WHERE version=7"); e != nil {
		t.Fatal(e)
	}
	if e := CheckHead(ctx, p); e == nil {
		t.Fatal("CheckHead accepted tampered checksum on version 7")
	}
}
