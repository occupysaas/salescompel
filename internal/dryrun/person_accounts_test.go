package dryrun

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
)

func personData(t *testing.T, s metadata.Snapshot) Item {
	t.Helper()
	body, err := os.ReadFile("testdata/person-accounts/Account.csv")
	if err != nil {
		t.Fatal(err)
	}
	items := ClassifyData(csvInput(map[string]string{"Account": string(body), "Contact": "Id,IsPersonAccount\n003000000000004,true\n"}), Target{Catalog: s}, false)
	var found []Item
	for _, it := range items {
		if it.Type == "PersonAccount" {
			found = append(found, it)
		} else if it.Severity == Blocker {
			t.Errorf("unexpected blocker %+v", it)
		}
	}
	if len(found) != 1 || intOr(found[0].Rows) != 2 {
		t.Fatalf("expected two person accounts, got %+v", found)
	}
	return found[0]
}

func TestDryRunPersonAccountsDisabled(t *testing.T) {
	s := accountSnapshot()
	s.Objects = append(s.Objects, metadata.Object{Name: "Contact"})
	for _, tenant := range []string{"people", ""} {
		s.Tenant = tenant
		it := personData(t, s)
		if tenant == "" {
			tenant = "<tenant>"
		}
		if it.Code != "person-accounts-disabled" || it.Severity != Blocker || it.Message != "The export has person accounts, and person accounts are not turned on. Run: salescompel person-accounts enable --tenant "+tenant {
			t.Errorf("%+v", it)
		}
	}
}

func TestDryRunPersonAccountsEnabled(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := t.Context()
	p, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	const tenant = "drypeople"
	if _, err = tx.Exec(ctx, "INSERT INTO tenants VALUES($1)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.CreateFieldTx(ctx, tx, tenant, metadata.FieldInput{Object: "Contact", Name: "Tier__c", Label: "Tier", Type: "Text", Length: 42}); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "UPDATE sc_catalog.settings SET person_accounts=true WHERE tenant_id=$1", tenant); err != nil {
		t.Fatal(err)
	}
	s, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if it := personData(t, s); it.Severity != Info || it.Classification != Supported {
		t.Errorf("%+v", it)
	}
}

func TestDryRunBusinessOnlyPersonColumns(t *testing.T) {
	in := csvInput(map[string]string{"Account": "Id,IsPersonAccount,PersonEmail,Personal__c\n001000000000001,0,,x\n"})
	missing := 0
	for _, it := range ClassifyData(in, Target{Catalog: accountSnapshot()}, false) {
		if it.Type == "PersonAccount" {
			t.Errorf("unexpected count %+v", it)
		}
		if it.Severity == Blocker {
			if it.Code != "field-absent" || it.Name != "Account.Personal__c" {
				t.Errorf("unexpected blocker %+v", it)
			}
			missing++
		}
	}
	if missing != 1 {
		t.Errorf("got %d blockers, want one missing custom field", missing)
	}
}
