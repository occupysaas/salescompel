package load

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// loadAll runs every phase up to and including derived.
func (tt *testTenant) loadAll(l *Loader) {
	tt.t.Helper()
	tt.loadRefs(l)
	if err := l.runDerived(tt.ctx); err != nil {
		tt.t.Fatal(err)
	}
}

func TestDerivedTotalsMatch(t *testing.T) {
	tt := newTestTenant(t)
	camp, con := sfID("701000000000Dv1"), sfID("003000000000Dv1")
	std, product, entry, opp := sfID("01s000000000Dv1"), sfID("01t000000000Dv1"), sfID("01u000000000Dv1"), sfID("006000000000Dv1")
	in, _ := writeCSVs(t, map[string]string{
		"Pricebook2.csv":           "Id,Name,IsStandard\n" + std + ",Standard,true\n",
		"Campaign.csv":             "Id,Name\n" + camp + ",Drive\n",
		"Contact.csv":              "Id,LastName\n" + con + ",Member\n",
		"CampaignMemberStatus.csv": "Id,CampaignId,Label,HasResponded,IsDefault\n" + sfID("01Y000000000Dv1") + "," + camp + ",Sent,false,true\n",
		"CampaignMember.csv":       "Id,CampaignId,ContactId,Status\n" + sfID("00v000000000Dv1") + "," + camp + "," + con + ",Sent\n",
		"Product2.csv":             "Id,Name,IsActive\n" + product + ",Widget,true\n",
		"PricebookEntry.csv":       "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n" + entry + "," + std + "," + product + ",100,true\n",
		"Opportunity.csv":          "Id,Name,StageName,CloseDate,Amount\n" + opp + ",Deal,Qualify,2030-12-31,999\n",
		"OpportunityLineItem.csv": "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice\n" +
			sfID("00k000000000Dv1") + "," + opp + "," + entry + ",2,50\n" + sfID("00k000000000Dv2") + "," + opp + "," + entry + ",1,50\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	if got := tt.query("SELECT Amount FROM Opportunity"); fmt.Sprint(got[0]["Amount"]) != "999" {
		t.Fatalf("amount changed before the derived phase: %v", got)
	}
	if err := l.runDerived(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if l.run.Phase != "derived" {
		t.Fatalf("phase %q", l.run.Phase)
	}
	// The normal path on the same data.
	target, _ := tt.mapped(l, entry)
	normal := tt.create("Opportunity", map[string]any{"Name": "Normal", "StageName": "Qualify", "CloseDate": "2030-12-31"}, false)
	tt.create("OpportunityLineItem", map[string]any{"OpportunityId": normal, "PricebookEntryId": target, "Quantity": "2", "UnitPrice": "50"}, false)
	tt.create("OpportunityLineItem", map[string]any{"OpportunityId": normal, "PricebookEntryId": target, "Quantity": "1", "UnitPrice": "50"}, false)
	amounts := map[string]string{}
	for _, r := range tt.query("SELECT Name,Amount FROM Opportunity") {
		amounts[r["Name"].(string)] = fmt.Sprint(r["Amount"])
	}
	if amounts["Deal"] != "150" || amounts["Deal"] != amounts["Normal"] {
		t.Fatalf("amounts %v, want both 150", amounts)
	}
	nc := tt.query("SELECT NumberOfContacts FROM Campaign")
	if len(nc) != 1 || fmt.Sprint(nc[0]["NumberOfContacts"]) != "1" {
		t.Fatalf("campaign %v", nc)
	}
}

func TestDerivedResume(t *testing.T) {
	tt := newTestTenant(t)
	const n = 250 // more parents than one chunk
	con := sfID("003000000000Dr1")
	var camps, members, statuses strings.Builder
	camps.WriteString("Id,Name\n")
	members.WriteString("Id,CampaignId,ContactId,Status\n")
	statuses.WriteString("Id,CampaignId,Label,HasResponded,IsDefault\n")
	for i := 1; i <= n; i++ {
		c := sfID(fmt.Sprintf("701AA%010d", i))
		fmt.Fprintf(&camps, "%s,Campaign %d\n", c, i)
		fmt.Fprintf(&statuses, "%s,%s,Sent,false,true\n", sfID(fmt.Sprintf("01YAA%010d", i)), c)
		fmt.Fprintf(&members, "%s,%s,%s,Sent\n", sfID(fmt.Sprintf("00vAA%010d", i)), c, con)
	}
	in, _ := writeCSVs(t, map[string]string{"Campaign.csv": camps.String(), "Contact.csv": "Id,LastName\n" + con + ",Member\n",
		"CampaignMemberStatus.csv": statuses.String(), "CampaignMember.csv": members.String()})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	ctx, cancel := context.WithCancel(tt.ctx)
	defer cancel()
	l.opts.Progress = &cancelAfter{n: 1, cancel: cancel}
	if err := l.runDerived(ctx); err == nil {
		t.Fatal("canceled phase returned nil")
	}
	counted := func() int {
		return len(tt.query("SELECT Id FROM Campaign WHERE NumberOfContacts = 1"))
	}
	if got := counted(); got != 200 {
		t.Fatalf("%d campaigns recomputed after the first chunk, want 200", got)
	}
	var progress strings.Builder
	l.opts.Progress = &progress
	if err := l.runDerived(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if progress.String() != "derived Campaign: 250 parents committed\n" {
		t.Fatalf("resume progress %q", progress.String())
	}
	if got := counted(); got != n {
		t.Fatalf("%d campaigns with totals, want %d", got, n)
	}
}

// An export carries UnitPrice and TotalPrice together; the row loads with the
// UnitPrice and the TotalPrice is reported as ignored. A row with only a
// TotalPrice keeps it.
func TestLineItemTotalPriceDropped(t *testing.T) {
	tt := newTestTenant(t)
	std, product, entry, opp := sfID("01s000000000Tp1"), sfID("01t000000000Tp1"), sfID("01u000000000Tp1"), sfID("006000000000Tp1")
	in, _ := writeCSVs(t, map[string]string{
		"Pricebook2.csv":     "Id,Name,IsStandard\n" + std + ",Standard,true\n",
		"Product2.csv":       "Id,Name,IsActive\n" + product + ",Widget,true\n",
		"PricebookEntry.csv": "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n" + entry + "," + std + "," + product + ",100,true\n",
		"Opportunity.csv":    "Id,Name,StageName,CloseDate\n" + opp + ",Deal,Qualify,2030-12-31\n",
		"OpportunityLineItem.csv": "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice,TotalPrice\n" +
			sfID("00k000000000Tp1") + "," + opp + "," + entry + ",2,50,999\n" +
			sfID("00k000000000Tp2") + "," + opp + "," + entry + ",2,,80\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	c := tt.stepCounts(l, "OpportunityLineItem")
	if c.Loaded != 2 || len(c.Failed) != 0 || len(c.IgnoredColumns) != 1 || c.IgnoredColumns[0] != "TotalPrice" {
		t.Fatalf("counts %+v", c)
	}
	got := map[string]string{}
	for _, r := range tt.query("SELECT Id,TotalPrice FROM OpportunityLineItem") {
		got[r["Id"].(string)] = fmt.Sprint(r["TotalPrice"])
	}
	if got[sfID("00k000000000Tp1")] != "100" || got[sfID("00k000000000Tp2")] != "80" {
		t.Fatalf("totals %v", got)
	}
}
