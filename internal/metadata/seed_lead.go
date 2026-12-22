package metadata

import "salescompel/internal/fieldtype"

// LeadObjects implements D37-02–03 with the controller's R2/R3 exceptions.
func LeadObjects() []Object {
	first := std("FirstName", "First Name", "first_name", fieldtype.Text, 40)
	last := std("LastName", "Last Name", "last_name", fieldtype.Text, 80)
	last.Nillable = false
	salutation := std("Salutation", "Salutation", "salutation", fieldtype.Picklist, 40)
	salutation.PicklistValues = picklist("Mr.", "Ms.", "Mrs.", "Dr.", "Prof.", "Mx.")
	first.CompoundFieldName, last.CompoundFieldName, salutation.CompoundFieldName = ptr("Name"), ptr("Name"), ptr("Name")
	name := Field{Name: "Name", Label: "Full Name", Column: "name", Length: 121, NameField: true, Options: Options{Kind: fieldtype.PersonName, Generated: true, Components: []string{"Salutation", "FirstName", "LastName"}}}
	company := std("Company", "Company", "company", fieldtype.Text, 255)
	company.Nillable = false
	status := std("Status", "Status", "status", fieldtype.Picklist, 255)
	status.Nillable = false
	for _, s := range LeadStatuses() {
		if s.IsActive {
			status.PicklistValues = append(status.PicklistValues, PicklistValue{Value: s.APIName, Label: s.Label, Active: true, DefaultValue: s.IsDefault})
			if s.IsDefault {
				status.DefaultValue = s.APIName
			}
		}
	}
	source := std("LeadSource", "Lead Source", "lead_source", fieldtype.Picklist, 255)
	source.PicklistValues = picklist("Advertisement", "Employee Referral", "External Referral", "Partner", "Public Relations", "Seminar - Internal", "Seminar - Partner", "Trade Show", "Web", "Word of mouth", "Other")
	industry := std("Industry", "Industry", "industry", fieldtype.Picklist, 255)
	industry.PicklistValues = picklist("Agriculture", "Apparel", "Banking", "Biotechnology", "Chemicals", "Communications", "Construction", "Consulting", "Education", "Electronics", "Energy", "Engineering", "Entertainment", "Environmental", "Finance", "Food & Beverage", "Government", "Healthcare", "Hospitality", "Insurance", "Machinery", "Manufacturing", "Media", "Not For Profit", "Other", "Recreation", "Retail", "Shipping", "Technology", "Telecommunications", "Transportation", "Utilities")
	rating := std("Rating", "Rating", "rating", fieldtype.Picklist, 255)
	rating.PicklistValues = picklist("Hot", "Warm", "Cold")
	revenue := std("AnnualRevenue", "Annual Revenue", "annual_revenue", fieldtype.Currency, 0)
	revenue.Precision = 18
	employees := std("NumberOfEmployees", "Employees", "number_of_employees", fieldtype.Number, 0)
	employees.Type, employees.Digits = "int", 8
	fields := []Field{{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}, salutation, first, last, name,
		std("Title", "Title", "title", fieldtype.Text, 128), company, std("Email", "Email", "email", fieldtype.Email, 80), std("Phone", "Phone", "phone", fieldtype.Phone, 40), std("Website", "Website", "website", fieldtype.Url, 255), status, source, industry, rating, revenue, employees,
		std("Street", "Street", "street", fieldtype.TextArea, 255), std("City", "City", "city", fieldtype.Text, 40), std("State", "State/Province", "state", fieldtype.Text, 80), std("PostalCode", "Zip/Postal Code", "postal_code", fieldtype.Text, 20), std("Country", "Country", "country", fieldtype.Text, 80), std("Description", "Description", "description", fieldtype.LongTextArea, 32000), OwnerField(),
		setupField("IsConverted", "Converted", "is_converted", fieldtype.Checkbox, 0, false, false), setupField("ConvertedDate", "Converted Date", "converted_date", fieldtype.Date, 0, true, false),
		setupLookup("ConvertedAccountId", "Converted Account ID", "converted_account_id", "Account", "ConvertedAccount", "ConvertedLeads", "SetNull", true, false, false),
		setupLookup("ConvertedContactId", "Converted Contact ID", "converted_contact_id", "Contact", "ConvertedContact", "ConvertedLeads", "SetNull", true, false, false),
		setupLookup("ConvertedOpportunityId", "Converted Opportunity ID", "converted_opportunity_id", "Opportunity", "ConvertedOpportunity", "ConvertedLeads", "SetNull", true, false, false),
	}
	fields = append(fields, personEmailFields("Lead")...)
	for i := range fields {
		if fields[i].Name != "OwnerId" {
			fields[i] = Complete(fields[i])
		}
	}
	return []Object{{Name: "Lead", Label: "Lead", PluralLabel: "Leads", Prefix: "00Q", Schema: "public", Table: "leads", Standard: true, Searchable: true, Queryable: true, Createable: true, Updateable: true, Deletable: true, Fields: fields}}
}
