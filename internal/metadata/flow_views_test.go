package metadata

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

// The flow views are queryable, read-only, not retrieveable by ID and carry
// only the fields this plan can fill (D3, D4). The catalog gets each once.
func TestFlowViewObjects(t *testing.T) {
	want := map[string][]string{
		FlowDefinitionViewObject: {"Id", "DurableId", "ApiName", "Label", "Description", "ActiveVersionId", "LatestVersionId", "IsActive",
			"IsOutOfDate", "ProcessType", "TriggerType", "RecordTriggerType", "TriggerOrder", "VersionNumber", "ApiVersion"},
		FlowVersionViewObject: {"Id", "DurableId", "FlowDefinitionViewId", "VersionNumber", "Status", "Label", "Description", "ProcessType",
			"RunInMode", "ApiVersion"},
	}
	s := Snapshot{Tenant: "t1", Objects: StandardObjects()}
	addFlowViews(&s)
	addFlowViews(&s)
	count := 0
	for _, o := range s.Objects {
		if IsFlowView(o.Name) {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("%d flow views in the catalog", count)
	}
	for name, fields := range want {
		o, err := s.Object(name)
		if err != nil {
			t.Fatal(err)
		}
		if o.Tenant != "t1" || o.Prefix != "" || !o.Queryable || o.Createable || o.Updateable || o.Deletable || o.Searchable ||
			o.Replicateable || o.Undeletable || len(o.ChildRelationships) != 0 || o.Retrieveable == nil || *o.Retrieveable {
			t.Fatalf("%s flags %+v", name, o)
		}
		var got []string
		for _, f := range o.Fields {
			got = append(got, f.Name)
			if f.Createable || f.Updateable || len(f.ReferenceTo) != 0 || f.RelationshipName != nil {
				t.Fatalf("%s.%s is writable or a relationship: %+v", name, f.Name, f)
			}
		}
		sort.Strings(got)
		sorted := append([]string{}, fields...)
		sort.Strings(sorted)
		if !reflect.DeepEqual(got, sorted) {
			t.Fatalf("%s fields %v, want %v", name, got, sorted)
		}
		if d := describeJSON(t, o); d["retrieveable"] != false || d["queryable"] != true {
			t.Fatalf("%s describe %v", name, d)
		}
	}
	account, err := s.Object("Account")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := describeJSON(t, account)["retrieveable"]; ok {
		t.Fatal("Account describe has retrieveable")
	}
}

func describeJSON(t *testing.T, o Object) map[string]any {
	t.Helper()
	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	return d
}
