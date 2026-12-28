package flow

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/extsvc"
	"salescompel/internal/metadata"
)

// serviceSnapshot holds the registration Pets (id es1, revision 3): getPet
// is active, with a required id, a Number limit and a nested array input
// grid; its outputs are responseCode and 200 (Number), 2XX (String) and
// default (the class Pet). listPets is inactive.
func serviceSnapshot() *metadata.Snapshot {
	str := extsvc.DataType{Kind: extsvc.KindString}
	num := extsvc.DataType{Kind: extsvc.KindNumber}
	grid := extsvc.DataType{List: true, NestedArray: true, Elem: &extsvc.DataType{List: true, Elem: &str}}
	model := &extsvc.Model{
		Types: map[string]*extsvc.Type{"Pet": {Name: "Pet", Fields: []extsvc.Field{{Name: "name", FlowName: "name", Type: str}}}},
		Operations: []extsvc.Operation{
			{Name: "getPet", Method: "GET", Path: "/pets/{id}", Active: true,
				Inputs: []extsvc.Param{
					{Name: "id", FlowName: "id", In: "path", Type: str, Required: true},
					{Name: "limit", FlowName: "limit", In: "query", Type: num},
					{Name: "grid", FlowName: "grid", In: "query", Type: grid},
				},
				Outputs: []extsvc.Output{{Name: "responseCode", Type: num}, {Name: "200", Type: num}, {Name: "2XX", Type: str},
					{Name: "default", Type: extsvc.DataType{Kind: extsvc.KindObject, Object: "Pet"}}}},
			{Name: "listPets", Method: "GET", Path: "/pets"},
		},
	}
	return &metadata.Snapshot{ExternalServices: map[string]metadata.ExternalService{
		extsvc.FoldName("Pets"): {ID: "es1", Name: "Pets", Status: extsvc.StatusComplete, Revision: 3, Model: model}}}
}

const svcVars = `<variables><name>n</name><dataType>Number</dataType><scale>0</scale></variables>
<variables><name>s</name><dataType>String</dataType></variables>
<variables><name>b</name><dataType>Boolean</dataType></variables>
<variables><name>pet</name><dataType>Apex</dataType><apexClass>Pet</apexClass></variables>`

const svcAuto = "<storeOutputAutomatically>true</storeOutputAutomatically>"

func svcCall(action, body string) string {
	return "<actionCalls><name>Call</name><actionName>" + action + "</actionName><actionType>externalService</actionType>" + body + "</actionCalls>"
}
func svcIn(name, value string) string {
	return "<inputParameters><name>" + name + "</name><value>" + value + "</value></inputParameters>"
}
func svcOut(name, target string) string {
	return "<outputParameters><name>" + name + "</name><assignToReference>" + target + "</assignToReference></outputParameters>"
}

var svcID = svcIn("id", xStr("7"))

func TestExternalServiceCompile(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "assignments", "decisions", "start", "variables", "constants", "formulas", "textTemplates", "actionCalls")
	compile := func(body string) (*Graph, Report) {
		content := []byte("<Flow><processType>AutoLaunchedFlow</processType><start/>" + svcVars + body + "</Flow>")
		g, r := Compile(serviceSnapshot(), content)
		// The catalog only adds reasons: Activate relies on it.
		if bare := Check(content); r.Supported && !bare.Supported {
			t.Error("without a catalog:", bare)
		}
		return g, r
	}

	t.Run("bound outputs", func(t *testing.T) {
		t.Parallel()
		g, r := compile(svcCall("pets.GETPET", svcID+svcIn("LIMIT", "<numberValue>5</numberValue>")+
			svcOut("responseCode", "n")+svcOut("200", "n")+svcOut("2xx", "s")+svcOut("Default", "pet")))
		if !r.Supported {
			t.Fatal(r)
		}
		sc := g.Nodes["Call"].Action.Service
		if sc == nil || sc.Registration != "Pets" || sc.Operation != "getPet" || sc.ID != "es1" || sc.Revision != 3 || !g.Callouts {
			t.Fatalf("%+v, callouts %v", sc, g.Callouts)
		}
		var ins, outs []string
		for _, p := range sc.Inputs {
			ins = append(ins, p.Name)
		}
		for _, o := range sc.Outputs {
			outs = append(outs, o.Name+">"+o.Target)
		}
		if !slices.Equal(ins, []string{"id", "limit"}) || !slices.Equal(outs, []string{"responseCode>n", "200>n", "2XX>s", "default>pet"}) {
			t.Fatal(ins, outs)
		}
		if g.Uses.Services["pets"] != (ServiceUse{Name: "Pets", ID: "es1", Revision: 3}) {
			t.Fatal(g.Uses.Services)
		}
	})

	t.Run("automatic outputs", func(t *testing.T) {
		t.Parallel()
		g, r := compile(svcCall("Pets.getPet", svcID+svcAuto) + xAssign("s", "Assign", xRef("Call.2XX")) +
			xCond("Call.200", "EqualTo", "<numberValue>200</numberValue>") + xTemplate("{!Call.responseCode}") +
			xFormula("Number", "{!Call.200} + {!Call.responseCode}") +
			"<formulas><name>G</name><dataType>String</dataType><expression>{!Call.2xx}</expression></formulas>")
		if !r.Supported {
			t.Fatal(r)
		}
		for _, ref := range []string{"Call.2XX", "Call.200", "Call.responseCode", "Call.2xx"} {
			if !g.Deferred[ref] {
				t.Errorf("%s isn't deferred: %v", ref, g.Deferred)
			}
		}
		refs := slices.Clone(g.Resources["F"].Formula.Refs)
		slices.Sort(refs)
		if !slices.Equal(refs, []string{"Call.200", "Call.responseCode"}) || !slices.Equal(g.Resources["G"].Formula.Refs, []string{"Call.2xx"}) {
			t.Fatal(refs, g.Resources["G"].Formula.Refs)
		}
	})

	t.Run("without a catalog", func(t *testing.T) {
		t.Parallel()
		g, r := Compile(nil, []byte("<Flow><processType>AutoLaunchedFlow</processType><start/>"+
			svcCall("Pets.getPet", svcID+svcAuto)+xFormula("Number", "{!Call.200}")+"</Flow>"))
		if !r.Supported || !g.Callouts || !g.Deferred["Call.200"] || g.Nodes["Call"].Action.Service.Operation != "getPet" {
			t.Fatal(r)
		}
	})

	t.Run("no callouts", func(t *testing.T) {
		t.Parallel()
		g, r := compile(xAssign("s", "Assign", xStr("x")))
		if !r.Supported || g.Callouts || len(g.Uses.Services) != 0 {
			t.Fatal(r, g.Callouts, g.Uses)
		}
	})

	auto := svcCall("Pets.getPet", svcID+svcAuto)
	for _, tc := range []struct{ name, body, code, detail string }{
		{"unknown registration", svcCall("Nope.getPet", svcID), CodeUnsupportedOption, "Nope.getPet names no registration"},
		{"unknown operation", svcCall("Pets.nothing", svcID), CodeUnsupportedOption, "Pets.nothing names no operation"},
		{"inactive operation", svcCall("Pets.listPets", ""), CodeUnsupportedOption, "Pets.listPets names an inactive operation"},
		{"one segment", svcCall("Pets", svcID), CodeUnsupportedOption, "Pets isn't <Registration>.<operation>"},
		{"unknown input", svcCall("Pets.getPet", svcID+svcIn("bogus", xStr("x"))), CodeUnsupportedOption, "Pets.getPet has no input bogus"},
		{"required input", svcCall("Pets.getPet", svcIn("limit", "<numberValue>5</numberValue>")), CodeUnsupportedOption, "Pets.getPet requires the input id"},
		{"input twice", svcCall("Pets.getPet", svcID+svcIn("ID", xStr("8"))), CodeUnsupportedOption, "sets the input id twice"},
		{"nested array input", svcCall("Pets.getPet", svcID+svcIn("grid", xStr("x"))), CodeUnsupportedOption, "the type of the input grid"},
		{"input type", svcCall("Pets.getPet", svcID+svcIn("limit", xBool("true"))), CodeUnsupportedOption, "doesn't match the type of the input limit"},
		{"unknown output", svcCall("Pets.getPet", svcID+svcOut("500", "n")), CodeUnsupportedOption, "Pets.getPet has no output 500"},
		{"output type", svcCall("Pets.getPet", svcID+svcOut("responseCode", "b")), CodeUnsupportedOption, "the output responseCode doesn't match the type of b"},
		{"class output to text", svcCall("Pets.getPet", svcID+svcOut("default", "s")), CodeUnsupportedOption, "the output default doesn't match the type of s"},
		{"automatic unknown output", auto + xTemplate("{!Call.999}"), CodeInvalidReference, "Call.999"},
		{"automatic output written", auto + xAssign("Call.200", "Assign", "<numberValue>1</numberValue>"), CodeUnsupportedOption, "Call.200"},
		{"automatic output typed", auto + xAssign("b", "Assign", xRef("Call.200")), CodeUnsupportedOption, "Assign"},
		{"automatic output field", auto + xTemplate("{!Call.default.name}"), CodeInvalidReference, "Call.default.name"},
		{"automatic output default", auto + `<variables><name>v</name><dataType>Number</dataType><value><elementReference>Call.200</elementReference></value></variables>`, CodeUnsupportedOption, "Call.200"},
		{"text formula over a number", auto + xFormula("String", "{!Call.responseCode}"), CodeUnsupportedOption, "incompatible"},
		{"formula over a class output", auto + xFormula("String", "{!Call.default}"), CodeUnsupportedOption, "Call.default"},
		{"formula unknown output", auto + xFormula("String", "{!Call.999}"), CodeInvalidReference, "Call.999"},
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
}

func TestExternalServiceRefusedBeforeSave(t *testing.T) {
	registerForTest(t, "actionCalls")
	snap := beforeCatalog(t)
	snap.ExternalServices = serviceSnapshot().ExternalServices
	_, r := Compile(snap, beforeXML("Create", "", svcCall("Pets.getPet", svcID)))
	if len(r.Reasons) != 1 || !strings.Contains(r.Reasons[0].Message, "before-save") {
		t.Fatal(r)
	}
}

func TestExternalServiceRefusedInProcess(t *testing.T) {
	snap := processCatalog(t)
	snap.ExternalServices = serviceSnapshot().ExternalServices
	_, r := Compile(snap, []byte("<Flow><processType>InvocableProcess</processType><startElementReference>Call</startElementReference>"+
		svcCall("Pets.getPet", svcID)+"</Flow>"))
	for _, reason := range r.Reasons {
		if reason.Code == CodeUnsupportedOption && strings.Contains(reason.Message, "External Service actions aren't supported in processes") {
			return
		}
	}
	t.Fatal(r)
}

// TestFingerprintFieldType: the fingerprint changes with a used field's
// definition, with each object flag the compiler reads and with the
// registration's revision, and not with an unused field or another object.
func TestFingerprintFieldType(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "start", "variables", "textTemplates", "actionCalls")
	snapshot := func(change func(*metadata.Snapshot)) *metadata.Snapshot {
		s := serviceSnapshot()
		s.Objects = []metadata.Object{
			{Name: "Account", Createable: true, Queryable: true, Fields: []metadata.Field{{Name: "Name", Type: "string"}, {Name: "Description", Type: "textarea"}}},
			{Name: "Contact", Createable: true, Fields: []metadata.Field{{Name: "Email", Type: "email"}}},
		}
		if change != nil {
			change(s)
		}
		return s
	}
	content := []byte("<Flow><processType>AutoLaunchedFlow</processType><start/>" +
		"<variables><name>acc</name><dataType>SObject</dataType><objectType>Account</objectType></variables>" +
		xTemplate("{!acc.Name}") + svcCall("Pets.getPet", svcID) + "</Flow>")
	sum := func(s *metadata.Snapshot) [32]byte {
		t.Helper()
		g, r := Compile(s, content)
		if !r.Supported {
			t.Fatal(r)
		}
		return g.Fingerprint()
	}
	base := sum(snapshot(nil))
	if sum(snapshot(nil)) != base {
		t.Fatal("the fingerprint of one catalog changed")
	}
	account := func(change func(*metadata.Object)) func(*metadata.Snapshot) {
		return func(s *metadata.Snapshot) { change(&s.Objects[0]) }
	}
	contact := func(change func(*metadata.Object)) func(*metadata.Snapshot) {
		return func(s *metadata.Snapshot) { change(&s.Objects[1]) }
	}
	revision := func(s *metadata.Snapshot) {
		svc := s.ExternalServices["pets"]
		svc.Revision = 4
		s.ExternalServices["pets"] = svc
	}
	for name, change := range map[string]func(*metadata.Snapshot){
		"field type":      account(func(o *metadata.Object) { o.Fields[0].Type = "double" }),
		"createable":      account(func(o *metadata.Object) { o.Createable = false }),
		"updateable":      account(func(o *metadata.Object) { o.Updateable = true }),
		"deletable":       account(func(o *metadata.Object) { o.Deletable = true }),
		"queryable":       account(func(o *metadata.Object) { o.Queryable = false }),
		"validation rule": account(func(o *metadata.Object) { o.HasActiveValidationRules = true }),
		"workflow":        account(func(o *metadata.Object) { o.HasWorkflow = true }),
		"revision":        revision,
	} {
		if sum(snapshot(change)) == base {
			t.Errorf("%s: the fingerprint stayed", name)
		}
	}
	for name, change := range map[string]func(*metadata.Snapshot){
		"unused field":         account(func(o *metadata.Object) { o.Fields[1].Type = "string" }),
		"another object field": contact(func(o *metadata.Object) { o.Fields[0].Type = "string" }),
		"another object flag":  contact(func(o *metadata.Object) { o.HasWorkflow = true }),
	} {
		if sum(snapshot(change)) != base {
			t.Errorf("%s: the fingerprint changed", name)
		}
	}
}
