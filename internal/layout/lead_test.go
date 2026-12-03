package layout

import (
	"reflect"
	"testing"
)

func TestLeadDefaultLayout(t *testing.T) {
	b := DefaultBody("Lead")
	want := []Section{
		section("Lead Information", 2, "Name", "OwnerId", "Company", "Status", "Title", "LeadSource", "Email", "Rating", "Phone", "MobilePhone", "Fax", "Website", "Industry", "AnnualRevenue", "NumberOfEmployees"),
		section("Address Information", 1, "Address"),
		section("Description Information", 1, "Description"),
		section("Conversion Information", 2, "IsConverted", "ConvertedDate", "ConvertedAccountId", "ConvertedContactId", "ConvertedOpportunityId"),
	}
	if !reflect.DeepEqual(b.Detail, want) {
		t.Fatalf("detail = %#v", b.Detail)
	}
	if len(b.Related) != 0 {
		t.Fatal(b.Related)
	}
}
