package run

import (
	"encoding/json"
	"net/http"
	"testing"

	"salescompel/internal/extsvc"
	"salescompel/internal/metadata"
)

// An input is converted to the operation's declared type, as an assignment to
// a variable of that type is; a null one is not sent.
func TestExternalServiceInputTypes(t *testing.T) {
	f := newCalloutFixture(t)
	pets := f.snap.ExternalServices[extsvc.FoldName("Pets")]
	model := *pets.Model
	count := extsvc.Operation{Name: "count", Method: http.MethodPost, Path: "/notes/ok", Active: true,
		Inputs: []extsvc.Param{
			{Name: "n", FlowName: "n", In: "query", Type: extsvc.DataType{Kind: extsvc.KindNumber}},
			{Name: "body", FlowName: "body", In: "body", Type: extsvc.DataType{Kind: extsvc.KindString}},
		},
		Outputs: []extsvc.Output{{Name: "200", Type: extsvc.DataType{Kind: extsvc.KindString}}}}
	model.Operations = append(model.Operations[:len(model.Operations):len(model.Operations)], count)
	pets.Model = &model
	f.snap.ExternalServices = map[string]metadata.ExternalService{extsvc.FoldName("Pets"): pets}
	number := func(name string) string {
		return "<variables><name>" + name + "</name><dataType>Number</dataType><isInput>true</isInput><scale>2</scale></variables>"
	}
	g := f.compile(t, svcHead+number("a")+number("b")+
		svcAction("Pets.count", svcIn("n", apexRef("a"))+svcIn("body", apexRef("b")))+"</Flow>")
	for _, tc := range []struct{ name, a, b, query, body string }{
		{"converted", "1.5", "2.25", "n=2", "2.25"},
		{"null", "null", "null", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(f.requests())
			r := f.run(t, g, input{"a": json.RawMessage(tc.a), "b": json.RawMessage(tc.b)}, nil)
			seen := f.requests()[before:]
			if !r.OK || len(seen) != 1 || seen[0].query != tc.query || string(seen[0].body) != tc.body {
				t.Fatalf("%+v, requests %+v", r, seen)
			}
		})
	}
}

// A response that would pass the interview's memory limit ends the interview
// with the limit error before it is built.
func TestExternalServiceResponseLimit(t *testing.T) {
	f := newCalloutFixture(t)
	old := maxInterviewBytes
	maxInterviewBytes = 400 // over what the interview keeps, under what the pet takes to build
	defer func() { maxInterviewBytes = old }()
	src := svcHead + apexVariable("pet", "Pet", false) + svcAction("Pets.getPet", svcIn("id", apexText("ok"))+svcOut("2XX", "pet")) + "</Flow>"
	r := f.run(t, f.compile(t, src), input{}, nil)
	if !hasCode(r, "LIMIT_EXCEEDED") || len(f.requests()) != 1 {
		t.Fatalf("%+v", r)
	}
}
