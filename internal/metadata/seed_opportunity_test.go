package metadata

import (
	"reflect"
	"testing"
)

func TestOpportunityStagesMatchRecord(t *testing.T) {
	want := []Stage{
		{"Prospecting", "Prospecting", 1, 10, false, false, "Pipeline"},
		{"Qualification", "Qualification", 2, 10, false, false, "Pipeline"},
		{"Needs Analysis", "Needs Analysis", 3, 20, false, false, "Pipeline"},
		{"Value Proposition", "Value Proposition", 4, 50, false, false, "Pipeline"},
		{"ID Decision Makers", "ID Decision Makers", 5, 60, false, false, "Pipeline"},
		{"Perception Analysis", "Perception Analysis", 6, 70, false, false, "Best Case"},
		{"Proposal/Price Quote", "Proposal/Price Quote", 7, 75, false, false, "Best Case"},
		{"Negotiation/Review", "Negotiation/Review", 8, 90, false, false, "Commit"},
		{"Closed Won", "Closed Won", 9, 100, true, true, "Closed"},
		{"Closed Lost", "Closed Lost", 10, 0, true, false, "Omitted"},
	}
	if !reflect.DeepEqual(OpportunityStages(), want) {
		t.Fatalf("stages = %#v", OpportunityStages())
	}
}

func TestOpportunityCatalogShape(t *testing.T) {
	objects := OpportunityObjects()
	if len(objects) != 3 {
		t.Fatal(objects)
	}
	for i, w := range []struct{ name, prefix, table string }{
		{"Opportunity", "006", "opportunities"}, {"OpportunityContactRole", "00K", "opportunity_contact_roles"}, {"OpportunityHistory", "008", "opportunity_history"},
	} {
		o := objects[i]
		if o.Name != w.name || o.Prefix != w.prefix || o.Table != w.table || o.Schema != "public" || !o.Standard {
			t.Fatal(o)
		}
		for _, f := range o.Fields {
			if o.Name == "OpportunityHistory" || f.Name == "IsClosed" || f.Name == "IsWon" || f.Name == "ForecastCategoryName" {
				if f.Createable || f.Updateable {
					t.Fatal(o.Name, f.Name, "writable")
				}
			}
			if o.Name == "Opportunity" && f.Name == "AccountId" && f.Options.DeleteBehavior != "Restrict" {
				t.Fatal(f)
			}
			if o.Name == "Opportunity" && f.Name == "StageName" {
				var got, want []string
				for _, v := range f.PicklistValues {
					got = append(got, v.Value)
				}
				for _, s := range OpportunityStages() {
					want = append(want, s.APIName)
				}
				if !reflect.DeepEqual(got, want) || !f.RestrictedPicklist || f.Nillable {
					t.Fatal(f)
				}
			}
			if i > 0 && f.Name == "OwnerId" {
				t.Fatal(o.Name, "has owner")
			}
		}
	}
}
