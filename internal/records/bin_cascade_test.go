package records

import (
	"testing"

	"salescompel/internal/metadata"
)

// accountFamily is an Account with two Contacts (one a campaign member, one
// in a contact role) and an Opportunity in the same campaign with a line item
// and a synced quote. A lead member keeps the campaign totals non-zero.
type accountFamily struct {
	account, campaign, lead, leadMember string
	contacts                            [2]string
	member, opportunity, line, role     string
	quote, quoteLine                    string
	history                             []string
}

func newAccountFamily(b *binDB, name string) accountFamily {
	b.t.Helper()
	var f accountFamily
	f.campaign = b.create("Campaign", map[string]any{"Name": name})
	f.lead = b.create("Lead", map[string]any{"LastName": name, "Company": "Elsewhere"})
	f.leadMember = b.create("CampaignMember", map[string]any{"CampaignId": f.campaign, "LeadId": f.lead})
	f.account = b.create("Account", map[string]any{"Name": name})
	for i := range f.contacts {
		f.contacts[i] = b.create("Contact", map[string]any{"LastName": name, "AccountId": f.account})
	}
	f.member = b.create("CampaignMember", map[string]any{"CampaignId": f.campaign, "ContactId": f.contacts[0]})
	standard := b.standardBook()
	product := b.create("Product2", map[string]any{"Name": name, "IsActive": true})
	entry := b.create("PricebookEntry", with(numbers("UnitPrice", "100"), "Pricebook2Id", standard, "Product2Id", product, "IsActive", true))
	f.opportunity = b.create("Opportunity", map[string]any{"Name": name, "StageName": "Qualify", "CloseDate": "2030-12-31",
		"AccountId": f.account, "CampaignId": f.campaign})
	f.quote = b.create("Quote", map[string]any{"Name": name, "OpportunityId": f.opportunity, "Pricebook2Id": standard})
	f.quoteLine = b.create("QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "100"), "QuoteId", f.quote, "PricebookEntryId", entry))
	b.update("Opportunity", f.opportunity, map[string]any{"SyncedQuoteId": f.quote})
	f.line = b.text("SELECT id FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2", f.opportunity)
	f.role = b.create("OpportunityContactRole", map[string]any{"OpportunityId": f.opportunity, "ContactId": f.contacts[1]})
	rows, err := b.pool.Query(b.ctx, "SELECT id FROM public.opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2", b.p.Tenant, f.opportunity)
	if err != nil {
		b.t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			b.t.Fatal(err)
		}
		f.history = append(f.history, id)
	}
	rows.Close()
	if len(f.history) == 0 {
		b.t.Fatal("no opportunity history")
	}
	return f
}

// rows lists the family's rows that leave with the Account.
func (f accountFamily) rows() [][2]string {
	out := [][2]string{{"Account", f.account}, {"Contact", f.contacts[0]}, {"Contact", f.contacts[1]}, {"CampaignMember", f.member},
		{"Opportunity", f.opportunity}, {"OpportunityLineItem", f.line}, {"OpportunityContactRole", f.role},
		{"Quote", f.quote}, {"QuoteLineItem", f.quoteLine}}
	for _, h := range f.history {
		out = append(out, [2]string{"OpportunityHistory", h})
	}
	return out
}

const campaignTotalsSQL = `SELECT concat_ws('|',number_of_leads,number_of_converted_leads,number_of_contacts,number_of_responses,
 number_of_opportunities,number_of_won_opportunities,amount_all_opportunities,amount_won_opportunities) FROM public.campaigns WHERE tenant_id=$1 AND id=$2`

// syncState is the quote sync pair as the bin holds it.
func syncState(b *binDB, f accountFamily) string {
	b.t.Helper()
	return b.text(`SELECT concat_ws('|',(o.synced_quote_id=q.id)::text,q.is_syncing::text,(l.opportunity_line_item_id=$4)::text)
 FROM sc_bin.opportunities o, sc_bin.quotes q, sc_bin.quote_line_items l
 WHERE o.tenant_id=$1 AND o.id=$2 AND q.tenant_id=$1 AND q.id=$3 AND l.tenant_id=$1 AND l.quote_id=q.id`, f.opportunity, f.quote, f.line)
}

func TestDeleteAccountCascades(t *testing.T) {
	b := newBinDB(t)
	cascaded, alone := newAccountFamily(b, "Cascaded"), newAccountFamily(b, "Alone")
	contact := b.object("Contact")
	for _, f := range []accountFamily{cascaded, alone} {
		for _, id := range []string{f.contacts[0], f.opportunity} {
			if _, err := b.pool.Exec(b.ctx, `INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level)
 VALUES($1,$2,$3,$4,$5,'Read')`, b.p.Tenant, "02c"+id[3:], contact.ID, id, "005000000000002AAA"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if b.count("SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=$2", cascaded.contacts[0]) == 0 {
		t.Fatal("the contact is not indexed; the search check would prove nothing")
	}
	if got := b.text(campaignTotalsSQL, cascaded.campaign); got != "1|0|1|0|1|0|100.00|0.00" {
		t.Fatal("totals before", got)
	}

	b.mustRemove("Account", cascaded.account)
	// The same rows, each deleted alone.
	b.mustRemove("Opportunity", alone.opportunity)
	b.mustRemove("Contact", alone.contacts[0])
	b.mustRemove("Contact", alone.contacts[1])
	b.mustRemove("Account", alone.account)

	var ids []string
	for _, r := range cascaded.rows() {
		ids = append(ids, r[1])
		if b.live(r[0], r[1]) {
			t.Fatal("live", r)
		}
		if e := b.binRow(r[0], r[1]); !e.found || e.root != cascaded.account || !e.deleted {
			t.Fatal("bin", r, e)
		}
	}
	if got, want := b.text(campaignTotalsSQL, cascaded.campaign), b.text(campaignTotalsSQL, alone.campaign); got != want || got != "1|0|0|0|0|0|0.00|0.00" {
		t.Fatalf("campaign totals %s, deleted one by one %s", got, want)
	}
	if got, want := syncState(b, cascaded), syncState(b, alone); got != want || got != "true|true|true" {
		t.Fatalf("quote sync %s, deleted one by one %s", got, want)
	}
	if n := b.count("SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=ANY($2)", ids); n != 0 {
		t.Fatal("search entries remain", n)
	}
	if n := b.count("SELECT count(*) FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=ANY($2)", ids); n != 0 {
		t.Fatal("shares remain", n)
	}
	if !b.live("CampaignMember", cascaded.leadMember) || !b.live("Lead", cascaded.lead) || !b.live("Campaign", cascaded.campaign) {
		t.Fatal("rows outside the account went")
	}
}

// Deleting the standard price of a product removes its other prices; they
// go to the bin under the deleted entry.
func TestDeleteStandardEntryBinsOtherPrices(t *testing.T) {
	b := newBinDB(t)
	product := b.create("Product2", map[string]any{"Name": "Widget", "IsActive": true})
	book := b.create("Pricebook2", map[string]any{"Name": "Custom", "IsActive": true})
	standard := b.create("PricebookEntry", with(numbers("UnitPrice", "100"), "Pricebook2Id", b.standardBook(), "Product2Id", product, "IsActive", true))
	custom := b.create("PricebookEntry", with(numbers("UnitPrice", "90"), "Pricebook2Id", book, "Product2Id", product, "IsActive", true))
	b.mustRemove("PricebookEntry", standard)
	if b.live("PricebookEntry", custom) {
		t.Fatal("the custom price remains")
	}
	if e := b.binRow("PricebookEntry", custom); !e.found || e.root != standard {
		t.Fatal("custom price bin row", e)
	}
	if e := b.binRow("PricebookEntry", standard); !e.found || e.root != standard {
		t.Fatal("standard price bin row", e)
	}
}

// Every object whose rows a parent's cascade can remove, and which has a
// delete hook, says what its rows change outside the deleted set.
func TestCascadeHooksDeclared(t *testing.T) {
	b := newBinDB(t)
	for _, o := range b.p.Catalog.Objects {
		h, hooked := hooks[o.Name]
		if !metadata.Recyclable(o) || !hooked || h.BeforeDelete == nil && h.AfterDelete == nil && h.PrepareDelete == nil {
			continue
		}
		cascaded := false
		for _, f := range o.Fields {
			cascaded = cascaded || f.Options.Kind.Reference() && f.Options.DeleteBehavior == "Cascade"
		}
		if cascaded && cascadeDeletes[o.Name] == nil {
			t.Errorf("%s has a delete hook and no CascadeDelete", o.Name)
		}
	}
}
