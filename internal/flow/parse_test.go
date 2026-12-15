package flow

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/record_triggered.flow")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse(t *testing.T) {
	p, err := Parse(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	twenty := 20
	want := Parsed{
		Label: "Lead Rating Watch", Description: "Marks a lead hot when its rating changes",
		ProcessType: "AutoLaunchedFlow", TriggerType: "RecordAfterSave", RecordTriggerType: "Update",
		TriggerObject: "Lead", RunInMode: "SystemModeWithoutSharing", APIVersion: "62.0", Status: "Active",
		TriggerOrder: &twenty,
		// Document order; <rules> sits inside <decisions> and is no element of its own.
		Elements: []Element{{"variables", "counter"}, {"start", ""}, {"decisions", "Check_Rating"}, {"recordUpdates", "Mark_Hot"}},
	}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("Parse:\n got %+v\nwant %+v", p, want)
	}

	noStatus := strings.Replace(string(fixture(t)), "<status>Active</status>", "", 1)
	if p, err = Parse([]byte(noStatus)); err != nil || p.Status != "" {
		t.Fatalf("without <status>: status %q, err %v", p.Status, err)
	}

	p, err = Parse([]byte(`<Flow><label>Bare</label><screens><name>S1</name></screens></Flow>`))
	if err != nil || p.Label != "Bare" || !reflect.DeepEqual(p.Elements, []Element{{"screens", "S1"}}) {
		t.Fatalf("without the namespace: %+v, %v", p, err)
	}
	if p, err = Parse([]byte(`<Flow/>`)); err != nil || !reflect.DeepEqual(p, Parsed{}) {
		t.Fatalf("<Flow/>: %+v, %v", p, err)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, in := range map[string]string{
		"empty":       "",
		"not xml":     "this is not a flow",
		"other root":  `<FlowDefinition/>`,
		"unclosed":    `<Flow><label>x</label>`,
		"two roots":   `<Flow/><Flow/>`,
		"text after":  `<Flow/>junk`,
		"not utf-8":   "<Flow><label>\xff\xfe</label></Flow>",
		"bad closing": `<Flow><label>x</name></Flow>`,
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestParseDefinitionFile(t *testing.T) {
	d, err := ParseDefinition([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata">
 <activeVersionNumber>2</activeVersionNumber><description>D</description><masterLabel>M</masterLabel>
</FlowDefinition>`))
	if err != nil || d.Label != "M" || d.Description != "D" || d.ActiveVersionNumber == nil || *d.ActiveVersionNumber != 2 {
		t.Fatalf("got %+v, %v", d, err)
	}
	if d, err = ParseDefinition([]byte(`<FlowDefinition/>`)); err != nil || d.ActiveVersionNumber != nil {
		t.Fatalf("empty: %+v, %v", d, err)
	}
	if _, err = ParseDefinition([]byte(`<FlowDefinition><activeVersionNumber>two</activeVersionNumber></FlowDefinition>`)); err == nil {
		t.Fatal("a non-number activeVersionNumber parsed")
	}
	if _, err = ParseDefinition([]byte(`<Flow/>`)); err == nil {
		t.Fatal("a Flow parsed as a FlowDefinition")
	}
}
