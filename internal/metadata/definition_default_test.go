package metadata_test

import (
	"encoding/json"
	"reflect"
	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
	"strings"
	"testing"
)

// A definition stored before Plan 64 has no defaultValueFormula key and
// still decodes, so definitionVersion stays 2.
func TestDefinitionWithoutDefaultFormula(t *testing.T) {
	const old = `{"v":2,"field":{"name":"Old__c","label":"Old","type":"string","soapType":"xsd:string","nillable":true,` +
		`"createable":true,"updateable":true,"externalId":false,"length":80,"precision":0,"scale":0,"digits":0,"referenceTo":[],` +
		`"relationshipName":null,"relationshipOrder":null,"cascadeDelete":false,"restrictedDelete":false,"picklistValues":[],` +
		`"restrictedPicklist":false,"dependentPicklist":false,"autoNumber":false,"calculated":false,"defaultValue":null,` +
		`"defaultedOnCreate":false,"nameField":false,"compoundFieldName":null,"htmlFormatted":false,"filterable":true,` +
		`"sortable":true,"groupable":true,"unique":false},"options":{"kind":"Text"}}`
	f, err := DecodeDefinition([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "Old__c" || f.Kind() != fieldtype.Text || f.DefaultValueFormula != nil || f.DefaultedOnCreate {
		t.Fatalf("%#v", f)
	}
	raw, err := EncodeDefinition(f)
	if err != nil || strings.Contains(string(raw), "defaultValueFormula") {
		t.Fatalf("%v %s", err, raw)
	}
}

func TestDefinitionDefaultFormulaRoundTrip(t *testing.T) {
	plain := Complete(Field{Name: "When__c", Label: "When", Nillable: true, Createable: true, Updateable: true, Options: Options{Kind: fieldtype.Date}})
	if plain.DefaultedOnCreate {
		t.Fatal("a Date field without a default is defaulted on create")
	}
	f := plain
	f.DefaultValueFormula = ptr("TODAY()+7")
	f = Complete(f)
	if !f.DefaultedOnCreate {
		t.Fatal("a default formula does not set defaultedOnCreate")
	}
	raw, err := EncodeDefinition(f)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeDefinition(raw)
	if err != nil || !reflect.DeepEqual(back, f) || back.DefaultValueFormula == nil || *back.DefaultValueFormula != "TODAY()+7" {
		t.Fatalf("round trip %v\n got %#v\nwant %#v", err, back, f)
	}
	out, err := json.Marshal(back)
	if err != nil || !strings.Contains(string(out), `"defaultValueFormula":"TODAY()+7"`) || !strings.Contains(string(out), `"defaultedOnCreate":true`) {
		t.Fatalf("%v %s", err, out)
	}
}

// Describe shows defaultValueFormula only on a field that has one, and
// never the reason it is not applied.
func TestDescribeOmitsDefaultFormula(t *testing.T) {
	f := sampleField(fieldtype.Text)
	f.DefaultReason = "reason kept off the wire"
	out, err := json.Marshal(f)
	if err != nil || strings.Contains(string(out), "defaultValueFormula") || strings.Contains(string(out), f.DefaultReason) {
		t.Fatalf("%v %s", err, out)
	}
	raw, err := EncodeDefinition(f)
	if err != nil || strings.Contains(string(raw), "defaultValueFormula") || strings.Contains(string(raw), f.DefaultReason) {
		t.Fatalf("%v %s", err, raw)
	}
}
