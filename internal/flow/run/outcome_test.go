package run

import (
	"testing"
	"time"

	"salescompel/internal/flow"
)

func TestDecisionOutcomeValues(t *testing.T) {
	if !flow.SupportsType("InvocableProcess", "") {
		flow.RegisterType("InvocableProcess", "")
		t.Cleanup(func() { flow.UnregisterType("InvocableProcess", "") })
	}
	to := func(tag, target string) string {
		return "<" + tag + "><targetReference>" + target + "</targetReference></" + tag + ">"
	}
	cond := func(ref, kind, val string) string {
		return "<conditions><leftValueReference>" + ref + "</leftValueReference><operator>EqualTo</operator><rightValue><" + kind + ">" + val + "</" + kind + "></rightValue></conditions>"
	}
	rule := func(name, conditions, target string) string {
		return "<rules><name>" + name + "</name>" + conditions + to("connector", target) + "</rules>"
	}
	both := func(a, b string) string { return cond("isA", "booleanValue", a) + cond("isB", "booleanValue", b) }
	appendMark := func(name, mark string) string {
		return "<assignments><name>" + name + "</name><assignmentItems><assignToReference>trace</assignToReference><operator>Add</operator><value><stringValue>" + mark + "</stringValue></value></assignmentItems>" + to("connector", "Item") + "</assignments>"
	}
	file := "<Flow><processType>InvocableProcess</processType><startElementReference>Initial</startElementReference>" +
		"<variables><name>items</name><dataType>String</dataType><isCollection>true</isCollection><isInput>true</isInput></variables>" +
		"<variables><name>trace</name><dataType>String</dataType><isOutput>true</isOutput></variables>" +
		"<decisions><name>Initial</name>" + rule("fresh", both("false", "false"), "Item") + "</decisions>" +
		"<loops><name>Item</name><collectionReference>items</collectionReference>" + to("nextValueConnector", "Classify") + "</loops>" +
		"<decisions><name>Classify</name>" + rule("isA", cond("Item", "stringValue", "a"), "Inspect") + rule("isB", cond("Item", "stringValue", "b"), "Inspect") + to("defaultConnector", "Inspect") + "</decisions>" +
		"<decisions><name>Inspect</name>" + rule("onlyA", both("true", "false"), "MarkA") + rule("onlyB", both("false", "true"), "MarkB") + rule("neither", both("false", "false"), "MarkOther") + "</decisions>" +
		appendMark("MarkA", "A") + appendMark("MarkB", "B") + appendMark("MarkOther", "-") + "</Flow>"
	g, report := flow.Compile(nil, []byte(file))
	if !report.Supported {
		t.Fatal(report)
	}
	results, err := Run(t.Context(), nil, g, Origin{}, []input{{"items": []byte(`["a","b","z","a"]`)}, {"items": []byte(`["z","b","a","b"]`)}}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for j, want := range []string{"AB-A", "-BAB"} {
		if r := results[j]; !r.OK || r.Outputs["trace"] != want {
			t.Errorf("interview %d: %+v, want trace %q", j, r, want)
		}
	}
}
