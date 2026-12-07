package platform

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
)

func TestQuoteCatalogUpgradeMatchesNewTenant(t *testing.T) {
	url, db := migrationDB(t)
	seedLegacy(t, db)
	store, err := Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	newTenant, _ := principals(t, store)
	for name, query := range map[string]string{
		"layouts":       `SELECT o.api_name,l.name,l.body FROM sc_setup.layouts l JOIN sc_catalog.objects o USING(tenant_id) WHERE l.object_id=o.id AND l.tenant_id=$1 AND o.api_name IN ('Quote','Opportunity')`,
		"list views":    `SELECT developer_name,l.label,visibility,builtin,filter_scope,filters,columns,sort_field,sort_direction FROM sc_ui.list_views l JOIN sc_catalog.objects o USING(tenant_id) WHERE l.object_id=o.id AND l.tenant_id=$1 AND o.api_name='Quote'`,
		"object grants": `SELECT p.name,to_jsonb(g)-'tenant_id'-'id'-'parent_id' AS grant FROM sc_setup.object_permissions g JOIN sc_setup.profiles p ON p.tenant_id=g.tenant_id AND p.permission_set_id=g.parent_id WHERE g.tenant_id=$1 AND g.sobject_type LIKE 'Quote%'`,
		"field grants":  `SELECT p.name,to_jsonb(g)-'tenant_id'-'id'-'parent_id' AS grant FROM sc_setup.field_permissions g JOIN sc_setup.profiles p ON p.tenant_id=g.tenant_id AND p.permission_set_id=g.parent_id WHERE g.tenant_id=$1 AND (g.sobject_type LIKE 'Quote%' OR g.field='Opportunity.SyncedQuoteId')`,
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

	for _, object := range []string{"Quote", "QuoteLineItem", "Opportunity"} {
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

func TestQuoteTablesTenantIsolation(t *testing.T) {
	store := testStore(t)
	a, b := principals(t, store)
	for _, p := range []Principal{a, b} {
		for _, sql := range []string{
			"INSERT INTO opportunities(tenant_id,id,name,stage_name,close_date) VALUES($1,'006000000000001AAA','Deal','Prospecting',current_date)",
			"INSERT INTO quotes(tenant_id,id,opportunity_id,name,quote_number) VALUES($1,'0Q0000000000001CAA','006000000000001AAA','Offer','00000001')",
			"INSERT INTO products(tenant_id,id,name) VALUES($1,'01t000000000001AAA','Product')",
			"INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name,unit_price) SELECT tenant_id,'01u000000000001AAA',id,'01t000000000001AAA','Product',1 FROM pricebooks WHERE tenant_id=$1 AND is_standard",
			"INSERT INTO quote_line_items(tenant_id,id,quote_id,pricebook_entry_id,quantity,unit_price,line_number) VALUES($1,'0QL000000000001GAA','0Q0000000000001CAA','01u000000000001AAA',1,1,'00000001')",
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
	for _, table := range []string{"quotes", "quote_line_items"} {
		var count int
		var tenant string
		if err := db.QueryRow(t.Context(), "SELECT count(*),min(tenant_id) FROM "+table).Scan(&count, &tenant); err != nil || count != 1 || tenant != a.Tenant {
			t.Fatalf("%s: rows %d tenant %s err %v", table, count, tenant, err)
		}
	}
}

func TestQuoteMirrorLookupsHaveNoNamedReverseRelationship(t *testing.T) {
	catalog := metadata.Snapshot{Objects: metadata.StandardObjects()}
	for parent, child := range map[string]string{"Quote": "Opportunities", "OpportunityLineItem": "QuoteLineItems"} {
		if _, _, err := catalog.ChildRelationship(parent, child); err == nil {
			t.Errorf("%s unexpectedly exposes %s", parent, child)
		}
		for _, r := range catalog.ChildRelationships(parent) {
			if r.RelationshipName == child {
				t.Errorf("%s describe advertises %s", parent, child)
			}
		}
	}
}

func TestQuoteAdditionalAddress(t *testing.T) {
	f := newWriteFixture(t)
	opportunity := sharedOpportunity(t, f, f.user, "")
	quote := mustCreate(t, f, f.user, "Quote", map[string]any{"Name": "Additional address", "OpportunityId": opportunity, "AdditionalName": "Receiving", "AdditionalStreet": "Dock 2", "AdditionalCity": "Hartford"})
	code, body := f.do("GET", "sobjects/Quote/"+quote, "", false)
	raw, _ := json.Marshal(body)
	if code != 200 || !strings.Contains(string(raw), `"AdditionalName":"Receiving"`) || !strings.Contains(string(raw), `"street":"Dock 2"`) {
		t.Fatal(code, string(raw))
	}
}
