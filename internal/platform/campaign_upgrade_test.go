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
	for name, query := range map[string]string{
		"layouts":       `SELECT o.api_name,l.name,l.body FROM sc_setup.layouts l JOIN sc_catalog.objects o USING(tenant_id) WHERE l.object_id=o.id AND l.tenant_id=$1 AND o.api_name IN ('Campaign','Contact','Lead','Opportunity','Task','Event','Note')`,
		"list views":    `SELECT developer_name,l.label,visibility,builtin,filter_scope,filters,columns,sort_field,sort_direction FROM sc_ui.list_views l JOIN sc_catalog.objects o USING(tenant_id) WHERE l.object_id=o.id AND l.tenant_id=$1 AND o.api_name IN ('Campaign','Task','Event','Note')`,
		"sharing":       `SELECT o.api_name,internal_access FROM sc_sharing.object_settings s JOIN sc_catalog.objects o USING(tenant_id) WHERE s.object_id=o.id AND s.tenant_id=$1 AND o.api_name IN ('Campaign','Task','Event','Note')`,
		"object grants": `SELECT p.name,to_jsonb(g)-'tenant_id'-'id'-'parent_id' AS grant FROM sc_setup.object_permissions g JOIN sc_setup.profiles p ON p.tenant_id=g.tenant_id AND p.permission_set_id=g.parent_id WHERE g.tenant_id=$1 AND (g.sobject_type LIKE 'Campaign%' OR g.sobject_type IN ('Task','Event','Note'))`,
		"field grants":  `SELECT p.name,to_jsonb(g)-'tenant_id'-'id'-'parent_id' AS grant FROM sc_setup.field_permissions g JOIN sc_setup.profiles p ON p.tenant_id=g.tenant_id AND p.permission_set_id=g.parent_id WHERE g.tenant_id=$1 AND (g.sobject_type LIKE 'Campaign%' OR g.sobject_type IN ('Task','Event','Note') OR g.field='Opportunity.CampaignId')`,
	} {
		var old string
		for _, tenant := range []string{"first", newTenant.Tenant} {
			var got string
			if err := db.QueryRow(t.Context(), "SELECT jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r))::text FROM ("+query+") r", tenant).Scan(&got); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if old != "" && old != got {
				t.Errorf("%s differs on upgrade: %s vs %s", name, old, got)
			}
			old = got
		}
	}

	for _, object := range []string{"Campaign", "CampaignMember", "CampaignMemberStatus", "Opportunity", "Task", "Event", "Note"} {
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
