package records

import (
	"encoding/json"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func TestSearchableDescribe(t *testing.T) {
	p := Principal{Catalog: &metadata.Snapshot{Objects: metadata.StandardObjects()}, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	for _, o := range p.Catalog.Objects {
		d, e := Describe(p, o.Name)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := json.Marshal(d)
		if e != nil {
			t.Fatal(e)
		}
		var wire map[string]any
		if e = json.Unmarshal(raw, &wire); e != nil {
			t.Fatal(e)
		}
		want := o.Name == "Account" || o.Name == "Contact" || o.Name == "Opportunity" || o.Name == "Lead" || o.Name == "Product2" || o.Name == "Pricebook2" || o.Name == "Campaign" || o.Name == "Quote" || o.Name == "Task" || o.Name == "Event" || o.Name == "Note"
		if got, ok := wire["searchable"]; !ok || got != want {
			t.Errorf("%s searchable=%v present=%v, want %v", o.Name, got, ok, want)
		}
	}
}
