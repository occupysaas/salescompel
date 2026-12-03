package metadata

import (
	"reflect"
	"testing"
)

func TestOpportunityStagesMatchRecord(t *testing.T) {
	want := []Stage{
		{"Qualify", "Qualify", stageInt(1), stageInt(10), false, false, "Pipeline", true},
		{"Meet & Present", "Meet & Present", stageInt(2), stageInt(25), false, false, "Pipeline", true},
		{"Propose", "Propose", stageInt(3), stageInt(50), false, false, "Pipeline", true},
		{"Negotiate", "Negotiate", stageInt(4), stageInt(75), false, false, "Pipeline", true},
		{"Closed Won", "Closed Won", stageInt(5), stageInt(100), true, true, "Closed", true},
		{"Closed Lost", "Closed Lost", stageInt(6), stageInt(0), true, false, "Omitted", true},
	}
	for _, name := range []string{"Prospecting", "Qualification", "Needs Analysis", "Value Proposition", "Id. Decision Makers", "Perception Analysis", "Proposal/Price Quote", "Negotiation/Review"} {
		want = append(want, Stage{name, name, nil, nil, false, false, "Closed", false})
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
			if (o.Name == "Opportunity" || o.Name == "OpportunityHistory") && f.Name == "StageName" {
				var got, want []string
				for _, v := range f.PicklistValues {
					got = append(got, v.Value)
				}
				for _, s := range OpportunityStages() {
					if s.IsActive {
						want = append(want, s.APIName)
					}
				}
				if !reflect.DeepEqual(got, want) || f.RestrictedPicklist || f.Nillable {
					t.Fatal(f)
				}
			}
			if i > 0 && f.Name == "OwnerId" {
				t.Fatal(o.Name, "has owner")
			}
		}
	}
}
