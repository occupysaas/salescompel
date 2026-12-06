package platform

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
)

func TestCampaignCatalogUpgradeMatchesNewTenant(t *testing.T) {
	url, db := migrationDB(t)
	seedLegacy(t, db)
	store, err := Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	newTenant, _ := principals(t, store)
	for _, object := range []string{"Campaign", "CampaignMember", "CampaignMemberStatus", "Opportunity"} {
		var before string
		for _, tenant := range []string{"first", newTenant.Tenant} {
			err := store.tenantTx(t.Context(), tenant, func(_ pgx.Tx, s metadata.Snapshot) error {
				d, err := records.Describe(Principal{Tenant: tenant, Catalog: &s, Perms: policytest.Admin()}, object)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(d)
				if before == "" {
					before = string(raw)
				} else if before != string(raw) {
					t.Errorf("%s describe differs on upgrade", object)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCampaignTablesTenantIsolation(t *testing.T) {
	store := testStore(t)
	a, b := principals(t, store)
	for _, p := range []Principal{a, b} {
		for _, sql := range []string{
			"INSERT INTO campaigns(tenant_id,id,name) VALUES($1,'701000000000001AAA','Campaign')",
			"INSERT INTO campaign_member_statuses(tenant_id,id,campaign_id,label) VALUES($1,'01Y000000000001AAA','701000000000001AAA','Sent')",
			"INSERT INTO contacts(tenant_id,id,last_name) VALUES($1,'003000000000001AAA','Person')",
			"INSERT INTO campaign_members(tenant_id,id,campaign_id,contact_id) VALUES($1,'00v000000000001AAA','701000000000001AAA','003000000000001AAA')",
		} {
			if _, err := store.pool.Exec(t.Context(), sql, p.Tenant); err != nil {
				t.Fatal(err)
			}
		}
	}
	db, err := pgx.Connect(t.Context(), limitedURLs(t)[0])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(t.Context())
	sqlDo(t, db, "SELECT set_config('salescompel.tenant_id',$1,false)", a.Tenant)
	for _, table := range []string{"campaigns", "campaign_members", "campaign_member_statuses"} {
		var count int
		var tenant string
		if err := db.QueryRow(t.Context(), "SELECT count(*),min(tenant_id) FROM "+table).Scan(&count, &tenant); err != nil || count != 1 || tenant != a.Tenant {
			t.Fatalf("%s: rows %d tenant %s err %v", table, count, tenant, err)
		}
	}
}
