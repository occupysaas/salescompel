package platform

import (
	"fmt"
	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"strings"
	"testing"
)

func TestListViewFullColumnsWithHiddenSystemFields(t *testing.T) {
	o := metadata.Object{Name: "Item__c", Queryable: true, Searchable: true, Prefix: "a00"}
	o.Fields = append(o.Fields, metadata.Complete(metadata.Field{Name: "Id", Options: metadata.Options{Kind: fieldtype.Id}}))
	v := listviews.View{FilterScope: "Everything", SortDirection: "ASC", SortField: "Field0__c"}
	for i := range 15 {
		name := fmt.Sprintf("Field%d__c", i)
		o.Fields = append(o.Fields, metadata.Complete(metadata.Field{Name: name, Options: metadata.Options{Kind: fieldtype.Text}}))
		v.Columns = append(v.Columns, name)
	}
	for _, name := range []string{"CreatedDate", "LastModifiedDate", "SystemModstamp"} {
		o.Fields = append(o.Fields, metadata.Complete(metadata.Field{Name: name, Options: metadata.Options{Kind: fieldtype.DateTime}}))
	}
	snap := metadata.Snapshot{Objects: []metadata.Object{o}}
	p := Principal{Tenant: "t", User: "u", Catalog: &snap, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	prepared, q, _, e := prepareListView(p, o, v, nil)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(q, "SystemModstamp") || len(listViewColumns(p, o, prepared)) != 19 {
		t.Fatal(q, listViewColumns(p, o, prepared))
	}
}
