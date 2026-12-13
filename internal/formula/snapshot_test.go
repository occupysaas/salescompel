package formula

import (
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"strings"
)

func probeSnapshot() *metadata.Snapshot {
	field := func(name string, k fieldtype.Kind) metadata.Field {
		return metadata.Field{Name: name, Column: strings.ToLower(name), Options: metadata.Options{Kind: k}}
	}
	lookup := func(name, rel, target string) metadata.Field {
		f := field(name, fieldtype.Lookup)
		f.ReferenceTo = []string{target}
		f.RelationshipName = &rel
		return f
	}
	probe := metadata.Object{Name: "Probe__c", Fields: []metadata.Field{
		field("Num__c", fieldtype.Number), field("Cur__c", fieldtype.Currency), field("Pct__c", fieldtype.Percent), field("Text__c", fieldtype.Text), field("Date__c", fieldtype.Date), field("DateTime__c", fieldtype.DateTime), field("Check__c", fieldtype.Checkbox), field("Pick__c", fieldtype.Picklist), field("Multi__c", fieldtype.MultiselectPicklist), lookup("Account__c", "Account__r", "Account")}}
	account := metadata.Object{Name: "Account", Fields: []metadata.Field{field("Acct_Num__c", fieldtype.Number), field("Name", fieldtype.Text), field("Cur_Parent__c", fieldtype.Currency), lookup("ParentId", "Parent", "Account")}}
	user := metadata.Object{Name: "User", Fields: []metadata.Field{field("Alias", fieldtype.Text), lookup("ManagerId", "Manager", "User")}}
	for _, o := range []*metadata.Object{&probe, &account} {
		for _, r := range []string{"Owner", "CreatedBy", "LastModifiedBy"} {
			o.Fields = append(o.Fields, lookup(r+"Id", r, "User"))
		}
	}
	return &metadata.Snapshot{Objects: []metadata.Object{probe, account, user}}
}
