package reports

import (
	"reflect"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"testing"
)

// spec: rpt-07
func TestRestoreHiddenKeepsVisibleEdits(t *testing.T) {
	old := []string{"Hidden", "Name"}
	next := []string{"Other"}
	got := restoreHidden(old, next, func(v string) string { return v }, func(v string) bool { return v == "Hidden" })
	if !reflect.DeepEqual(got, []string{"Hidden", "Other"}) {
		t.Fatalf("visible edit lost: %v", got)
	}
	got = restoreHidden(old, []string{"hidden", "Other"}, func(v string) string { return v }, func(v string) bool { return v == "Hidden" })
	if !reflect.DeepEqual(got, []string{"Hidden", "Other"}) {
		t.Fatalf("hidden duplicate: %v", got)
	}
}

// spec: rpt-07
func TestReportUpdateCanRemoveDeletedPaths(t *testing.T) {
	old := definition()
	old.Filters = []listviews.Filter{{Field: "Deleted__c", Operation: "equals", Value: "old"}}
	next := definition()
	p := policy.Principal{Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	got := keepHidden(catalog(), p, old, next)
	if len(got.Filters) != 0 {
		t.Fatalf("deleted path cannot be explicitly repaired: %+v", got.Filters)
	}
}

// spec: rpt-07, rpt-03
func TestReportUpdateKeepsHiddenLookupDisplay(t *testing.T) {
	snap := catalog()
	snap.Objects[1].Fields = append(snap.Objects[1].Fields, metadata.Field{Name: "Id", Type: "id"}, metadata.Field{Name: "Name", Type: "string"})
	p := policy.Principal{Perms: policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}, Fields: map[string]policy.FieldAccess{"Opportunity.AccountId": {Read: true}}})}
	old := definition()
	old.Columns = []string{"AccountId"}
	path, e := ResolvePath(snap, snap.Objects[0], "AccountId")
	if e != nil || !readable(path, p.Perms) {
		t.Fatalf("lookup itself must be readable: %v", e)
	}
	next := definition()
	next.Columns = []string{"Name"}
	got := keepHidden(snap, p, old, next)
	if !reflect.DeepEqual(got.Columns, []string{"AccountId", "Name"}) {
		t.Fatalf("hidden lookup display removed: %v", got.Columns)
	}
}

// The same presentation transform can be applied to List's already loaded rows.
func TestRedactLoadedReport(t *testing.T) {
	p := policy.Principal{Perms: policy.Union(policy.PermissionSet{
		Objects: map[string]policy.ObjectAccess{},
	})}
	r := Report{Definition: definition()}
	r.Definition.Filters = []listviews.Filter{{Field: "Amount", Operation: "equals", Value: "secret"}}
	Redact(catalog(), p, &r)
	if r.Definition.Filters[0].Value != "" || !reflect.DeepEqual(r.HiddenPaths, []string{"Name", "Amount"}) {
		t.Fatalf("%+v", r)
	}
}
