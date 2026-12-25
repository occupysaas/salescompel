package uiapi

import (
	"reflect"
	"testing"

	"salescompel/internal/metadata"
)

func picklistEntry(label, value string) map[string]any {
	return map[string]any{"attributes": nil, "label": label, "validFor": []any{}, "value": value}
}

func stageField() metadata.Field {
	valid := "gA=="
	return metadata.Field{Name: "Stage__c", Type: "picklist", DependentPicklist: true, PicklistValues: []metadata.PicklistValue{
		{Active: true, Label: "A", Value: "A"},
		{Active: false, DefaultValue: true, Label: "B", Value: "B", ValidFor: &valid},
		{Active: true, DefaultValue: true, Label: "C", Value: "C", ValidFor: &valid},
	}}
}

// TestPicklistValues: only active values, in stored order, the first active
// default, and an independent field's empty controllerValues and validFor,
// also for a dependent picklist (D99-36, D99-37).
func TestPicklistValues(t *testing.T) {
	t.Parallel()
	f := stageField()
	got := PicklistValues("Account", metadata.MasterRecordTypeID, f)
	want := []string{"controllerValues", "defaultValue", "eTag", "url", "values"}
	if keys := sortedKeys(got); !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys %v", keys)
	}
	if values := []any{picklistEntry("A", "A"), picklistEntry("C", "C")}; !reflect.DeepEqual(got["values"], values) {
		t.Fatalf("values %#v", got["values"])
	}
	if !reflect.DeepEqual(got["defaultValue"], picklistEntry("C", "C")) {
		t.Fatalf("defaultValue %#v", got["defaultValue"])
	}
	if !reflect.DeepEqual(got["controllerValues"], map[string]any{}) {
		t.Fatalf("controllerValues %#v", got["controllerValues"])
	}
	if url := "/services/data/v65.0/ui-api/object-info/Account/picklist-values/012000000000000AAA/Stage__c"; got["url"] != url {
		t.Fatalf("url %v", got["url"])
	}
	tag, ok := got["eTag"].(string)
	if !ok || tag == "" {
		t.Fatalf("eTag %#v", got["eTag"])
	}
	f.PicklistValues[0].Label = "A2"
	if again := PicklistValues("Account", metadata.MasterRecordTypeID, f); again["eTag"] == tag {
		t.Fatal("eTag unchanged after a label change")
	}

	t.Run("no default", func(t *testing.T) {
		t.Parallel()
		plain := metadata.Field{Name: "Kind__c", Type: "picklist", PicklistValues: []metadata.PicklistValue{{Active: true, Label: "X", Value: "X"}}}
		if got := PicklistValues("Account", metadata.MasterRecordTypeID, plain); got["defaultValue"] != nil {
			t.Fatalf("defaultValue %#v", got["defaultValue"])
		}
	})
}

// TestPicklistFieldValues: the map holds every picklist and multi-select
// picklist of the fields, each as PicklistValues gives it, and nothing else.
func TestPicklistFieldValues(t *testing.T) {
	t.Parallel()
	tags := metadata.Field{Name: "Tags__c", Type: "multipicklist", PicklistValues: []metadata.PicklistValue{{Active: true, Label: "T", Value: "T"}}}
	fields := []metadata.Field{{Name: "Name", Type: "string"}, stageField(), tags}
	got := PicklistFieldValues("Account", metadata.MasterRecordTypeID, fields)
	byField, _ := got["picklistFieldValues"].(map[string]any)
	if keys := sortedKeys(byField); !reflect.DeepEqual(keys, []string{"Stage__c", "Tags__c"}) {
		t.Fatalf("fields %v", keys)
	}
	for _, f := range fields[1:] {
		if want := PicklistValues("Account", metadata.MasterRecordTypeID, f); !reflect.DeepEqual(byField[f.Name], want) {
			t.Fatalf("%s %#v", f.Name, byField[f.Name])
		}
	}
	if tag, ok := got["eTag"].(string); !ok || tag == "" {
		t.Fatalf("eTag %#v", got["eTag"])
	}
}
