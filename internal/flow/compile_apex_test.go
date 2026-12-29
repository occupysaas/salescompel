package flow

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/extsvc"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
)

// apexSnapshot holds one registration whose model has the classes Acct,
// Address and Contact. Acct has a nested anonymous array field (grid) and
// typed additionalProperties (the map field).
func apexSnapshot() *metadata.Snapshot {
	str := extsvc.DataType{Kind: extsvc.KindString}
	model := &extsvc.Model{Types: map[string]*extsvc.Type{
		"Acct": {Name: "Acct", Map: &str, NestedArray: true, Fields: []extsvc.Field{
			{Name: "name", FlowName: "name", Type: str},
			{Name: "count", FlowName: "count", Type: extsvc.DataType{Kind: extsvc.KindNumber}},
			{Name: "ratio", FlowName: "ratio", Type: extsvc.DataType{Kind: extsvc.KindNumber, Scale: extsvc.ScaleAny}},
			{Name: "address", FlowName: "address", Type: extsvc.DataType{Kind: extsvc.KindObject, Object: "Address"}},
			{Name: "contacts", FlowName: "contacts", Type: extsvc.DataType{List: true, Elem: &extsvc.DataType{Kind: extsvc.KindObject, Object: "Contact"}}},
			{Name: "grid", FlowName: "grid", Type: extsvc.DataType{List: true, NestedArray: true, Elem: &extsvc.DataType{List: true, Elem: &str}}},
		}},
		"Address": {Name: "Address", Fields: []extsvc.Field{{Name: "city", FlowName: "city", Type: str}}},
		"Contact": {Name: "Contact", Fields: []extsvc.Field{{Name: "full-name", FlowName: "fullName", Type: str}}},
	}}
	return &metadata.Snapshot{ExternalServices: map[string]metadata.ExternalService{"reg": {Name: "Reg", Model: model}}}
}

const apexVars = `<variables><name>acct</name><dataType>Apex</dataType><apexClass>Acct</apexClass></variables>
<variables><name>acct2</name><dataType>Apex</dataType><apexClass>acct</apexClass></variables>
<variables><name>accts</name><dataType>Apex</dataType><apexClass>Acct</apexClass><isCollection>true</isCollection></variables>
<variables><name>n</name><dataType>Number</dataType><scale>0</scale></variables>
<variables><name>s</name><dataType>String</dataType></variables>`

// apexFlow is a flow of body with apexVars.
func apexFlow(body string) []byte {
	return []byte("<Flow><processType>AutoLaunchedFlow</processType><start/>" + apexVars + body + "</Flow>")
}

func xRef(name string) string { return "<elementReference>" + name + "</elementReference>" }
func xStr(s string) string    { return "<stringValue>" + s + "</stringValue>" }
func xBool(b string) string   { return "<booleanValue>" + b + "</booleanValue>" }

func xAssign(target, op, value string) string {
	return "<assignments><name>A</name><assignmentItems><assignToReference>" + target + "</assignToReference><operator>" + op +
		"</operator><value>" + value + "</value></assignmentItems></assignments>"
}
func xCond(left, op, right string) string {
	return "<decisions><name>D</name><rules><name>R</name><conditions><leftValueReference>" + left + "</leftValueReference><operator>" + op +
		"</operator><rightValue>" + right + "</rightValue></conditions></rules></decisions>"
}
func xTemplate(text string) string {
	return "<textTemplates><name>T</name><text>" + text + "</text></textTemplates>"
}
func xFormula(dataType, expr string) string {
	return "<formulas><name>F</name><dataType>" + dataType + "</dataType><expression>" + expr + "</expression></formulas>"
}

func TestApexCompile(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "assignments", "decisions", "start", "variables", "constants", "formulas", "textTemplates", "loops")
	snap := apexSnapshot()
	compile := func(body string) (*Graph, Report) {
		return Compile(snap, apexFlow(body))
	}

	t.Run("accepted", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ name, body string }{
			{"declared", ""},
			{"assign whole value", xAssign("acct2", "Assign", xRef("acct"))},
			{"add element", xAssign("accts", "Add", xRef("acct"))},
			{"add collection", xAssign("accts", "Add", xRef("accts"))},
			{"count", xAssign("n", "AssignCount", xRef("accts"))},
			{"count field", xAssign("n", "AssignCount", xRef("acct.contacts"))},
			{"is null", xCond("acct", "IsNull", xBool("true"))},
			{"is null collection", xCond("accts", "IsNull", xBool("true"))},
			{"is blank", xCond("acct", "IsBlank", xBool("false"))},
			{"is empty", xCond("accts", "IsEmpty", xBool("true"))},
			{"field write and read", xAssign("acct.address.city", "Assign", xRef("acct.name"))},
			{"field ignoring case", xAssign("s", "Assign", xRef("acct.Address.CITY"))},
			{"field operators", xCond("acct.name", "StartsWith", xStr("x")) + xAssign("acct.count", "Add", "<numberValue>1</numberValue>")},
			{"assign a nested value", xAssign("acct.address", "Assign", xRef("acct2.address"))},
			{"template", xTemplate("in {!acct.address.city}")},
			{"loop", `<loops><name>L</name><collectionReference>accts</collectionReference><assignNextValueToReference>acct</assignNextValueToReference></loops>` + xTemplate("{!L.name}")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if _, r := compile(tc.body); !r.Supported {
					t.Fatal(r)
				}
				// The catalog only adds reasons: Activate relies on it.
				if r := Check(apexFlow(tc.body)); !r.Supported {
					t.Fatal("without a catalog:", r)
				}
			})
		}
	})

	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ name, body, code, detail string }{
			{"unknown class", `<variables><name>x</name><dataType>Apex</dataType><apexClass>Missing</apexClass></variables>`, CodeUnsupportedOption, "Missing"},
			{"missing class", `<variables><name>x</name><dataType>Apex</dataType></variables>`, CodeUnsupportedOption, "missing apexClass"},
			{"input", `<variables><name>x</name><dataType>Apex</dataType><apexClass>Acct</apexClass><isInput>true</isInput></variables>`, CodeUnsupportedOption, "isInput"},
			{"output", `<variables><name>x</name><dataType>Apex</dataType><apexClass>Acct</apexClass><isOutput>true</isOutput></variables>`, CodeUnsupportedOption, "isOutput"},
			{"class on another type", `<variables><name>x</name><dataType>String</dataType><apexClass>Acct</apexClass></variables>`, CodeUnsupportedOption, "apexClass"},
			{"constant", `<constants><name>k</name><dataType>Apex</dataType></constants>`, CodeUnsupportedOption, "Apex"},
			{"unknown field", xTemplate("{!acct.bogus}"), CodeUnsupportedOption, "acct.bogus"},
			{"map field", xTemplate("{!acct.properties}"), CodeUnsupportedOption, "map field acct.properties"},
			{"through the map field", xTemplate("{!acct.properties.x}"), CodeUnsupportedOption, "map field acct.properties"},
			{"nested array field", xTemplate("{!acct.grid}"), CodeUnsupportedOption, "nested array field acct.grid"},
			{"step after a scalar", xTemplate("{!acct.name.x}"), CodeUnsupportedOption, "acct.name.x"},
			{"step on a collection variable", xTemplate("{!accts.name}"), CodeUnsupportedOption, "accts.name"},
			{"step after a collection field", xTemplate("{!acct.contacts.fullName}"), CodeUnsupportedOption, "acct.contacts.fullName"},
			{"write an unknown field", xAssign("acct.bogus", "Assign", xStr("x")), CodeUnsupportedOption, "acct.bogus"},
			{"unknown resource", xTemplate("{!nobody.x}"), CodeInvalidReference, "nobody.x"},
			{"equal", xCond("acct", "EqualTo", xRef("acct2")), CodeUnsupportedOption, "EqualTo"},
			{"not equal", xCond("acct", "NotEqualTo", xRef("acct2")), CodeUnsupportedOption, "NotEqualTo"},
			{"ordering", xCond("acct", "GreaterThan", xRef("acct2")), CodeUnsupportedOption, "GreaterThan"},
			{"in", xCond("acct", "In", xRef("accts")), CodeUnsupportedOption, "In"},
			{"contains", xCond("accts", "Contains", xRef("acct")), CodeUnsupportedOption, "Contains"},
			{"is blank collection", xCond("accts", "IsBlank", xBool("true")), CodeUnsupportedOption, "IsBlank"},
			{"remove all", xAssign("accts", "RemoveAll", xRef("acct")), CodeUnsupportedOption, "RemoveAll"},
			{"remove uncommon", xAssign("accts", "RemoveUncommon", xRef("accts")), CodeUnsupportedOption, "RemoveUncommon"},
			{"remove first", xAssign("accts", "RemoveFirst", xRef("acct")), CodeUnsupportedOption, "RemoveFirst"},
			{"add at start", xAssign("accts", "AddAtStart", xRef("acct")), CodeUnsupportedOption, "AddAtStart"},
			{"remove position", xAssign("accts", "RemovePosition", "<numberValue>1</numberValue>"), CodeUnsupportedOption, "RemovePosition"},
			{"assign to text", xAssign("s", "Assign", xRef("acct")), CodeUnsupportedOption, "Assign"},
			{"assign another class", xAssign("acct.address", "Assign", xRef("acct")), CodeUnsupportedOption, "Assign"},
			{"formula unknown field", xFormula("String", "{!acct.bogus}"), CodeUnsupportedOption, "acct.bogus"},
			{"formula unknown path", xFormula("String", "{!acct.address.zip}"), CodeUnsupportedOption, "acct.address.zip"},
			{"formula map field", xFormula("String", "{!acct.properties}"), CodeUnsupportedOption, "map field acct.properties"},
			{"formula whole value", xFormula("String", "{!acct.address}"), CodeUnsupportedOption, "acct.address"},
			{"formula whole variable", xFormula("String", "{!acct}"), CodeUnsupportedOption, "acct"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				g, r := compile(tc.body)
				if g != nil || r.Supported {
					t.Fatal("compiled")
				}
				for _, reason := range r.Reasons {
					if reason.Code == tc.code && strings.Contains(reason.Message, tc.detail) {
						return
					}
				}
				t.Fatal(r)
			})
		}
	})

	t.Run("types", func(t *testing.T) {
		t.Parallel()
		g, r := compile(xAssign("acct.address.city", "Assign", xRef("acct.name")) + xTemplate("{!acct.contacts}"))
		if !r.Supported {
			t.Fatal(r)
		}
		for name, want := range map[string]value.Type{
			"acct":  {Kind: value.KApex, Object: "Acct"},
			"acct2": {Kind: value.KApex, Object: "Acct"},
			"accts": {Kind: value.KApex, Object: "Acct", Collection: true},
		} {
			if got := g.Resources[name].Type; got != want {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
		}
		if g.ApexRefs["acct.address.city"] != (value.Type{Kind: value.KString}) || g.ApexRefs["acct.contacts"] != (value.Type{Kind: value.KApex, Object: "Contact", Collection: true}) {
			t.Fatal(g.ApexRefs)
		}
		acct, ok := g.ApexClasses()("ACCT")
		if !ok || acct.Name != "Acct" || g.Apex["address"] == nil {
			t.Fatal(g.Apex)
		}
		var names []string
		for _, f := range acct.Fields {
			names = append(names, f.Name)
			switch f.Name {
			case "count", "ratio":
				if f.Type.Kind != value.KNumber || f.Type.Scale != map[string]int{"count": 0, "ratio": 18}[f.Name] {
					t.Errorf("%s: %+v", f.Name, f.Type)
				}
			case "properties":
				if !f.Map {
					t.Error("properties isn't the map field")
				}
			}
		}
		if !slices.Equal(names, []string{"name", "count", "ratio", "address", "contacts", "properties"}) {
			t.Fatal(names)
		}
	})

	t.Run("formula", func(t *testing.T) {
		t.Parallel()
		g, r := compile(xFormula("String", "{!acct.Address.city} &amp; {!ACCT.name}") +
			"<formulas><name>G</name><dataType>Number</dataType><scale>2</scale><expression>{!acct.ratio} * 2</expression></formulas>")
		if !r.Supported {
			t.Fatal(r)
		}
		refs := g.Resources["F"].Formula.Refs
		slices.Sort(refs)
		if !slices.Equal(refs, []string{"acct.address.city", "acct.name"}) {
			t.Fatal(refs)
		}
		if g.ApexRefs["acct.address.city"] != (value.Type{Kind: value.KString}) || g.ApexRefs["acct.ratio"] != (value.Type{Kind: value.KNumber, Scale: 18}) {
			t.Fatal(g.ApexRefs)
		}
	})
}
