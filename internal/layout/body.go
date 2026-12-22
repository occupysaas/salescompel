// Package layout stores page placement independently of caller permissions.
package layout

type Body struct {
	Version int           `json:"version"`
	Detail  []Section     `json:"detailSections"`
	Edit    []Section     `json:"editSections"`
	Related []RelatedList `json:"relatedLists"`

	// AssignmentCheckbox is the layout's assignment rule checkbox settings
	// (Plan 76, D76-12); nil when the layout sets none.
	AssignmentCheckbox *AssignmentCheckbox `json:"assignmentCheckbox,omitempty"`
}

// AssignmentCheckbox is a layout's showRunAssignmentRulesCheckbox (Show) and
// runAssignmentRulesDefault (Default).
type AssignmentCheckbox struct {
	Show    bool `json:"show"`
	Default bool `json:"default"`
}
type Section struct {
	Heading    string     `json:"heading"`
	UseHeading bool       `json:"useHeading"`
	Columns    int        `json:"columns"`
	Rows       [][]string `json:"rows"`
}
type RelatedList struct {
	Label          string   `json:"label,omitempty"`
	Relationship   string   `json:"relationship"`
	Columns        []string `json:"columns"`
	Sort           string   `json:"sort"`
	SortDescending bool     `json:"sortDescending,omitempty"`
	Limit          int      `json:"limit"`
}

func section(heading string, columns int, fields ...string) Section {
	s := Section{Heading: heading, UseHeading: true, Columns: columns, Rows: [][]string{}}
	for i := 0; i < len(fields); i += columns {
		end := i + columns
		if end > len(fields) {
			end = len(fields)
		}
		s.Rows = append(s.Rows, fields[i:end])
	}
	return s
}

// DefaultBody returns a fresh seeded layout, with empty edit sections so forms
// fall back to detail sections. Unknown objects have no seeded layout.
func DefaultBody(object string) Body {
	b := Body{Version: 1, Detail: []Section{}, Edit: []Section{}, Related: []RelatedList{}}
	switch object {
	case "Account":
		b.Detail = []Section{
			section("Account Information", 2, "Name", "OwnerId", "ParentId", "Phone", "Website", "Type", "Industry", "Compat_Text__c", "Compat_Key__c", "Fax", "AnnualRevenue", "NumberOfEmployees", "Description"),
			section("Address Information", 2, "BillingAddress", "ShippingAddress"),
		}
		b.Related = []RelatedList{{Relationship: "Contacts", Columns: []string{"Name", "Title", "Email", "Phone"}, Sort: "Name", Limit: 5}}
		b.Related = append(b.Related, RelatedList{Relationship: "Opportunities", Columns: []string{"Name", "StageName", "CloseDate", "Amount"}, Sort: "CloseDate", Limit: 5})
		b.Related = append(b.Related, RelatedList{Label: "Child Accounts", Relationship: "ChildAccounts", Columns: []string{"Name", "Type", "Phone"}, Sort: "Name", Limit: 5})
	case "Contact":
		b.Detail = []Section{section("Contact Information", 2, "Name", "AccountId", "OwnerId", "Title", "Email", "Phone", "HasOptedOutOfEmail"), section("Address Information", 1, "MailingAddress")}
		b.Related = []RelatedList{{Relationship: "OpportunityContactRoles", Columns: []string{"OpportunityId", "Role", "IsPrimary"}, Sort: "OpportunityId", Limit: 5}}
	case "Lead":
		b.Detail = []Section{section("Lead Information", 2, "Name", "Company", "Status", "OwnerId", "Title", "Email", "Phone", "Website", "LeadSource", "Industry", "Rating", "AnnualRevenue", "NumberOfEmployees", "HasOptedOutOfEmail"), section("Address Information", 2, "Street", "City", "State", "PostalCode", "Country"), section("Description Information", 1, "Description")}
	case "Opportunity":
		b.Detail = []Section{section("Opportunity Information", 2, "Name", "AccountId", "OwnerId", "CloseDate", "StageName", "Probability", "Amount", "Type", "LeadSource", "NextStep", "Pricebook2Id", "CampaignId", "SyncedQuoteId"), section("Description Information", 1, "Description")}
		b.Related = []RelatedList{
			{Relationship: "OpportunityLineItems", Columns: []string{"Name", "Quantity", "UnitPrice", "TotalPrice"}, Sort: "Name", Limit: 5},
			{Relationship: "OpportunityContactRoles", Columns: []string{"ContactId", "Role", "IsPrimary"}, Sort: "ContactId", Limit: 5},
			{Relationship: "OpportunityHistories", Columns: []string{"StageName", "Amount", "Probability", "CloseDate", "CreatedDate"}, Sort: "CreatedDate", SortDescending: true, Limit: 5},
			{Relationship: "Quotes", Columns: []string{"QuoteNumber", "Name", "Status", "IsSyncing", "GrandTotal", "ExpirationDate"}, Sort: "QuoteNumber", Limit: 5},
		}
	case "Quote":
		b.Detail = []Section{
			section("Quote Information", 2, "Name", "QuoteNumber", "OpportunityId", "Status", "ExpirationDate", "IsSyncing", "AccountId", "Pricebook2Id", "Description"),
			section("Totals", 2, "Subtotal", "Discount", "TotalPrice", "Tax", "ShippingHandling", "GrandTotal", "LineItemCount"),
			section("Prepared For", 2, "ContactId", "Email", "Phone", "Fax"),
			section("Address Information", 2, "BillingName", "BillingAddress", "ShippingName", "ShippingAddress", "QuoteToName", "QuoteToAddress", "AdditionalName", "AdditionalAddress"),
		}
		b.Related = []RelatedList{{Relationship: "QuoteLineItems", Columns: []string{"Product2Id", "Quantity", "UnitPrice", "Discount", "TotalPrice"}, Sort: "LineNumber", Limit: 5}}
	case "Task":
		b.Detail = []Section{section("Task Information", 2, "Subject", "OwnerId", "WhoId", "WhatId", "ActivityDate", "Status", "Priority", "Description")}
	case "Event":
		b.Detail = []Section{section("Event Information", 2, "Subject", "OwnerId", "WhoId", "WhatId", "Location", "StartDateTime", "EndDateTime", "IsAllDayEvent", "ShowAs", "Description")}
	case "Note":
		b.Detail = []Section{section("Note Information", 2, "Title", "ParentId", "OwnerId", "IsPrivate", "Body")}
	case "Campaign":
		b.Detail = []Section{section("Campaign Information", 2, "Name", "OwnerId", "ParentId", "Type", "Status", "IsActive", "StartDate", "EndDate", "ExpectedRevenue", "BudgetedCost", "ActualCost", "ExpectedResponse", "NumberSent", "Description"), section("Campaign Totals", 2, "NumberOfLeads", "NumberOfConvertedLeads", "NumberOfContacts", "NumberOfResponses", "NumberOfOpportunities", "NumberOfWonOpportunities", "AmountAllOpportunities", "AmountWonOpportunities")}
		b.Related = []RelatedList{
			{Relationship: "CampaignMembers", Columns: []string{"Name", "Type", "Status", "CompanyOrAccount"}, Sort: "Name", Limit: 5},
			{Relationship: "Opportunities", Columns: []string{"Name", "StageName", "Amount"}, Sort: "Name", Limit: 5},
			{Relationship: "ChildCampaigns", Columns: []string{"Name", "Type", "Status"}, Sort: "Name", Limit: 5},
			{Relationship: "CampaignMemberStatuses", Columns: []string{"Label", "IsDefault", "HasResponded", "SortOrder"}, Sort: "SortOrder", Limit: 5},
		}
	case "Product2":
		b.Detail = []Section{section("Product Information", 2, "Name", "ProductCode", "IsActive", "Family", "StockKeepingUnit", "QuantityUnitOfMeasure"), section("Description Information", 1, "Description")}
		b.Related = []RelatedList{{Relationship: "PricebookEntries", Columns: []string{"Pricebook2Id", "UnitPrice", "UseStandardPrice", "IsActive"}, Sort: "Pricebook2Id", Limit: 5}}
	case "Pricebook2":
		b.Detail = []Section{section("Price Book Information", 2, "Name", "IsActive", "IsStandard"), section("Description Information", 1, "Description")}
		b.Related = []RelatedList{{Relationship: "PricebookEntries", Columns: []string{"Product2Id", "ProductCode", "UnitPrice", "UseStandardPrice", "IsActive"}, Sort: "Name", Limit: 5}}
	}
	if object == "Lead" || object == "Contact" {
		b.Related = append(b.Related, RelatedList{Label: "Campaign History", Relationship: "CampaignMembers", Columns: []string{"CampaignId", "Campaign.StartDate", "Campaign.Type", "Status", "HasResponded"}, Sort: "CreatedDate", SortDescending: true, Limit: 5})
	}
	return b
}
