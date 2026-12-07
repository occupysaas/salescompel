package layout

import (
	"reflect"
	"testing"
)

func TestOpportunityDefaultLayout(t *testing.T) {
	b := DefaultBody("Opportunity")
	want := []Section{
		section("Opportunity Information", 2, "Name", "AccountId", "OwnerId", "CloseDate", "StageName", "Probability", "Amount", "Type", "LeadSource", "NextStep", "Pricebook2Id", "CampaignId", "SyncedQuoteId"),
		section("Description Information", 1, "Description"),
	}
	if !reflect.DeepEqual(b.Detail, want) {
		t.Fatalf("detail = %#v", b.Detail)
	}
	var related []string
	for _, r := range b.Related {
		related = append(related, r.Relationship)
	}
	if !reflect.DeepEqual(related, []string{"OpportunityLineItems", "OpportunityContactRoles", "OpportunityHistories", "Quotes"}) {
		t.Fatal(related)
	}
}
