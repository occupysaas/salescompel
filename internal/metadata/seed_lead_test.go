package metadata

import (
	"reflect"
	"testing"
)

// D37-01–03: catches missing catalog fields, write access to conversion state,
// and accidentally borrowing Opportunity's differently spelled lead sources.
func TestLeadSeed(t *testing.T) {
	var lead Object
	for _, o := range StandardObjects() {
		if o.Name == "Lead" {
			lead = o
		}
	}
	if lead.Name == "" {
		t.Fatal("Lead missing from standard catalog")
	}
	if lead.Prefix != "00Q" || !lead.Searchable {
		t.Fatal(lead)
	}
	fields := map[string]Field{}
	for _, f := range lead.Fields {
		fields[f.Name] = f
	}
	// 31 Lead fields (three of them Plan 80's) plus the six audit fields (Plan 30).
	if len(fields) != 37 {
		t.Fatalf("fields=%d want 37", len(fields))
	}
	for _, tc := range []struct {
		name, typ string
		length    int
	}{
		{"Salutation", "picklist", 40}, {"FirstName", "string", 40}, {"LastName", "string", 80}, {"Name", "string", 121},
		{"Title", "string", 128}, {"Company", "string", 255}, {"Email", "email", 80}, {"Phone", "phone", 40}, {"Website", "url", 255},
		{"Status", "picklist", 255}, {"LeadSource", "picklist", 255}, {"Industry", "picklist", 255}, {"Rating", "picklist", 255},
		{"AnnualRevenue", "currency", 0}, {"NumberOfEmployees", "int", 0}, {"Street", "textarea", 255}, {"City", "string", 40},
		{"State", "string", 80}, {"PostalCode", "string", 20}, {"Country", "string", 80}, {"Description", "textarea", 32000},
		{"OwnerId", "reference", 18}, {"IsConverted", "boolean", 0}, {"ConvertedDate", "date", 0},
		{"ConvertedAccountId", "reference", 18}, {"ConvertedContactId", "reference", 18}, {"ConvertedOpportunityId", "reference", 18}, {"Id", "id", 0},
		{"HasOptedOutOfEmail", "boolean", 0}, {"EmailBouncedDate", "datetime", 0}, {"EmailBouncedReason", "string", 255},
	} {
		f, ok := fields[tc.name]
		if !ok || f.Type != tc.typ || f.Length != tc.length {
			t.Errorf("%s=%+v", tc.name, f)
		}
	}
	for _, name := range []string{"Name", "IsConverted", "ConvertedDate", "ConvertedAccountId", "ConvertedContactId", "ConvertedOpportunityId"} {
		f := fields[name]
		if f.Createable || f.Updateable {
			t.Errorf("%s writable", name)
		}
	}
	if fields["LastName"].Nillable || fields["Company"].Nillable || fields["Status"].DefaultValue != "New" || !fields["Name"].Options.Generated {
		t.Fatal("required/default/compound flags incorrect")
	}
	for name, want := range map[string][]string{
		"Status":     {"New", "Contacted", "Nurturing", "Qualified", "Unqualified"},
		"Salutation": {"Mr.", "Ms.", "Mrs.", "Dr.", "Prof.", "Mx."},
		"LeadSource": {"Advertisement", "Employee Referral", "External Referral", "Partner", "Public Relations", "Seminar - Internal", "Seminar - Partner", "Trade Show", "Web", "Word of mouth", "Other"},
		"Rating":     {"Hot", "Warm", "Cold"},
		"Industry":   {"Agriculture", "Apparel", "Banking", "Biotechnology", "Chemicals", "Communications", "Construction", "Consulting", "Education", "Electronics", "Energy", "Engineering", "Entertainment", "Environmental", "Finance", "Food & Beverage", "Government", "Healthcare", "Hospitality", "Insurance", "Machinery", "Manufacturing", "Media", "Not For Profit", "Other", "Recreation", "Retail", "Shipping", "Technology", "Telecommunications", "Transportation", "Utilities"},
	} {
		var got []string
		for _, v := range fields[name].PicklistValues {
			if !v.Active {
				t.Errorf("inactive %s", name)
			}
			got = append(got, v.Value)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s=%v", name, got)
		}
	}
}

func TestLeadStatuses(t *testing.T) {
	defaults, converted := 0, 0
	for i, s := range LeadStatuses() {
		if s.SortOrder != i+1 || s.Label != s.APIName || !s.IsActive {
			t.Fatal(s)
		}
		if s.IsDefault {
			defaults++
			if s.APIName != "New" {
				t.Fatal(s)
			}
		}
		if s.IsConverted {
			converted++
			if s.APIName != "Qualified" {
				t.Fatal(s)
			}
		}
	}
	if defaults != 1 || converted != 1 {
		t.Fatal(defaults, converted)
	}
}
