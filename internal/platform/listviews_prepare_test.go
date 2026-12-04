package platform

import (
	"context"
	"errors"
	"fmt"
	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	soqleng "salescompel/internal/soql"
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

func TestListViewEngineErrorsAreFixed(t *testing.T) {
	o := metadata.Object{Name: "Item__c", Queryable: true, Searchable: true, Prefix: "a00", Fields: []metadata.Field{
		metadata.Complete(metadata.Field{Name: "Id", Options: metadata.Options{Kind: fieldtype.Id}}),
		metadata.Complete(metadata.Field{Name: "Name", Options: metadata.Options{Kind: fieldtype.Text}}),
		metadata.Complete(metadata.Field{Name: "Number__c", Precision: 2, Scale: 0, Options: metadata.Options{Kind: fieldtype.Number}}),
	}}
	snap := metadata.Snapshot{Objects: []metadata.Object{o}}
	p := Principal{Tenant: "t", User: "u", Catalog: &snap, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	v := listviews.View{Columns: []string{"Name"}, SortField: "Name", SortDirection: "ASC", FilterScope: "Everything", Filters: []listviews.Filter{{Field: "Number__c", Operation: "equals", Value: "987654321"}}}
	_, _, _, bindError := prepareListView(p, o, v, nil)
	query, e := soqleng.Parse("SELECT Missing FROM Item__c")
	if e != nil {
		t.Fatal(e)
	}
	_, runError := runListViewQuery(context.Background(), &Store{}, p, query)
	for _, e := range []error{bindError, runError} {
		var api *APIError
		if !errors.As(e, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "Invalid list view query" {
			t.Fatalf("engine error escaped boundary: %v", e)
		}
	}
}
