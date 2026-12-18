package flow

import (
	"reflect"
	"testing"
)

func TestCheckEmptyRegistry(t *testing.T) {
	r := Check(fixture(t))
	m := msgRuntimeMissing
	want := Report{Reasons: []Reason{
		{"processType", "AutoLaunchedFlow/RecordAfterSave", CodeRuntimeMissing, m},
		{"variables", "counter", CodeRuntimeMissing, m},
		{"start", "", CodeRuntimeMissing, m},
		{"decisions", "Check_Rating", CodeRuntimeMissing, m},
		{"recordUpdates", "Mark_Hot", CodeRuntimeMissing, m},
	}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("Check:\n got %+v\nwant %+v", r, want)
	}
	if m != "Flows don't run in SalesCompel yet" {
		t.Fatalf("message %q", m)
	}
	// A flow without elements still needs its type.
	if r = Check([]byte(`<Flow/>`)); r.Supported || len(r.Reasons) != 2 || r.Reasons[0].Element != "processType" || r.Reasons[1].Element != "start" {
		t.Fatalf("<Flow/>: %+v", r)
	}
}

func TestCheckPartlyRegistered(t *testing.T) {
	registerForTest(t, "variables", "start", "decisions")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	r := Check(fixture(t))
	want := Report{Reasons: []Reason{{"recordUpdates", "Mark_Hot", CodeRuntimeMissing, msgRuntimeMissing}}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("got %+v", r)
	}
	registerForTest(t, "recordUpdates")
	if r = Check(fixture(t)); !r.Supported || len(r.Reasons) != 0 {
		t.Fatalf("all registered: %+v", r)
	}
}

func TestCheckUnparseable(t *testing.T) {
	registerTypeForTest(t, "", "")
	for _, in := range []string{"not xml", "<Flow>", "<Flow><label>\xff</label></Flow>"} {
		r := Check([]byte(in))
		if r.Supported || len(r.Reasons) != 1 || r.Reasons[0].Code != CodeUnparseable || r.Reasons[0].Message == "" {
			t.Errorf("%q: %+v", in, r)
		}
	}
}
