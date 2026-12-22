package records

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

func TestLoadUpdateTakesLastModified(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(inactiveUser, "Standard User", false)
	id := b.create("Account", map[string]any{"Name": "Original"})
	data := map[string]any{"LastModifiedDate": "2026-12-01T10:00:00.000+0000", "LastModifiedById": inactiveUser}
	err := b.binTx(b.p, func(tx *Tx) error { return tx.Update(b.ctx, "Account", id, data) })
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")

	err = b.binTx(b.loader(), func(tx *Tx) error {
		before := readStoredAudit(b, tx.db, "public.accounts", id)
		if err := tx.Update(b.ctx, "Account", id, data); err != nil {
			return err
		}
		got := readStoredAudit(b, tx.db, "public.accounts", id)
		if !got.modified.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) || got.modifiedBy != inactiveUser {
			t.Fatal("last modified", got.modified, got.modifiedBy)
		}
		if !got.created.Equal(before.created) || got.createdBy != before.createdBy {
			t.Fatal("creator changed", got.created, got.createdBy)
		}
		if !got.stamp.Equal(got.now) || got.stamp.Equal(before.stamp) {
			t.Fatal("SystemModstamp", before.stamp, got.stamp, got.now)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLoadUpdateRefusesCreatedDate(t *testing.T) {
	b := newBinDB(t)
	id := b.create("Account", map[string]any{"Name": "Original"})
	err := b.binTx(b.loader(), func(tx *Tx) error {
		return tx.Update(b.ctx, "Account", id, map[string]any{
			"CreatedDate": "2019-03-04T05:06:07.000Z", "CreatedById": b.p.User,
			"LastModifiedDate": "2026-12-01T10:00:00.000+0000", "LastModifiedById": b.p.User,
		})
	})
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
	if fields := apiError(t, err).Fields; !slices.Equal(fields, []string{"CreatedById", "CreatedDate"}) {
		t.Fatal("refused fields", fields)
	}
}

func TestLoadUpdateDefersCampaignResponses(t *testing.T) {
	b := newBinDB(t)
	campaign := b.create("Campaign", map[string]any{"Name": "Responses"})
	lead := b.create("Lead", newLead("Member"))
	b.create("CampaignMember", map[string]any{"CampaignId": campaign, "LeadId": lead})
	status := b.text("SELECT id FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND is_default", campaign)
	const query = "SELECT number_of_responses FROM public.campaigns WHERE tenant_id=$1 AND id=$2"
	err := b.binTx(b.loader(), func(tx *Tx) error {
		if err := tx.Update(b.ctx, "CampaignMemberStatus", status, map[string]any{"HasResponded": true}); err != nil {
			return err
		}
		var got int
		if err := tx.db.QueryRow(b.ctx, query, b.p.Tenant, campaign).Scan(&got); err != nil {
			return err
		}
		if got != 0 || !slices.Equal(tx.DeferredTouches(), []DerivedTouch{{"Campaign", campaign}}) {
			t.Fatal("responses and touches before derived phase", got, tx.DeferredTouches())
		}
		return tx.RecomputeDerived(b.ctx, "Campaign", []string{campaign})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.count(query, campaign); got != 1 {
		t.Fatal("recomputed responses", got)
	}
}

func (b *binDB) checkDeferredDelete(object, id string, parent DerivedTouch, query, before, after string) {
	b.t.Helper()
	err := b.binTx(b.loader(), func(tx *Tx) error {
		if err := tx.Delete(b.ctx, object, id); err != nil {
			return err
		}
		var value string
		if err := tx.db.QueryRow(b.ctx, query, b.p.Tenant, parent.ID).Scan(&value); err != nil {
			return err
		}
		if value != before {
			b.t.Errorf("after deleting %s, got %s before derived phase, want %s", object, value, before)
		}
		if touches := tx.DeferredTouches(); !slices.Equal(touches, []DerivedTouch{parent}) {
			b.t.Fatalf("touches %v, want %v", touches, parent)
		}
		return tx.RecomputeDerived(b.ctx, parent.Object, []string{parent.ID})
	})
	if err != nil {
		b.t.Fatal(err)
	}
	if got := b.text(query, parent.ID); got != after {
		b.t.Fatalf("after derived phase got %s, want %s", got, after)
	}
}

func TestLoadDeleteDefersRollups(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	// Removing the last line leaves Amount intact, so keep one line.
	line := func(qty string) string {
		return b.create("OpportunityLineItem", with(numbers("Quantity", qty, "UnitPrice", "50"), "OpportunityId", opp, "PricebookEntryId", entry))
	}
	line("2")
	b.checkDeferredDelete("OpportunityLineItem", line("1"), DerivedTouch{"Opportunity", opp},
		"SELECT amount::text FROM public.opportunities WHERE tenant_id=$1 AND id=$2", "150.00", "100.00")
}

func TestLoadDeleteDefersQuoteTotals(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	quote := b.create("Quote", map[string]any{"Name": "Quote", "OpportunityId": opp, "Pricebook2Id": b.standardBook()})
	line := b.create("QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "50"), "QuoteId", quote, "PricebookEntryId", entry))
	b.checkDeferredDelete("QuoteLineItem", line, DerivedTouch{"Quote", quote},
		"SELECT total_price::text FROM public.quotes WHERE tenant_id=$1 AND id=$2", "50.00", "0.00")
}

func TestLoadDeleteDefersCampaignCounts(t *testing.T) {
	for _, object := range []string{"CampaignMember", "Lead", "Account", "Opportunity"} {
		t.Run(object, func(t *testing.T) {
			b := newBinDB(t)
			campaign := b.create("Campaign", map[string]any{"Name": "Campaign"})
			var id, query string
			switch object {
			case "CampaignMember", "Lead":
				lead := b.create("Lead", newLead("Member"))
				id = b.create("CampaignMember", map[string]any{"CampaignId": campaign, "LeadId": lead})
				if object == "Lead" {
					id = lead
				}
				query = "SELECT number_of_leads::text FROM public.campaigns WHERE tenant_id=$1 AND id=$2"
			case "Account", "Opportunity":
				account := b.create("Account", map[string]any{"Name": "Parent"})
				id = b.create("Opportunity", map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": account, "CampaignId": campaign})
				if object == "Account" {
					id = account
				}
				query = "SELECT number_of_opportunities::text FROM public.campaigns WHERE tenant_id=$1 AND id=$2"
			}
			b.checkDeferredDelete(object, id, DerivedTouch{"Campaign", campaign}, query, "1", "0")
		})
	}
}

func TestLoadDeleteDefersSummary(t *testing.T) {
	r, m := masterFixture(t)
	d := r.create("Rd__c", detailAmount(m, "10"))
	err := r.binTx(r.loader(), func(tx *Tx) error {
		if err := tx.Delete(r.ctx, "Rd__c", d); err != nil {
			return err
		}
		if got := r.textIn(tx.db, "Rm__c", "Total__c", m); got != "10" {
			t.Fatal("summary changed before derived phase", got)
		}
		if got := tx.DeferredTouches(); !slices.Equal(got, []DerivedTouch{{"Rm__c", m}}) {
			t.Fatal(got)
		}
		return tx.RecomputeDerived(r.ctx, "Rm__c", []string{m})
	})
	if err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "0"})
}

func TestLoadDeleteSkipsQuoteMirror(t *testing.T) {
	for _, object := range []string{"OpportunityLineItem", "QuoteLineItem"} {
		t.Run(object, func(t *testing.T) {
			b := newBinDB(t)
			opp, entry := pricedOpportunity(b, "0")
			quote := b.create("Quote", map[string]any{"Name": "Synced", "OpportunityId": opp, "Pricebook2Id": b.standardBook()})
			b.update("Opportunity", opp, map[string]any{"SyncedQuoteId": quote})
			q := b.create("QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "50"), "QuoteId", quote, "PricebookEntryId", entry))
			o := b.text("SELECT opportunity_line_item_id FROM public.quote_line_items WHERE tenant_id=$1 AND id=$2", q)
			id, other, paired := q, "OpportunityLineItem", o
			if object == "OpportunityLineItem" {
				id, other, paired = o, "QuoteLineItem", q
			}
			if err := b.binTx(b.loader(), func(tx *Tx) error { return tx.Delete(b.ctx, object, id) }); err != nil {
				t.Fatal(err)
			}
			if !b.live(other, paired) {
				t.Fatal("load mirrored delete to", other)
			}
		})
	}
}

var enableLoadTestFlows func()

// CaptureLoadTestFlows saves the flow runner's registrations before other
// records tests reset the slots. Only the automation test needs them.
func CaptureLoadTestFlows() {
	enableLoadTestFlows = ObserveStagesForTest(nil)
	resetSlotsForTest()
}

func TestLoadUpdateDeleteRunNoAutomation(t *testing.T) {
	b := newBinDB(t)
	id := b.create("Account", map[string]any{"Name": "Original"})
	installUpdates(b, "Account", []workflow.FieldUpdate{literal("Mark", "Phone", "workflow")}, updating("Always", "TRUE", "Mark"))
	t.Cleanup(ObserveStagesForTest(nil))
	enableLoadTestFlows()
	err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(db pgx.Tx) error {
		for _, f := range []struct{ trigger, event, step string }{
			{"RecordBeforeSave", "Update", `<assignments><name>Step</name><assignmentItems><assignToReference>$Record.Description</assignToReference><operator>Assign</operator><value><stringValue>flow</stringValue></value></assignmentItems></assignments>`},
			{"RecordBeforeDelete", "Delete", `<recordCreates><name>Step</name><object>Task</object><inputAssignments><field>Subject</field><value><stringValue>deleted</stringValue></value></inputAssignments></recordCreates>`},
		} {
			xml := "<Flow><label>Test " + f.event + "</label><processType>AutoLaunchedFlow</processType><start><object>Account</object><triggerType>" + f.trigger + "</triggerType><recordTriggerType>" + f.event + "</recordTriggerType><connector><targetReference>Step</targetReference></connector></start>" + f.step + "</Flow>"
			n, _, err := flow.AddVersion(b.ctx, db, f.trigger, []byte(xml), b.p.User)
			if err != nil {
				return err
			}
			report, err := flow.Activate(b.ctx, db, f.trigger, n)
			if err != nil {
				return err
			}
			if !report.Supported {
				t.Fatal(report.Reasons)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	const fields = "SELECT concat_ws('|',name,phone,description) FROM public.accounts WHERE tenant_id=$1 AND id=$2"
	const tasks = "SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND subject='deleted'"
	err = b.binTx(b.loader(), func(tx *Tx) error {
		if err := tx.Update(b.ctx, "Account", id, map[string]any{"Name": "Loaded"}); err != nil {
			return err
		}
		return tx.Delete(b.ctx, "Account", id)
	})
	if err != nil {
		t.Fatal(err)
	}
	succeeded(b, b.undeleteAs(b.loader(), id)[0], id)
	if got := b.text(fields, id); got != "Loaded" {
		t.Fatal("loaded fields", got)
	}
	if b.count(tasks) != 0 {
		t.Fatal("before-delete flow ran")
	}
	for _, table := range []string{"sc_flow.interviews", "sc_flow.interview_failures"} {
		if n := b.count("SELECT count(*) FROM " + table + " WHERE tenant_id=$1"); n != 0 {
			t.Fatal(table, n)
		}
	}
	// Prove the same automation fires on ordinary writes.
	b.update("Account", id, map[string]any{"Name": "Normal"})
	if got := b.text(fields, id); got != "Normal|workflow|flow" {
		t.Fatal("normal fields", got)
	}
	b.mustRemove("Account", id)
	if b.count(tasks) != 1 {
		t.Fatal("normal delete did not run the flow")
	}
}
