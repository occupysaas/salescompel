package flow

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func TestCompileFormulaResources(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "start", "variables", "formulas", "textTemplates")
	snap := metadata.Snapshot{Objects: []metadata.Object{{Name: "Account", Fields: []metadata.Field{{Name: "Name", Type: "string"}}}}}
	for _, tc := range []struct{ src, code string }{
		{"{! ACCT.name } &amp; {!message} &amp; '{!literal}'", ""},
		{"{!acct.missing}", CodeInvalidReference},
		{"{!names}", CodeUnsupportedOption},
		{"{!acct}", CodeUnsupportedOption},
		{"2 *", CodeUnsupportedOption},
	} {
		xml := `<Flow><processType>AutoLaunchedFlow</processType><start/><formulas><name>f</name><dataType>String</dataType><expression>` + tc.src + `</expression></formulas>
<variables><name>acct</name><dataType>SObject</dataType><objectType>Account</objectType></variables>
<variables><name>names</name><dataType>String</dataType><isCollection>true</isCollection></variables>
<textTemplates><name>message</name><text>Hello</text></textTemplates></Flow>`
		g, r := Compile(&snap, []byte(xml))
		if tc.code == "" {
			if !r.Supported || g.Resources["f"].Formula.Checked == nil || strings.Join(g.Resources["f"].Formula.Refs, ",") != "acct.Name,message" {
				t.Fatal(tc, r)
			}
			continue
		}
		if r.Supported || len(r.Reasons) != 1 || r.Reasons[0].Element != "formulas" || r.Reasons[0].Name != "f" || r.Reasons[0].Code != tc.code {
			t.Fatal(tc, r)
		}
	}
}

func TestCompileFormulaCycles(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "start", "formulas")
	for _, refs := range [][]string{{"a"}, {"c", "c", "b"}} {
		xml := "<Flow><processType>AutoLaunchedFlow</processType><start/>"
		for i, ref := range refs {
			xml += "<formulas><name>" + string(rune('a'+i)) + "</name><dataType>Number</dataType><expression>{!" + ref + "}</expression></formulas>"
		}
		_, r := Compile(&metadata.Snapshot{}, []byte(xml+"</Flow>"))
		name := "a"
		if len(refs) > 1 {
			name = "b"
		}
		if len(r.Reasons) != 1 || r.Reasons[0] != (Reason{"formulas", name, "invalid-reference", "The formula refers to itself"}) {
			t.Fatal(r)
		}
	}
}

func TestCompileResourceCycles(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "start", "formulas", "textTemplates", "variables")
	form := "<formulas><name>f</name><dataType>String</dataType><expression>{!msg}</expression></formulas>"
	template := "<textTemplates><name>msg</name><text>{!f}</text></textTemplates>"
	for _, tc := range []struct{ body, element, name string }{
		{form + template, "formulas", "f"},
		{template + form, "textTemplates", "msg"},
		{`<variables><name>a</name><dataType>String</dataType><value><stringValue>Hello {!b}</stringValue></value></variables>
		<variables><name>b</name><dataType>String</dataType><value><elementReference>a</elementReference></value></variables>`, "variables", "a"},
	} {
		_, r := Compile(&metadata.Snapshot{}, []byte("<Flow><processType>AutoLaunchedFlow</processType><start/>"+tc.body+"</Flow>"))
		want := Reason{tc.element, tc.name, CodeInvalidReference, "The formula refers to itself"}
		if r.Supported || len(r.Reasons) != 1 || r.Reasons[0] != want {
			t.Fatalf("got %+v, want %v", r, want)
		}
	}
}
