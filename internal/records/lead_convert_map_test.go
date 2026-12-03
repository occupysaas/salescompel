package records

import (
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

func TestQuarterEnd(t *testing.T) {
	for day, want := range map[string]string{
		"2026-01-01": "2026-03-31", "2026-03-31": "2026-03-31", "2026-04-01": "2026-06-30", "2026-06-30": "2026-06-30",
		"2026-08-15": "2026-09-30", "2026-10-01": "2026-12-31", "2026-12-31": "2026-12-31", "2028-02-29": "2028-03-31",
	} {
		d, e := time.Parse(time.DateOnly, day)
		if e != nil {
			t.Fatal(e)
		}
		if got := quarterEnd(d).Format(time.DateOnly); got != want {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
}

// Every mapped value fits its target: same picklist values, no shorter text,
// no smaller number. Opportunity.Name is the documented exception and is not
// in these tables.
func TestLeadMappingFits(t *testing.T) {
	snap := metadata.Snapshot{Objects: metadata.StandardObjects()}
	lead, e := snap.Object("Lead")
	if e != nil {
		t.Fatal(e)
	}
	for object, mapping := range map[string][]fieldMap{"Account": leadAccountMap, "Contact": leadContactMap, "Opportunity": leadOpportunityMap} {
		target, e := snap.Object(object)
		if e != nil {
			t.Fatal(e)
		}
		for _, m := range mapping {
			from, okFrom := objectField(lead, m.from)
			to, okTo := objectField(target, m.to)
			if !okFrom || !okTo {
				t.Errorf("%s: %v names an unknown field", object, m)
				continue
			}
			if from.Options.Kind != to.Options.Kind || to.Length < from.Length || to.Precision < from.Precision || to.Digits < from.Digits || to.RestrictedPicklist || !to.Createable || !to.Updateable {
				t.Errorf("%s: %v does not fit: %+v -> %+v", object, m, from, to)
			}
		}
	}
}

func TestMappedValues(t *testing.T) {
	snap := metadata.Snapshot{Objects: metadata.StandardObjects()}
	lead, _ := snap.Object("Lead")
	account, _ := snap.Object("Account")
	values := map[string]any{"Phone": "1", "Website": "w", "Rating": "Hot", "City": "Berlin", "Country": "Germany", "Industry": nil, "Fax": ""}
	admin := Principal{Catalog: &snap, Perms: policytest.Admin()}
	got := mappedValues(admin, lead, values, account, leadAccountMap, nil)
	if len(got) != 5 || got["Phone"] != "1" || got["BillingCity"] != "Berlin" {
		t.Fatal(got)
	}
	// An existing record only gains values for its empty fields.
	got = mappedValues(admin, lead, values, account, leadAccountMap, map[string]any{"Phone": "2", "BillingCity": "Munich", "Website": ""})
	if len(got) != 3 || got["Website"] != "w" || got["Rating"] != "Hot" || got["BillingCountry"] != "Germany" {
		t.Fatal(got)
	}
	// Unreadable sources and targets that can't be edited are left out.
	crud := policy.ObjectAccess{Read: true, Create: true, Edit: true}
	limited := Principal{Catalog: &snap, Perms: policy.Union(policy.PermissionSet{
		Objects: map[string]policy.ObjectAccess{"Lead": crud, "Account": crud},
		Fields: map[string]policy.FieldAccess{
			"Lead.Phone": {Read: true}, "Account.Phone": {Read: true, Edit: true},
			"Lead.Website": {Read: true}, "Account.Website": {Read: true},
			"Account.Rating": {Read: true, Edit: true},
		},
	})}
	got = mappedValues(limited, lead, values, account, leadAccountMap, nil)
	if len(got) != 1 || got["Phone"] != "1" {
		t.Fatal(got)
	}
}
