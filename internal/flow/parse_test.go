package flow

import (
	"errors"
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
	// A bad number is an error, but the label and description still count.
	d, err = ParseDefinition([]byte(`<FlowDefinition><activeVersionNumber>two</activeVersionNumber><masterLabel>M</masterLabel><masterLabel>N</masterLabel></FlowDefinition>`))
	if !errors.Is(err, ErrActiveVersionNumber) || d.Label != "M" || d.ActiveVersionNumber != nil {
		t.Fatalf("a non-number activeVersionNumber: %+v, %v", d, err)
	}
	if _, err = ParseDefinition([]byte(`<FlowDefinition><activeVersionNumber>two</activeVersionNumber></FlowDefinition>junk`)); err == nil || errors.Is(err, ErrActiveVersionNumber) {
		t.Fatalf("text after the root: %v", err)
	}
	if _, err = ParseDefinition([]byte(`<Flow/>`)); err == nil {
		t.Fatal("a Flow parsed as a FlowDefinition")
	}
}

// TestParseAsMigration: each field is the XPath string value of the first
// element of its name, as the flow storage migration's XMLTABLE reads it
// (internal/migration TestFlowStorageUpgradeEqualsFresh compares the two).
func TestParseAsMigration(t *testing.T) {
	p, err := Parse([]byte(`<Flow><label>first</label><label>second</label><description>a<b>c</b>d</description>` +
		`<status></status><start><triggerType>RecordBeforeSave</triggerType><triggerType>x</triggerType><object>Lead</object></start>` +
		`<start><object>Account</object></start><triggerOrder> 7` + "\n" + `</triggerOrder><triggerOrder>8</triggerOrder></Flow>`))
	seven := 7
	want := Parsed{Label: "first", Description: "acd", TriggerType: "RecordBeforeSave", TriggerObject: "Lead", TriggerOrder: &seven,
		Elements: []Element{{"start", ""}, {"start", ""}}}
	if err != nil || !reflect.DeepEqual(p, want) {
		t.Fatalf("got %+v, %v\nwant %+v", p, err, want)
	}
	// triggerOrder: 1 to 9 digits between XML white space, so it fits int4.
	for in, want := range map[string]int{"0": 0, "000000012": 12, "999999999": 999999999, "\t12\r\n ": 12, "<x>7</x>": 7} {
		if p, err = Parse([]byte(`<Flow><triggerOrder>` + in + `</triggerOrder></Flow>`)); err != nil || p.TriggerOrder == nil || *p.TriggerOrder != want {
			t.Errorf("triggerOrder %q: %v, %v", in, p.TriggerOrder, err)
		}
	}
	for _, in := range []string{"", " ", "+7", "-7", "1 2", "1234567890", "2147483648", "7.0", "\u00a07"} {
		if p, err = Parse([]byte(`<Flow><triggerOrder>` + in + `</triggerOrder></Flow>`)); err != nil || p.TriggerOrder != nil {
			t.Errorf("triggerOrder %q: %v, %v", in, p.TriggerOrder, err)
		}
	}
}
