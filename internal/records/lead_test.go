package records

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy/policytest"
)

// Exercise the internal finalizer directly as well as through ConvertLead:
// the public service's early lock must not be its only repeat-conversion guard.
func TestMarkConverted(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant := fmt.Sprintf("mark-converted-%d", time.Now().UnixNano())
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	catalog, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	p := Principal{Tenant: tenant, Catalog: &catalog, Perms: policytest.Admin()}
	const lead = "00Q000000000001EAA"
	const account = "001000000000001AAA"
	const contact = "003000000000001AAA"
	for _, sql := range []string{
		"INSERT INTO public.accounts(tenant_id,id,name) VALUES($1,'" + account + "','Example')",
		"INSERT INTO public.contacts(tenant_id,id,last_name) VALUES($1,'" + contact + "','Turner')",
		"INSERT INTO public.leads(tenant_id,id,last_name,company) VALUES($1,'" + lead + "','Turner','Example')",
	} {
		if _, err = tx.Exec(ctx, sql, tenant); err != nil {
			t.Fatal(err)
		}
	}
	// A non-UTC database timezone must not change the stored conversion date.
	if _, err = tx.Exec(ctx, "SET LOCAL TIME ZONE 'Pacific/Kiritimati'"); err != nil {
		t.Fatal(err)
	}
	if err = markConverted(ctx, tx, p, lead, "Qualified", account, contact, nil); err != nil {
		t.Fatal(err)
	}
	var date string
	var null bool
	if err = tx.QueryRow(ctx, "SELECT converted_date::text,converted_opportunity_id IS NULL FROM public.leads WHERE tenant_id=$1 AND id=$2", tenant, lead).Scan(&date, &null); err != nil {
		t.Fatal(err)
	}
	if date != time.Now().UTC().Format("2006-01-02") || !null {
		t.Fatal(date, null)
	}
	api := apiError(t, markConverted(ctx, tx, p, lead, "Qualified", account, contact, nil))
	if api.Code != "CANNOT_UPDATE_CONVERTED_LEAD" || api.Message != "This lead was already converted." {
		t.Fatal(api)
	}
	var indexed bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=$2 AND terms @@ plainto_tsquery('simple','Turner'))`, tenant, lead).Scan(&indexed); err != nil {
		t.Fatal(err)
	}
	if !indexed {
		t.Fatal("converted Lead missing from search index")
	}
}
