package metadata

import (
	"salescompel/internal/fieldtype"
	"testing"
)

func TestPersonMirrorOptions(t *testing.T) {
	mask := "AA=="
	fields := []Field{
		{Name: "Key__c", Unique: true, ExternalID: true},
		{Name: "Choice__c", DependentPicklist: true, PicklistValues: []PicklistValue{{ValidFor: &mask}}},
		{Name: "Parent__c", CascadeDelete: true, Options: Options{Kind: fieldtype.MasterDetail, DeleteBehavior: "Cascade"}},
		{Name: "Sum__c", Options: Options{Summary: &Summary{}}},
		{Name: "Seq__c", Options: Options{Kind: fieldtype.AutoNumber}},
	}
	s := Snapshot{PersonAccounts: true, Objects: []Object{{Name: "Contact", Fields: fields}, {Name: "Account"}}}
	loadPersonAccounts(&s)
	for _, name := range []string{"Seq__pc", "Sum__pc"} {
		if _, err := s.Field("Account", name); err == nil {
			t.Error(name)
		}
	}
	key, _ := s.Field("Account", "Key__pc")
	choice, _ := s.Field("Account", "Choice__pc")
	parent, _ := s.Field("Account", "Parent__pc")
	if key.Unique || key.ExternalID || choice.DependentPicklist || choice.PicklistValues[0].ValidFor != nil || fields[1].PicklistValues[0].ValidFor == nil || parent.Kind() != fieldtype.Lookup || parent.CascadeDelete || parent.Options.DeleteBehavior != "SetNull" {
		t.Error("Contact options leaked or source mutated")
	}
}
