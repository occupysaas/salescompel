package records

import (
	"reflect"
	"testing"
)

func TestEveryHookDeclaresLoadBehavior(t *testing.T) {
	behaviors := HookLoadBehaviors()
	if len(behaviors) != len(hooks) {
		t.Fatalf("%d behaviors for %d hooks", len(behaviors), len(hooks))
	}
	for object, h := range hooks {
		if h.Load == LoadUnset {
			t.Error(object, "declares no load behavior")
		}
		if behaviors[object] != h.Load {
			t.Error(object, behaviors[object], h.Load)
		}
	}
}

func TestLoadSkipsOpportunityHistory(t *testing.T) {
	b := newBinDB(t)
	data := map[string]any{"Name": "No history", "StageName": "Qualify", "CloseDate": "2030-12-31", "Amount": "100"}
	loaded := b.mustCreateAs(b.loader(), "Opportunity", data)
	normal := b.create("Opportunity", data)
	const count = "SELECT count(*) FROM public.opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2"
	if n := b.count(count, loaded); n != 0 {
		t.Fatal("load mode wrote history", n)
	}
	if n := b.count(count, normal); n != 1 {
		t.Fatal("normal path history", n)
	}
	// A later load-mode change of stage or amount writes none either.
	if err := b.attempt(func(db database) error {
		return update(b.ctx, db, b.loader(), "Opportunity", loaded, map[string]any{"StageName": "Closed Won", "Amount": "200"})
	}); err != nil {
		t.Fatal(err)
	}
	if n := b.count(count, loaded); n != 0 {
		t.Fatal("load-mode update wrote history", n)
	}
}

func TestLoadSkipsDefaultCampaignStatuses(t *testing.T) {
	b := newBinDB(t)
	loaded := b.mustCreateAs(b.loader(), "Campaign", map[string]any{"Name": "Loaded"})
	normal := b.create("Campaign", map[string]any{"Name": "Normal"})
	const count = "SELECT count(*) FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2"
	if n := b.count(count, loaded); n != 0 {
		t.Fatal("load mode created statuses", n)
	}
	if n := b.count(count, normal); n != 2 {
		t.Fatal("normal statuses", n)
	}
}

// pricedOpportunity is an opportunity with an active standard price entry.
func pricedOpportunity(b *binDB, amount string) (opportunity, entry string) {
	b.t.Helper()
	standard := b.standardBook()
	product := b.create("Product2", map[string]any{"Name": "Widget", "IsActive": true})
	entry = b.create("PricebookEntry", with(numbers("UnitPrice", "100"), "Pricebook2Id", standard, "Product2Id", product, "IsActive", true))
	opportunity = b.create("Opportunity", map[string]any{"Name": "Priced", "StageName": "Qualify", "CloseDate": "2030-12-31", "Amount": amount})
	return opportunity, entry
}

func TestLoadSkipsQuoteMirror(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	quote := b.create("Quote", map[string]any{"Name": "Synced", "OpportunityId": opp, "Pricebook2Id": b.standardBook()})
	b.update("Opportunity", opp, map[string]any{"SyncedQuoteId": quote})
	b.mustCreateAs(b.loader(), "QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "100"), "QuoteId", quote, "PricebookEntryId", entry))
	if n := b.count("SELECT count(*) FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2", opp); n != 0 {
		t.Fatal("load mode mirrored the quote line", n)
	}
	// The SyncedQuoteId link is kept when a load sets it, without mirroring.
	other := b.create("Opportunity", map[string]any{"Name": "Link", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	otherQuote := b.create("Quote", map[string]any{"Name": "Link", "OpportunityId": other, "Pricebook2Id": b.standardBook()})
	b.mustCreateAs(b.loader(), "QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "100"), "QuoteId", otherQuote, "PricebookEntryId", entry))
	if err := b.attempt(func(db database) error {
		return update(b.ctx, db, b.loader(), "Opportunity", other, map[string]any{"SyncedQuoteId": otherQuote})
	}); err != nil {
		t.Fatal(err)
	}
	if got := b.text("SELECT concat_ws('|',o.synced_quote_id,q.is_syncing) FROM public.opportunities o JOIN public.quotes q ON q.tenant_id=o.tenant_id AND q.id=o.synced_quote_id WHERE o.tenant_id=$1 AND o.id=$2", other); got != otherQuote+"|t" {
		t.Fatal(got)
	}
	if n := b.count("SELECT count(*) FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2", other); n != 0 {
		t.Fatal("sync link mirrored lines", n)
	}
}

func TestLoadDefersTotals(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "999")
	const amount = "SELECT amount::text FROM public.opportunities WHERE tenant_id=$1 AND id=$2"
	err := b.binTx(b.loader(), func(tx *Tx) error {
		for _, qty := range []string{"2", "1"} {
			if _, err := tx.Create(b.ctx, "OpportunityLineItem", with(numbers("Quantity", qty, "UnitPrice", "50"), "OpportunityId", opp, "PricebookEntryId", entry)); err != nil {
				return err
			}
		}
		var got string
		if err := tx.db.QueryRow(b.ctx, amount, b.p.Tenant, opp).Scan(&got); err != nil {
			return err
		}
		if got != "999.00" {
			t.Fatal("amount changed per row", got)
		}
		if touches := tx.DeferredTouches(); !reflect.DeepEqual(touches, []DerivedTouch{{"Opportunity", opp}}) {
			t.Fatal(touches)
		}
		return tx.RecomputeDerived(b.ctx, "Opportunity", []string{opp})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.text(amount, opp); got != "150.00" {
		t.Fatal("recomputed amount", got)
	}
	if n := b.count("SELECT count(*) FROM public.opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2", opp); n != 1 {
		t.Fatal("recompute wrote history", n)
	}
}

func TestLoadDefersCampaignCounts(t *testing.T) {
	b := newBinDB(t)
	campaign := b.create("Campaign", map[string]any{"Name": "Counts"})
	leads := []string{
		b.create("Lead", map[string]any{"LastName": "One", "Company": "C"}),
		b.create("Lead", map[string]any{"LastName": "Two", "Company": "C"}),
	}
	const leadsCount = "SELECT number_of_leads::text FROM public.campaigns WHERE tenant_id=$1 AND id=$2"
	err := b.binTx(b.loader(), func(tx *Tx) error {
		for _, lead := range leads {
			if _, err := tx.Create(b.ctx, "CampaignMember", map[string]any{"CampaignId": campaign, "LeadId": lead}); err != nil {
				return err
			}
		}
		var got string
		if err := tx.db.QueryRow(b.ctx, leadsCount, b.p.Tenant, campaign).Scan(&got); err != nil {
			return err
		}
		if got != "0" {
			t.Fatal("counts changed per row", got)
		}
		if touches := tx.DeferredTouches(); !reflect.DeepEqual(touches, []DerivedTouch{{"Campaign", campaign}}) {
			t.Fatal(touches)
		}
		return tx.RecomputeDerived(b.ctx, "Campaign", []string{campaign})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.text(leadsCount, campaign); got != "2" {
		t.Fatal("recomputed count", got)
	}
}

func TestLoadKeepsSuppliedProbability(t *testing.T) {
	b := newBinDB(t)
	const row = "SELECT concat_ws('|',probability,forecast_category_name,is_closed,is_won) FROM public.opportunities WHERE tenant_id=$1 AND id=$2"
	blank := b.mustCreateAs(b.loader(), "Opportunity", map[string]any{"Name": "Blank", "StageName": "Qualify", "CloseDate": "2030-12-31", "Probability": nil})
	if got := b.text(row, blank); got != "10|Pipeline|f|f" {
		t.Fatal("blank", got)
	}
	kept := b.mustCreateAs(b.loader(), "Opportunity", map[string]any{"Name": "Kept", "StageName": "Qualify", "CloseDate": "2030-12-31",
		"Probability": "37", "ForecastCategoryName": "Best Case"})
	if got := b.text(row, kept); got != "37|Best Case|f|f" {
		t.Fatal("supplied", got)
	}
	// The normal path still refuses the stage-derived fields.
	_, err := b.createAs(b.p, "Opportunity", map[string]any{"Name": "Normal", "StageName": "Qualify", "CloseDate": "2030-12-31", "ForecastCategoryName": "Best Case"})
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
}

func TestLoadDefersQuoteTotals(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	var quote string
	err := b.binTx(b.loader(), func(tx *Tx) error {
		var err error
		if quote, err = tx.Create(b.ctx, "Quote", map[string]any{"Name": "Deferred", "OpportunityId": opp, "Pricebook2Id": b.standardBook()}); err != nil {
			return err
		}
		if _, err = tx.Create(b.ctx, "QuoteLineItem", with(numbers("Quantity", "3", "UnitPrice", "10"), "QuoteId", quote, "PricebookEntryId", entry)); err != nil {
			return err
		}
		if touches := tx.DeferredTouches(); !reflect.DeepEqual(touches, []DerivedTouch{{"Quote", quote}}) {
			t.Fatal(touches)
		}
		return tx.RecomputeDerived(b.ctx, "Quote", []string{quote})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.text("SELECT concat_ws('|',line_item_count,total_price) FROM public.quotes WHERE tenant_id=$1 AND id=$2", quote); got != "1|30.00" {
		t.Fatal(got)
	}
}

func TestLoadAcceptsConvertedLead(t *testing.T) {
	b := newBinDB(t)
	account := b.create("Account", map[string]any{"Name": "Converted"})
	contact := b.create("Contact", map[string]any{"LastName": "Converted", "AccountId": account})
	opp := b.create("Opportunity", map[string]any{"Name": "Converted", "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": account})
	data := map[string]any{"LastName": "Converted", "Company": "C", "IsConverted": true, "ConvertedDate": "2019-06-01",
		"ConvertedAccountId": account, "ConvertedContactId": contact}
	_, err := b.createAs(b.p, "Lead", data)
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
	lead := b.mustCreateAs(b.loader(), "Lead", data)
	// The references phase sets a deferred lookup on the converted lead.
	if err = b.attempt(func(db database) error {
		return update(b.ctx, db, b.loader(), "Lead", lead, map[string]any{"ConvertedOpportunityId": opp})
	}); err != nil {
		t.Fatal(err)
	}
	if got := b.text("SELECT concat_ws('|',is_converted,converted_date,converted_opportunity_id) FROM public.leads WHERE tenant_id=$1 AND id=$2", lead); got != "t|2019-06-01|"+opp {
		t.Fatal(got)
	}
	err = b.attempt(func(db database) error {
		return update(b.ctx, db, b.p, "Lead", lead, map[string]any{"LastName": "Changed"})
	})
	wantCode(t, err, "CANNOT_UPDATE_CONVERTED_LEAD")
}

// A touch from a row whose savepoint rolled back stays listed; recomputing
// it skips the missing parent instead of failing the derived phase.
func TestLoadRecomputeSkipsRolledBackParents(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	err := b.binTx(b.loader(), func(tx *Tx) error {
		outer := tx.db
		sp, err := outer.Begin(b.ctx)
		if err != nil {
			return err
		}
		tx.db = sp
		gone, err := tx.Create(b.ctx, "Opportunity", map[string]any{"Name": "Gone", "StageName": "Qualify", "CloseDate": "2030-12-31"})
		if err == nil {
			_, err = tx.Create(b.ctx, "OpportunityLineItem", with(numbers("Quantity", "1", "UnitPrice", "10"), "OpportunityId", gone, "PricebookEntryId", entry))
		}
		if err == nil {
			_, err = tx.Create(b.ctx, "Quote", map[string]any{"Name": "Gone", "OpportunityId": opp, "Pricebook2Id": b.standardBook()})
		}
		tx.db = outer
		if err != nil {
			return err
		}
		if err = sp.Rollback(b.ctx); err != nil {
			return err
		}
		touches := tx.DeferredTouches()
		if len(touches) != 2 {
			t.Fatal(touches)
		}
		for _, touch := range touches {
			if err = tx.RecomputeDerived(b.ctx, touch.Object, []string{touch.ID}); err != nil {
				t.Fatal(touch, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
