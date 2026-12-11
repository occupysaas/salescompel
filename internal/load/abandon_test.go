package load

import (
	"fmt"
	"testing"

	"salescompel/internal/bundle"
)

// abandonInput is a self-referencing campaign (the leaf first, so its
// ParentId is deferred) and an opportunity whose Amount its line items
// recompute; extra rows make a different input.
func abandonInput(t *testing.T, extra string) (*bundle.Input, string, string) {
	t.Helper()
	leaf, root := sfID("701000000000Ab1"), sfID("701000000000Ab2")
	std, product, entry, opp := sfID("01s000000000Ab1"), sfID("01t000000000Ab1"), sfID("01u000000000Ab1"), sfID("006000000000Ab1")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv":       "Id,Name,ParentId\n" + leaf + ",Leaf," + root + "\n" + root + ",Root,\n",
		"Pricebook2.csv":     "Id,Name,IsStandard\n" + std + ",Standard,true\n",
		"Product2.csv":       "Id,Name,IsActive\n" + product + ",Widget,true\n",
		"PricebookEntry.csv": "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n" + entry + "," + std + "," + product + ",100,true\n",
		"Opportunity.csv":    "Id,Name,StageName,CloseDate,Amount\n" + opp + ",Deal,Qualify,2030-12-31,999\n",
		"OpportunityLineItem.csv": "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice\n" +
			sfID("00k000000000Ab1") + "," + opp + "," + entry + ",2,50\n" + sfID("00k000000000Ab2") + "," + opp + "," + entry + ",1,50\n",
		"Account.csv": "Id,Name\n" + extra,
	})
	return in, leaf, root
}

func (tt *testTenant) wantLeafAndAmount(parent any, amount string) {
	tt.t.Helper()
	if rows := tt.query("SELECT ParentId FROM Campaign WHERE Name='Leaf'"); len(rows) != 1 || rows[0]["ParentId"] != parent {
		tt.t.Fatalf("leaf %v, want parent %v", rows, parent)
	}
	if rows := tt.query("SELECT Amount FROM Opportunity"); len(rows) != 1 || fmt.Sprint(rows[0]["Amount"]) != amount {
		tt.t.Fatalf("opportunity %v, want amount %s", rows, amount)
	}
}

// A run abandoned between the records and derived phases hands its deferred
// work to the next run: the self lookup is set and the line totals are
// recomputed, though the new run counts those rows already loaded.
func TestAbandonedRunDeferredWorkTakenOver(t *testing.T) {
	tt := newTestTenant(t)
	inA, _, root := abandonInput(t, "")
	tt.loadThrough(tt.loader(inA, "h1", Options{}))
	tt.unlockAll()
	tt.wantLeafAndAmount(nil, "999")
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	inB, _, _ := abandonInput(t, sfID("001000000000Ab1")+",Fixed\n")
	res := tt.mustRun(tt.runLoader(inB, Options{SourceOrg: sfID("00D000000000001")}))
	if res.Exit != 0 {
		t.Fatalf("exit %d", res.Exit)
	}
	tt.wantLeafAndAmount(root, "150")
	if c := res.Report.object("records", 1, "Campaign"); c == nil || c.Already != 2 || c.Loaded != 0 {
		t.Fatalf("campaign records counts %+v", c)
	}
	if d := res.Report.Derived; d.Deferred == 0 || d.Deferred != d.Recomputed {
		t.Fatalf("derived %+v", d)
	}
}

// Work a completed run finished is never taken over: neither its own rows
// nor those of a run abandoned before it.
func TestCompletedRunNotTakenOver(t *testing.T) {
	tt := newTestTenant(t)
	inA, _, _ := abandonInput(t, "")
	tt.loadThrough(tt.loader(inA, "h1", Options{}))
	tt.unlockAll()
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	// A later run completes without doing the abandoned run's work.
	tt.exec(`INSERT INTO sc_load.runs(id,tenant_id,input_hash,source_org,acting_user,options,phase,state,created_at)
		SELECT 'run-done',$1,'h2',$2,'x','{}','complete','complete',created_at+interval '1 millisecond' FROM sc_load.runs WHERE tenant_id=$1 AND state='abandoned'`,
		tt.tenant, sfID("00D000000000001"))
	inC, _, _ := abandonInput(t, sfID("001000000000Ab2")+",Later\n")
	if res := tt.mustRun(tt.runLoader(inC, Options{SourceOrg: sfID("00D000000000001")})); res.Exit != 0 {
		t.Fatalf("exit %d", res.Exit)
	}
	tt.wantLeafAndAmount(nil, "999")
}
