package metadata

import "salescompel/internal/fieldtype"

// CampaignObjects defines campaigns and their two controlled child objects.
func CampaignObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	name := setupField("Name", "Campaign Name", "name", fieldtype.Text, 80, false, true)
	name.NameField = true
	choice := func(name, column string, values ...string) Field {
		f := std(name, name, column, fieldtype.Picklist, 255)
		f.PicklistValues = picklist(values...)
		f.DefaultValue = values[0]
		f.PicklistValues[0].DefaultValue = true
		return f
	}
	typ := choice("Type", "type", "Advertisement", "Email", "Telemarketing", "Banner Ads", "Seminar / Conference", "Public Relations", "Partners", "Referral Program", "Other")
	status := choice("Status", "status", "Planned", "In Progress", "Completed", "Aborted")
	integer := func(name, label, col string, edit bool) Field {
		f := setupField(name, label, col, fieldtype.Number, 0, edit, edit)
		f.Type, f.Digits = "int", 9
		return f
	}
	money := func(name, label, col string, edit bool) Field {
		f := setupField(name, label, col, fieldtype.Currency, 0, edit, edit)
		f.Precision, f.Scale = 18, 2
		return f
	}
	response := setupField("ExpectedResponse", "Expected Response", "expected_response", fieldtype.Percent, 0, true, true)
	response.Precision, response.Scale = 8, 2
	sent := setupField("NumberSent", "Number Sent", "number_sent", fieldtype.Number, 0, true, true)
	sent.Precision = 18
	campaign := []Field{
		id,
		name,
		OwnerField(),
		setupLookup("ParentId", "Parent Campaign ID", "parent_id", "Campaign", "Parent", "ChildCampaigns", "SetNull", true, true, true),
		typ,
		status,
		setupField("StartDate", "Start Date", "start_date", fieldtype.Date, 0, true, true),
		setupField("EndDate", "End Date", "end_date", fieldtype.Date, 0, true, true),
		money("ExpectedRevenue", "Expected Revenue", "expected_revenue", true),
		money("BudgetedCost", "Budgeted Cost", "budgeted_cost", true),
		money("ActualCost", "Actual Cost", "actual_cost", true),
		response,
		sent,
		setupField("IsActive", "Is Active", "is_active", fieldtype.Checkbox, 0, true, true),
		setupField("Description", "Description", "description", fieldtype.LongTextArea, 32000, true, true),
		integer("NumberOfLeads", "Number Of Leads", "number_of_leads", false),
		integer("NumberOfConvertedLeads", "Number Of Converted Leads", "number_of_converted_leads", false),
		integer("NumberOfContacts", "Number Of Contacts", "number_of_contacts", false),
		integer("NumberOfResponses", "Number Of Responses", "number_of_responses", false),
		integer("NumberOfOpportunities", "Number Of Opportunities", "number_of_opportunities", false),
		integer("NumberOfWonOpportunities", "Number Of Won Opportunities", "number_of_won_opportunities", false),
		money("AmountAllOpportunities", "Amount All Opportunities", "amount_all_opportunities", false),
		money("AmountWonOpportunities", "Amount Won Opportunities", "amount_won_opportunities", false),
	}
	statuses := []Field{
		id,
		setupLookup("CampaignId", "Campaign ID", "campaign_id", "Campaign", "Campaign", "CampaignMemberStatuses", "Cascade", false, true, false),
		setupField("Label", "Label", "label", fieldtype.Text, 255, false, true),
		integer("SortOrder", "Sort Order", "sort_order", true),
		setupField("IsDefault", "Is Default", "is_default", fieldtype.Checkbox, 0, true, true),
		setupField("HasResponded", "Has Responded", "has_responded", fieldtype.Checkbox, 0, true, true),
	}
	members := []Field{
		id,
		setupLookup("CampaignId", "Campaign ID", "campaign_id", "Campaign", "Campaign", "CampaignMembers", "Cascade", false, true, false),
		setupLookup("LeadId", "Lead ID", "lead_id", "Lead", "Lead", "CampaignMembers", "Cascade", true, true, false),
		setupLookup("ContactId", "Contact ID", "contact_id", "Contact", "Contact", "CampaignMembers", "Cascade", true, true, false),
		setupField("Status", "Status", "status", fieldtype.Picklist, 0, true, true),
		setupField("HasResponded", "Has Responded", "has_responded", fieldtype.Checkbox, 0, true, false),
		setupField("FirstRespondedDate", "First Responded Date", "first_responded_date", fieldtype.Date, 0, true, false),
		setupField("Name", "Name", "name", fieldtype.Text, 511, true, false),
		setupField("FirstName", "First Name", "first_name", fieldtype.Text, 255, true, false),
		setupField("LastName", "Last Name", "last_name", fieldtype.Text, 255, true, false),
		setupField("Salutation", "Salutation", "salutation", fieldtype.Picklist, 255, true, false),
		setupField("Title", "Title", "title", fieldtype.Text, 128, true, false),
		setupField("Street", "Street", "street", fieldtype.TextArea, 255, true, false),
		setupField("City", "City", "city", fieldtype.Text, 40, true, false),
		setupField("State", "State", "state", fieldtype.Text, 80, true, false),
		setupField("Country", "Country", "country", fieldtype.Text, 80, true, false),
		setupField("PostalCode", "Postal Code", "postal_code", fieldtype.Text, 20, true, false),
		setupField("Email", "Email", "email", fieldtype.Email, 80, true, false),
		setupField("Phone", "Phone", "phone", fieldtype.Phone, 40, true, false),
		setupField("Fax", "Fax", "fax", fieldtype.Phone, 40, true, false),
		setupField("MobilePhone", "Mobile Phone", "mobile_phone", fieldtype.Phone, 40, true, false),
		setupField("Description", "Description", "description", fieldtype.LongTextArea, 32000, true, false),
		setupField("DoNotCall", "Do Not Call", "do_not_call", fieldtype.Checkbox, 0, true, false),
		setupField("HasOptedOutOfEmail", "Has Opted Out Of Email", "has_opted_out_of_email", fieldtype.Checkbox, 0, true, false),
		setupField("HasOptedOutOfFax", "Has Opted Out Of Fax", "has_opted_out_of_fax", fieldtype.Checkbox, 0, true, false),
		setupField("LeadSource", "Lead Source", "lead_source", fieldtype.Picklist, 255, true, false),
		setupField("CompanyOrAccount", "Company Or Account", "company_or_account", fieldtype.Text, 255, true, false),
		setupField("Type", "Type", "type", fieldtype.Text, 40, true, false),
		setupField("LeadOrContactId", "Lead Or Contact Id", "lead_or_contact_id", fieldtype.Text, 18, true, false),
		setupLookup("LeadOrContactOwnerId", "Lead or Contact Owner ID", "lead_or_contact_owner_id", "User", "LeadOrContactOwner", "", "Restrict", true, false, false),
		setupField("CreatedDate", "Created Date", "created_date", fieldtype.DateTime, 0, false, false),
	}
	objects := []Object{
		{Name: "Campaign", Label: "Campaign", PluralLabel: "Campaigns", Table: "campaigns", Prefix: "701", Searchable: true, Fields: campaign},
		{Name: "CampaignMemberStatus", Label: "Campaign Member Status", PluralLabel: "Campaign Member Statuses", Table: "campaign_member_statuses", Prefix: "01Y", Fields: statuses},
		{Name: "CampaignMember", Label: "Campaign Member", PluralLabel: "Campaign Members", Table: "campaign_members", Prefix: "00v", Fields: members},
	}
	for i := range objects {
		o := &objects[i]
		o.Standard, o.Queryable, o.Createable, o.Updateable, o.Deletable = true, true, true, true, true
		o.Schema = "public"
		for j, f := range o.Fields {
			if f.Name != "OwnerId" {
				o.Fields[j] = Complete(f)
			}
		}
	}
	return objects
}
