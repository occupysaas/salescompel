package uiapi

import (
	"reflect"
	"slices"
	"sort"
	"testing"

	"salescompel/internal/metadata"
)

// master is the master record type as records.RecordTypeInfos gives it when
// the object has no record type of its own.
var master = metadata.RecordTypeInfo{RecordTypeID: metadata.MasterRecordTypeID, Name: "Master", DeveloperName: "Master", Master: true, Active: true, Available: true, Default: true}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func describeOf(t *testing.T, d Describer, object string) map[string]any {
	t.Helper()
	o, ok := d(object)
	if !ok {
		t.Fatalf("%s not described", object)
	}
	return ObjectInfo(o, []metadata.RecordTypeInfo{master}, d)
}

func infoField(t *testing.T, info map[string]any, name string) map[string]any {
	t.Helper()
	fields, _ := info["fields"].(map[string]any)
	f, ok := fields[name].(map[string]any)
	if !ok {
		t.Fatalf("no field %s in %v", name, sortedKeys(fields))
	}
	return f
}

// TestObjectInfoShape: ObjectInfo and each Field carry exactly the keys of
// the reference (D99-31), with empty values where SalesCompel has no data.
func TestObjectInfoShape(t *testing.T) {
	t.Parallel()
	info := describeOf(t, testDescriber(nil, nil), "Account")
	wantObject := []string{"apiName", "associateEntityType", "associateParentEntity", "childRelationships", "compactLayoutable", "createable", "custom", "defaultRecordTypeId", "deletable", "deleteable", "dependentFields", "eTag", "feedEnabled", "fields", "keyPrefix", "label", "labelPlural", "layoutable", "mruEnabled", "nameFields", "queryable", "recordTypeInfos", "searchLayoutable", "searchable", "themeInfo", "updateable"}
	if got := sortedKeys(info); !reflect.DeepEqual(got, wantObject) {
		t.Fatalf("object keys %v", got)
	}
	wantField := []string{"apiName", "calculated", "compound", "compoundComponentName", "compoundFieldName", "controllerName", "controllingFields", "createable", "custom", "dataType", "defaultValue", "defaultedOnCreate", "digits", "externalId", "extraTypeInfo", "filterable", "filteredLookupInfo", "highScaleNumber", "htmlFormatted", "inlineHelpText", "label", "length", "maskType", "nameField", "polymorphicForeignKey", "precision", "reference", "referenceTargetField", "referenceToInfos", "relationshipName", "required", "scale", "searchPrefilterable", "sortable", "unique", "updateable"}
	for name, f := range info["fields"].(map[string]any) {
		if got := sortedKeys(f.(map[string]any)); !reflect.DeepEqual(got, wantField) {
			t.Fatalf("field %s keys %v", name, got)
		}
	}
	if info["apiName"] != "Account" || info["keyPrefix"] != "001" || info["custom"] != false || info["themeInfo"] != nil {
		t.Fatal(info["apiName"], info["keyPrefix"], info["custom"], info["themeInfo"])
	}
	if c, ok := info["childRelationships"].([]any); !ok || len(c) != 0 {
		t.Fatal("childRelationships", info["childRelationships"])
	}
	if dep, ok := info["dependentFields"].(map[string]any); !ok || len(dep) != 0 {
		t.Fatal("dependentFields", info["dependentFields"])
	}
	if names := info["nameFields"]; !reflect.DeepEqual(names, []string{"Name"}) {
		t.Fatal("nameFields", names)
	}
	name := infoField(t, info, "Name")
	if name["dataType"] != "String" || name["nameField"] != true || name["reference"] != false {
		t.Fatal(name)
	}
	if c, ok := name["controllingFields"].([]any); !ok || len(c) != 0 {
		t.Fatal("controllingFields", name["controllingFields"])
	}
	owner := infoField(t, info, "OwnerId")
	targets, _ := owner["referenceToInfos"].([]any)
	if owner["dataType"] != "Reference" || owner["reference"] != true || len(targets) != 1 {
		t.Fatal(owner)
	}
	if target := targets[0].(map[string]any); target["apiName"] != "User" || !reflect.DeepEqual(target["nameFields"], []string{"Name"}) {
		t.Fatal(target)
	}
}

// TestObjectInfoRecordTypes: recordTypeInfos is keyed by id and holds the
// master record type; defaultRecordTypeId is the caller's default, the
// master when the caller has no other (D99-35).
func TestObjectInfoRecordTypes(t *testing.T) {
	t.Parallel()
	d := testDescriber(nil, nil)
	o, _ := d("Account")
	info := ObjectInfo(o, []metadata.RecordTypeInfo{master}, d)
	types, _ := info["recordTypeInfos"].(map[string]any)
	want := map[string]any{"available": true, "defaultRecordTypeMapping": true, "master": true, "name": "Master", "recordTypeId": metadata.MasterRecordTypeID}
	if len(types) != 1 || !reflect.DeepEqual(types[metadata.MasterRecordTypeID], want) || info["defaultRecordTypeId"] != metadata.MasterRecordTypeID {
		t.Fatal(info["recordTypeInfos"], info["defaultRecordTypeId"])
	}
	m := master
	m.Available, m.Default = false, false
	custom := metadata.RecordTypeInfo{RecordTypeID: "012000000000001AAA", Name: "Partner", Active: true, Available: true, Default: true}
	other := metadata.RecordTypeInfo{RecordTypeID: "012000000000002AAA", Name: "Other", Active: true}
	info = ObjectInfo(o, []metadata.RecordTypeInfo{m, custom, other}, d)
	types, _ = info["recordTypeInfos"].(map[string]any)
	if len(types) != 3 || info["defaultRecordTypeId"] != custom.RecordTypeID {
		t.Fatal(info["recordTypeInfos"], info["defaultRecordTypeId"])
	}
	if got := types[other.RecordTypeID]; !reflect.DeepEqual(got, map[string]any{"available": false, "defaultRecordTypeMapping": false, "master": false, "name": "Other", "recordTypeId": other.RecordTypeID}) {
		t.Fatal(got)
	}
}

// TestObjectInfoAccess: createable, updateable and deletable on the object
// and createable and updateable on each field are those of the caller's
// describe, which records.Describe has masked (D99-31).
func TestObjectInfoAccess(t *testing.T) {
	t.Parallel()
	d := testDescriber(nil, nil)
	for _, allowed := range []bool{true, false} {
		o, _ := d("Account")
		o.Createable, o.Updateable, o.Deletable = allowed, allowed, allowed
		o.Fields = slices.Clone(o.Fields)
		for i := range o.Fields {
			if o.Fields[i].Name == "Name" {
				o.Fields[i].Createable, o.Fields[i].Updateable = allowed, allowed
			}
		}
		info := ObjectInfo(o, []metadata.RecordTypeInfo{master}, d)
		for _, k := range []string{"createable", "updateable", "deletable", "deleteable"} {
			if info[k] != allowed {
				t.Fatalf("allowed=%v: %s=%v", allowed, k, info[k])
			}
		}
		// Name is not nillable: required only where the caller may set it.
		name := infoField(t, info, "Name")
		if name["createable"] != allowed || name["updateable"] != allowed || name["required"] != allowed {
			t.Fatalf("allowed=%v: createable=%v updateable=%v required=%v", allowed, name["createable"], name["updateable"], name["required"])
		}
	}
}

// TestObjectInfoHidesFields: a field hidden from the caller is absent from
// fields and nameFields, and from the nameFields of every lookup's target,
// which come from describe of the target; a hidden target lists no name
// (D99-31).
func TestObjectInfoHidesFields(t *testing.T) {
	t.Parallel()
	hidden := describeOf(t, testDescriber(nil, []string{"Account.Name"}), "Account")
	if _, ok := hidden["fields"].(map[string]any)["Name"]; ok {
		t.Fatal("hidden field in fields")
	}
	if names := hidden["nameFields"]; !reflect.DeepEqual(names, []string{}) {
		t.Fatal("hidden field in nameFields", names)
	}
	for _, c := range []struct {
		what string
		d    Describer
	}{
		{"hidden name field of the target", testDescriber(nil, []string{"Account.Name"})},
		{"hidden target", testDescriber([]string{"Account"}, nil)},
	} {
		info := describeOf(t, c.d, "Contact")
		targets, _ := infoField(t, info, "AccountId")["referenceToInfos"].([]any)
		if len(targets) != 1 || !reflect.DeepEqual(targets[0], map[string]any{"apiName": "Account", "nameFields": []string{}}) {
			t.Fatal(c.what, targets)
		}
	}
	visible := describeOf(t, testDescriber(nil, nil), "Contact")
	targets, _ := infoField(t, visible, "AccountId")["referenceToInfos"].([]any)
	if len(targets) != 1 || !reflect.DeepEqual(targets[0], map[string]any{"apiName": "Account", "nameFields": []string{"Name"}}) {
		t.Fatal(targets)
	}
}

// TestObjectInfoETag: the eTag is a hash of the representation, equal for
// equal input and different when the caller's view differs (D99-20).
func TestObjectInfoETag(t *testing.T) {
	t.Parallel()
	a := describeOf(t, testDescriber(nil, nil), "Account")
	b := describeOf(t, testDescriber(nil, nil), "Account")
	c := describeOf(t, testDescriber(nil, []string{"Account.Phone"}), "Account")
	tag, _ := a["eTag"].(string)
	if len(tag) != 64 || a["eTag"] != b["eTag"] || a["eTag"] == c["eTag"] {
		t.Fatal(a["eTag"], b["eTag"], c["eTag"])
	}
}

// TestDirectory: one entry per object given, keyed by its name, with the
// directory's keys (D99-32).
func TestDirectory(t *testing.T) {
	t.Parallel()
	d := testDescriber(nil, []string{"Contact.LastName"})
	account, _ := d("Account")
	contact, _ := d("Contact")
	dir := Directory([]metadata.Object{account, contact})
	objects, _ := dir["objects"].(map[string]any)
	if got := sortedKeys(dir); !reflect.DeepEqual(got, []string{"objects"}) || len(objects) != 2 {
		t.Fatal(dir)
	}
	want := map[string]any{"apiName": "Account", "keyPrefix": "001", "label": account.Label, "labelPlural": account.PluralLabel, "nameFields": []string{"Name"}, "objectInfoUrl": "/services/data/v65.0/ui-api/object-info/Account"}
	if !reflect.DeepEqual(objects["Account"], want) {
		t.Fatal(objects["Account"])
	}
	if names := objects["Contact"].(map[string]any)["nameFields"].([]string); slices.Contains(names, "LastName") {
		t.Fatal("hidden name field listed", names)
	}
}
