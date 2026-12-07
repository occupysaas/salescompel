package layout

import (
	"reflect"
	"testing"
)

func TestProductDefaultLayouts(t *testing.T) {
	for object, want := range map[string]Body{
		"Product2": {Version: 1, Edit: []Section{},
			Detail: []Section{
				{Heading: "Product Information", UseHeading: true, Columns: 2, Rows: [][]string{{"Name", "ProductCode"}, {"IsActive", "Family"}, {"StockKeepingUnit", "QuantityUnitOfMeasure"}}},
				{Heading: "Description Information", UseHeading: true, Columns: 1, Rows: [][]string{{"Description"}}},
			},
			Related: []RelatedList{{Relationship: "PricebookEntries", Columns: []string{"Pricebook2Id", "UnitPrice", "UseStandardPrice", "IsActive"}, Sort: "Pricebook2Id", Limit: 5}},
		},
		"Pricebook2": {Version: 1, Edit: []Section{},
			Detail: []Section{
				{Heading: "Price Book Information", UseHeading: true, Columns: 2, Rows: [][]string{{"Name", "IsActive"}, {"IsStandard"}}},
				{Heading: "Description Information", UseHeading: true, Columns: 1, Rows: [][]string{{"Description"}}},
			},
			Related: []RelatedList{{Relationship: "PricebookEntries", Columns: []string{"Product2Id", "ProductCode", "UnitPrice", "UseStandardPrice", "IsActive"}, Sort: "Name", Limit: 5}},
		},
		"Opportunity": {Version: 1, Edit: []Section{},
			Detail: []Section{
				{Heading: "Opportunity Information", UseHeading: true, Columns: 2, Rows: [][]string{{"Name", "AccountId"}, {"OwnerId", "CloseDate"}, {"StageName", "Probability"}, {"Amount", "Type"}, {"LeadSource", "NextStep"}, {"Pricebook2Id", "CampaignId"}, {"SyncedQuoteId"}}},
				{Heading: "Description Information", UseHeading: true, Columns: 1, Rows: [][]string{{"Description"}}},
			},
			Related: []RelatedList{
				{Relationship: "OpportunityLineItems", Columns: []string{"Name", "Quantity", "UnitPrice", "TotalPrice"}, Sort: "Name", Limit: 5},
				{Relationship: "OpportunityContactRoles", Columns: []string{"ContactId", "Role", "IsPrimary"}, Sort: "ContactId", Limit: 5},
				{Relationship: "OpportunityHistories", Columns: []string{"StageName", "Amount", "Probability", "CloseDate", "CreatedDate"}, Sort: "CreatedDate", SortDescending: true, Limit: 5},
				{Relationship: "Quotes", Columns: []string{"QuoteNumber", "Name", "Status", "IsSyncing", "GrandTotal", "ExpirationDate"}, Sort: "QuoteNumber", Limit: 5},
			},
		},
	} {
		if got := DefaultBody(object); !reflect.DeepEqual(got, want) {
			t.Errorf("%s body = %#v\nwant %#v", object, got, want)
		}
	}
}
