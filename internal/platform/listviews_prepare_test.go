package platform

import (
	"context"
	"errors"
	"fmt"
	"salescompel/internal/contract"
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

// A Recent list at its cap of 200 ids binds, though its ids as text take more
// than SOQL's 4,000 characters of WHERE clause: REST results and the UI API
// list readers share this path. The binder still checks the ids, so a list
// past SOQL's 1,000 IN values fails with the fixed body.
func TestListViewRecentAtItsCap(t *testing.T) {
	t.Parallel()
	o := metadata.Object{Name: "Account", Queryable: true, Searchable: true, Prefix: "001", Fields: []metadata.Field{
		metadata.Complete(metadata.Field{Name: "Id", Options: metadata.Options{Kind: fieldtype.Id}}),
		metadata.Complete(metadata.Field{Name: "Name", Options: metadata.Options{Kind: fieldtype.Text}}),
	}}
	snap := metadata.Snapshot{Objects: []metadata.Object{o}}
	p := Principal{Tenant: "t", User: "u", Catalog: &snap, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("001%012dAAA", i+1)
		}
		return out
	}
	view := func(recent []string) listviews.View {
		return listviews.View{Builtin: "Recent", Columns: []string{"Name"}, SortField: "Name", SortDirection: "ASC", FilterScope: "Everything", RecentIDs: recent}
	}
	capped := ids(200)
	prepared, q, ast, e := prepareListView(p, o, view(capped), nil)
	if e != nil {
		t.Fatal(e)
	}
	in, ok := ast.Where.(*soqleng.In)
	if !ok || len(in.Values) != 200 || len(prepared.RecentIDs) != 200 {
		t.Fatalf("%#v", ast.Where)
	}
	for i, id := range capped {
		if in.Values[i].Text != id || !strings.Contains(q, "'"+id+"'") {
			t.Fatalf("id %d missing", i)
		}
	}
	_, _, _, e = prepareListView(p, o, view(ids(1001)), nil)
	var api *APIError
	if !errors.As(e, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "Invalid list view query" {
		t.Fatalf("1,001 ids: %v", e)
	}
}

// The binder checks the ids ExpandRecent puts into the tree as it checks
// query text: SOQL's 1,000 IN values, and each id against the object.
func TestListViewRecentIDsStillBound(t *testing.T) {
	t.Parallel()
	o := metadata.Object{Name: "Account", Queryable: true, Searchable: true, Prefix: "001", Fields: []metadata.Field{
		metadata.Complete(metadata.Field{Name: "Id", Options: metadata.Options{Kind: fieldtype.Id}}),
		metadata.Complete(metadata.Field{Name: "Name", Options: metadata.Options{Kind: fieldtype.Text}}),
	}}
	snap := metadata.Snapshot{Objects: []metadata.Object{o}}
	p := Principal{Tenant: "t", User: "u", Catalog: &snap, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	bind := func(ids []string) error {
		v := listviews.View{Builtin: "Recent", Columns: []string{"Name"}, SortField: "Name", SortDirection: "ASC", FilterScope: "Everything", RecentIDs: ids}
		text, e := listviews.Compile(o, listviews.RecentTemplate(v), "u", nil)
		if e != nil {
			t.Fatal(e)
		}
		q, e := soqleng.Parse(text)
		if e != nil {
			t.Fatal(e)
		}
		if e := listviews.ExpandRecent(q, ids); e != nil {
			t.Fatal(e)
		}
		_, e = soqleng.Bind(q, snap, p, nil)
		return e
	}
	ids := make([]string, 1001)
	for i := range ids {
		ids[i] = fmt.Sprintf("001%012dAAA", i+1)
	}
	if e := bind(ids[:200]); e != nil {
		t.Fatal(e)
	}
	code := func(e error) string {
		var api *contract.APIError
		if !errors.As(e, &api) {
			return fmt.Sprint(e)
		}
		return api.Code
	}
	if c := code(bind(ids)); c != "QUERY_TOO_COMPLICATED" {
		t.Fatalf("1,001 ids: %s", c)
	}
	// A Contact id at position 1 is no Account id.
	other := []string{ids[0], "003000000000001AAA"}
	if c := code(bind(other)); c != "INVALID_QUERY_FILTER_OPERATOR" {
		t.Fatalf("other object's id: %s", c)
	}
}
