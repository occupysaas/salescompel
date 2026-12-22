package load

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

func TestWrittenAtFollowsLoadWrites(t *testing.T) {
	tt := newTestTenant(t)
	child, parent := sfID("001000000000Wa1"), sfID("001000000000Wa2")
	campaign, opportunity := sfID("701000000000Wa1"), sfID("006000000000Wa1")
	doc, first, second := sfID("069000000000Wa1"), sfID("068000000000Wa1"), sfID("068000000000Wa2")
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv":     "Id,Name,ParentId\n" + child + ",Child," + parent + "\n" + parent + ",Parent,\n",
		"Campaign.csv":    "Id,Name\n" + campaign + ",Drive\n",
		"Opportunity.csv": "Id,Name,StageName,CloseDate,CampaignId\n" + opportunity + ",Deal,Qualify,2030-12-31," + campaign + "\n",
		"ContentVersion.csv": "Id,ContentDocumentId,VersionNumber,Title,ContentUrl\n" +
			first + "," + doc + ",1,Site,https://example.invalid/a\n" +
			second + "," + doc + ",2,Site,https://example.invalid/b\n",
	})
	l := tt.runLoader(in, Options{Chunk: 1}) // Each version commits separately.
	if res := tt.mustRun(l); res.Exit != 0 {
		t.Fatalf("load exit %d: %+v", res.Exit, res.Report)
	}
	if n := tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND parent_id IS NOT NULL"); n != 1 {
		t.Fatalf("accounts with deferred parent set: %d, want 1", n)
	}
	if n := tt.count("SELECT number_of_opportunities FROM public.campaigns WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("campaign opportunity total: %d, want 1", n)
	}
	for source, table := range map[string]string{
		child: "accounts", parent: "accounts", campaign: "campaigns", opportunity: "opportunities",
		doc: "content_documents", first: "content_versions", second: "content_versions",
	} {
		var stamp, modified time.Time
		err := tt.pool.QueryRow(tt.ctx, `SELECT m.written_at, r.system_modstamp
			FROM sc_load.id_map m JOIN public.`+table+` r ON r.tenant_id=m.tenant_id AND r.id=m.target_id
			WHERE m.tenant_id=$1 AND m.source_org=$2 AND m.source_id=$3`, tt.tenant, l.run.SourceOrg, source).Scan(&stamp, &modified)
		if err != nil {
			t.Fatal(err)
		}
		if !stamp.Equal(modified) {
			t.Errorf("%s written_at %v, want system_modstamp %v", source, stamp, modified)
		}
	}
}

func TestWrittenAtMapScope(t *testing.T) {
	tt := newTestTenant(t)
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash", sfID("00D000000000001"), tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	source, target := sfID("001000000000Wa1"), sfID("001000000000Wa2")
	m := NewIDMap(run)
	tt.inTx(func(tx pgx.Tx) {
		if err := m.Put(tt.ctx, tx, source, "Account", target); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(tt.ctx, "UPDATE sc_load.id_map SET written_at=NULL, loaded_at='2025-01-01' WHERE tenant_id=$1", tt.tenant); err != nil {
			t.Fatal(err)
		}
		for _, other := range []*IDMap{
			NewIDMap(&Run{Tenant: tt.tenant, SourceOrg: "other"}),
			NewIDMap(&Run{Tenant: "other", SourceOrg: run.SourceOrg}),
		} {
			if err := other.Touch(tt.ctx, tx, target); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok, err := m.WrittenAt(tt.ctx, tx, source); err != nil || ok {
			t.Fatalf("null stamp after unrelated touches: found=%v err=%v", ok, err)
		}
		if err := m.Touch(tt.ctx, tx, target); err != nil {
			t.Fatal(err)
		}
		var now time.Time
		if err := tx.QueryRow(tt.ctx, "SELECT now()").Scan(&now); err != nil {
			t.Fatal(err)
		}
		if stamp, ok, err := m.WrittenAt(tt.ctx, tx, source[:15]); err != nil || !ok || !stamp.Equal(now) {
			t.Fatalf("stamp %v, want %v: found=%v err=%v", stamp, now, ok, err)
		}
		if _, ok, err := m.WrittenAt(tt.ctx, tx, target); err != nil || ok {
			t.Fatalf("missing source: found=%v err=%v", ok, err)
		}
	})
	if n := tt.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1 AND loaded_at='2025-01-01'"); n != 1 {
		t.Fatal("Touch changed loaded_at")
	}
}

// Recomputing a line total can recount a Campaign after its own derived chunk.
func TestWrittenAtNestedCampaignRecount(t *testing.T) {
	tt := newTestTenant(t)
	camp, opp := sfID("701000000000Wa1"), sfID("006000000000Wa1")
	std, product, entry := sfID("01s000000000Wa1"), sfID("01t000000000Wa1"), sfID("01u000000000Wa1")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv":            "Id,Name\n" + camp + ",Drive\n",
		"Opportunity.csv":         "Id,Name,StageName,CloseDate,CampaignId,Amount\n" + opp + ",Deal,Qualify,2030-12-31," + camp + ",999\n",
		"Pricebook2.csv":          "Id,Name,IsStandard\n" + std + ",Standard,true\n",
		"Product2.csv":            "Id,Name,IsActive\n" + product + ",Widget,true\n",
		"PricebookEntry.csv":      "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n" + entry + "," + std + "," + product + ",100,true\n",
		"OpportunityLineItem.csv": "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice\n" + sfID("00k000000000Wa1") + "," + opp + "," + entry + ",2,50\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadAll(l)
	if n := tt.count(`SELECT count(*) FROM public.campaigns c JOIN sc_load.id_map m ON m.tenant_id=c.tenant_id AND m.target_id=c.id
		WHERE c.tenant_id=$1 AND c.amount_all_opportunities=100 AND m.written_at=c.system_modstamp`); n != 1 {
		t.Fatal("expected campaign stamp to follow the recomputed opportunity amount")
	}
}

func TestWrittenAtUnchangedRollup(t *testing.T) {
	tt := newTestTenant(t)
	master, detail := tt.customObject("Master__c"), tt.customObject("Detail__c")
	for _, o := range []metadata.Object{master, detail} {
		t.Cleanup(func() { tt.exec("DROP TABLE IF EXISTS " + o.TableSQL() + " CASCADE") })
	}
	for _, field := range []metadata.FieldInput{
		{Object: detail.Name, Name: "Parent__c", Label: "Parent", Type: "MasterDetail", ReferenceTo: master.Name},
		{Object: master.Name, Name: "Lines__c", Label: "Lines", Type: "RollupSummary", Summary: &metadata.Summary{Detail: detail.Name, ForeignKey: "Parent__c", Operation: "count"}},
	} {
		if _, err := metadata.CreateField(tt.ctx, tt.pool, tt.tenant, field); err != nil {
			t.Fatal(err)
		}
	}
	parent := sfID(master.Prefix + "000000000001")
	in, _ := writeCSVs(t, map[string]string{
		"Master__c.csv": "Id,Name\n" + parent + ",master\n",
		"Detail__c.csv": "Id,Name,Parent__c\n" + sfID(detail.Prefix+"000000000001") + ",detail," + parent + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	// An independent recompute leaves the loader nothing to change.
	if err := l.records.Within(tt.ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
		return ops.RecomputeDerived(tt.ctx, master.Name, []string{parent})
	}); err != nil {
		t.Fatal(err)
	}
	if err := l.runDerived(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1 AND source_id=$2 AND written_at=loaded_at", parent); n != 1 {
		t.Fatal("unchanged roll-up moved the load stamp")
	}
}
