package metadata

import "salescompel/internal/fieldtype"

// OpportunityObjects is the D38-02 subset and its role/history children, with
// the two Plan 39 price book fields last.
func OpportunityObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	name := std("Name", "Opportunity Name", "name", fieldtype.Text, 120)
	name.NameField, name.Nillable = true, false
	closeDate := std("CloseDate", "Close Date", "close_date", fieldtype.Date, 0)
	closeDate.Nillable = false
	amount := std("Amount", "Amount", "amount", fieldtype.Currency, 0)
	amount.Precision, amount.Scale = 18, 2
	probability := std("Probability", "Probability (%)", "probability", fieldtype.Percent, 0)
	probability.Precision = 3
	stage := std("StageName", "Stage", "stage_name", fieldtype.Picklist, 255)
	stage.Nillable, stage.RestrictedPicklist = false, false
	var values []string
	for _, s := range OpportunityStages() {
		if s.IsActive {
			values = append(values, s.APIName)
		}
	}
	stage.PicklistValues = picklist(values...)
	typ := std("Type", "Opportunity Type", "type", fieldtype.Picklist, 255)
	typ.PicklistValues = picklist("Existing Business", "New Business")
	source := std("LeadSource", "Lead Source", "lead_source", fieldtype.Picklist, 255)
	source.PicklistValues = picklist("Advertisement", "Employee Referral", "External Referral", "Partner", "Public Relations", "Seminar Internal", "Seminar Partner", "Trade Show", "Web", "Word of mouth", "Other")
	category := std("ForecastCategoryName", "Forecast Category", "forecast_category_name", fieldtype.Picklist, 255)
	category.Createable, category.Updateable = false, false
	category.PicklistValues = picklist("Pipeline", "Best Case", "Commit", "Closed", "Omitted")
	opportunity := []Field{id, name,
		setupLookup("AccountId", "Account ID", "account_id", "Account", "Account", "Opportunities", "Restrict", true, true, true),
		OwnerField(), closeDate, amount, stage, probability, typ, source,
		std("NextStep", "Next Step", "next_step", fieldtype.Text, 255),
		std("Description", "Description", "description", fieldtype.LongTextArea, 32000),
		setupField("IsClosed", "Closed", "is_closed", fieldtype.Checkbox, 0, false, false),
		setupField("IsWon", "Won", "is_won", fieldtype.Checkbox, 0, false, false), category,
		setupLookup("Pricebook2Id", "Price Book ID", "pricebook2_id", "Pricebook2", "Pricebook2", "Opportunities", "Restrict", true, true, true),
		setupField("HasOpportunityLineItem", "Has Line Item", "has_opportunity_line_item", fieldtype.Checkbox, 0, false, false),
		setupLookup("CampaignId", "Campaign ID", "campaign_id", "Campaign", "Campaign", "Opportunities", "SetNull", true, true, true),
		setupLookup("SyncedQuoteId", "Synced Quote", "synced_quote_id", "Quote", "SyncedQuote", "", "SetNull", true, false, true),
	}
	role := std("Role", "Role", "role", fieldtype.Picklist, 255)
	role.PicklistValues = picklist("Business User", "Decision Maker", "Economic Buyer", "Economic Decision Maker", "Evaluator", "Executive Sponsor", "Influencer", "Technical Buyer", "Other")
	roles := []Field{id,
		setupLookup("OpportunityId", "Opportunity ID", "opportunity_id", "Opportunity", "Opportunity", "OpportunityContactRoles", "Cascade", false, true, true),
		setupLookup("ContactId", "Contact ID", "contact_id", "Contact", "Contact", "OpportunityContactRoles", "Cascade", false, true, true), role,
		setupField("IsPrimary", "Primary", "is_primary", fieldtype.Checkbox, 0, false, true),
	}
	historyCategory := category
	historyCategory.Name, historyCategory.Column = "ForecastCategory", "forecast_category"
	historyCategory.PicklistValues = picklist("Pipeline", "BestCase", "Forecast", "Closed", "Omitted")
	history := []Field{id,
		setupLookup("OpportunityId", "Opportunity ID", "opportunity_id", "Opportunity", "Opportunity", "OpportunityHistories", "Cascade", false, false, false),
		stage, amount, probability, closeDate, historyCategory,
		setupLookup("CreatedById", "Created By ID", "created_by_id", "User", "CreatedBy", "", "Restrict", false, false, false),
		setupField("CreatedDate", "Created Date", "created_date", fieldtype.DateTime, 0, false, false),
	}
	for i := range history {
		history[i].Createable, history[i].Updateable = false, false
	}
	objects := []Object{
		{Name: "Opportunity", Searchable: true, Label: "Opportunity", PluralLabel: "Opportunities", Prefix: "006", Table: "opportunities", Fields: opportunity, Createable: true, Updateable: true, Deletable: true},
		{Name: "OpportunityContactRole", Label: "Opportunity Contact Role", PluralLabel: "Opportunity Contact Roles", Prefix: "00K", Table: "opportunity_contact_roles", Fields: roles, Createable: true, Updateable: true, Deletable: true},
		{Name: "OpportunityHistory", Label: "Opportunity History", PluralLabel: "Opportunity Histories", Prefix: "008", Table: "opportunity_history", Fields: history},
	}
	for i := range objects {
		objects[i].Schema, objects[i].Standard, objects[i].Queryable = "public", true, true
		for j := range objects[i].Fields {
			if objects[i].Fields[j].Name != "OwnerId" {
				objects[i].Fields[j] = Complete(objects[i].Fields[j])
			}
		}
	}
	return objects
}

func opportunityStageObject() Object {
	return Object{Name: "OpportunityStage", Label: "Opportunity Stage", PluralLabel: "Opportunity Stages", Table: "opportunity_stages", Prefix: "01J", Fields: []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}},
		setupField("MasterLabel", "Master Label", "master_label", fieldtype.Text, 255, false, false),
		setupField("ApiName", "API Name", "api_name", fieldtype.Text, 255, false, false),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, false),
		setupField("IsClosed", "Closed", "is_closed", fieldtype.Checkbox, 0, false, false),
		setupField("IsWon", "Won", "is_won", fieldtype.Checkbox, 0, false, false),
		setupField("DefaultProbability", "Default Probability", "default_probability", fieldtype.Percent, 0, true, false),
		setupField("ForecastCategoryName", "Forecast Category", "forecast_category_name", fieldtype.Picklist, 255, false, false),
		setupField("SortOrder", "Sort Order", "sort_order", fieldtype.Number, 0, true, false),
	}}
}
