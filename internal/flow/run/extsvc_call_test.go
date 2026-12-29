package run

// Tests of the External Service action: a call that fills its outputs, its
// faults, and what a fault message and the wire hold (Plan 105, Task 24).
// Database and a TLS listener on 127.0.0.1 (extsvc_fixture_test.go).

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"salescompel/internal/callout"
	"salescompel/internal/records"
)

// petFlow calls Pets.getPet for the pet "ok" and reads its name. With auto
// it reads the outputs the action stores automatically, the 2XX output under
// two spellings; else it binds them through output parameters. No flow
// declares the Pet's Owner class.
func petFlow(auto bool) string {
	vars := apexOutput("code", "Number") + apexOutput("name1", "String") + apexOutput("name2", "String") +
		apexVariable("pet", "Pet", false) + apexVariable("pet2", "Pet", false)
	body := svcIn("id", apexText("ok")) + apexNext("connector", "Read")
	read := apexAssign("Read", "", apexItem("name1", "Assign", apexRef("pet.name")))
	if auto {
		body += "<storeOutputAutomatically>true</storeOutputAutomatically>"
		read = apexAssign("Read", "",
			apexItem("pet", "Assign", apexRef("Call.2XX")),
			apexItem("pet2", "Assign", apexRef("Call.2xx")),
			apexItem("code", "Assign", apexRef("Call.responseCode")),
			apexItem("name1", "Assign", apexRef("pet.name")),
			apexItem("name2", "Assign", apexRef("pet2.name")))
	} else {
		body += svcOut("responseCode", "code") + svcOut("2XX", "pet")
	}
	return svcHead + vars + svcAction("Pets.getPet", body) + read + "</Flow>"
}

func TestExternalServiceCall(t *testing.T) {
	f := newCalloutFixture(t)
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprintf("automatic outputs %v", auto), func(t *testing.T) {
			before := len(f.requests())
			r := f.run(t, f.compile(t, petFlow(auto)), input{}, nil)
			want := map[string]string{"code": "200", "name1": "Rex"}
			if auto {
				want["name2"] = "Rex" // stored under Call.2xx as well as Call.2XX
			}
			if !r.OK {
				t.Fatalf("%+v", r)
			}
			for name, w := range want {
				if got := fmt.Sprint(r.Outputs[name]); got != w {
					t.Errorf("%s = %s, want %s", name, got, w)
				}
			}
			seen := f.requests()[before:]
			if len(seen) != 1 || seen[0].path != "/pets/ok" || seen[0].header.Get("Accept") != "application/json" {
				t.Fatalf("the listener saw %+v, want one GET /pets/ok", seen)
			}
			if !f.slotFree(t) {
				t.Error("the response's in-flight slot was not released")
			}
		})
	}
}

// An output bound to a field path of an Apex-defined variable takes the
// field's type, not a text field's.
func TestExternalServiceOutputToField(t *testing.T) {
	f := newCalloutFixture(t)
	src := svcHead + apexVariable("visit", "Visit", false) + apexOutput("name", "String") +
		svcAction("Pets.getPet", svcIn("id", apexText("ok"))+svcOut("2XX", "visit.pet")+apexNext("connector", "Read")) +
		apexAssign("Read", "", apexItem("name", "Assign", apexRef("visit.pet.name"))) + "</Flow>"
	r := f.run(t, f.compile(t, src), input{}, nil)
	if !r.OK || fmt.Sprint(r.Outputs["name"]) != "Rex" {
		t.Fatalf("%+v", r)
	}
}

func TestExternalServiceFaults(t *testing.T) {
	f := newCalloutFixture(t)
	for _, tc := range []struct {
		name, action, id, code string
		sent                   bool // the listener receives the request
		gone                   bool // the credential points at a closed listener
	}{
		{"undeclared status", "Pets.getPet", "teapot", "CALLOUT_UNEXPECTED_STATUS", true, false},
		{"HTTP Callout redirect", "Inferred.getPet", "moved", "CALLOUT_UNEXPECTED_STATUS", true, false},
		{"unusable path parameter", "Pets.getPet", "a/b", "CALLOUT_INVALID_PARAMETER", false, false},
		{"body type", "Pets.getPet", "bad", "CALLOUT_INVALID_RESPONSE", true, false},
		{"listener gone", "Pets.getPet", "ok", "CALLOUT_FAILED", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.gone {
				f.src.setURL(f.closed)
				defer f.src.setURL(f.live)
			}
			before := len(f.requests())
			loads, _ := f.src.state()
			failed := f.run(t, f.compile(t, faultFlow(tc.action, tc.id, "")), input{}, nil)
			if !hasCode(failed, tc.code) || failed.Errors[0].Element != "Call" {
				t.Fatalf("without a fault connector: %+v", failed)
			}
			caught := f.run(t, f.compile(t, faultFlow(tc.action, tc.id, "Caught")), input{}, nil)
			if !caught.OK || caught.Outputs["outFault"] != failed.Errors[0].Message {
				t.Fatalf("with a fault connector: %+v, want outFault %q", caught, failed.Errors[0].Message)
			}
			sent, want := len(f.requests())-before, 0
			if tc.sent {
				want = 2
			}
			if sent != want {
				t.Errorf("the listener saw %d requests, want %d", sent, want)
			}
			if now, _ := f.src.state(); tc.code == "CALLOUT_INVALID_PARAMETER" && now != loads {
				t.Errorf("a request that can't be built read the credential %d times", now-loads)
			}
			if !f.slotFree(t) {
				t.Error("an in-flight slot was not released")
			}
		})
	}

	// The callout's result is lost; the fault connector belongs to a graph
	// that may no longer hold, so the interview fails.
	t.Run("catalog changed", func(t *testing.T) {
		f.setChanged(true)
		defer f.setChanged(false)
		r := f.run(t, f.compile(t, faultFlow("Pets.getPet", "ok", "Caught")), input{}, nil)
		if !hasCode(r, "CALLOUT_CATALOG_CHANGED") || r.Errors[0].Message != records.ErrCatalogChanged.Error() {
			t.Fatalf("%+v", r)
		}
		if !f.slotFree(t) {
			t.Error("the in-flight slot was not released")
		}
	})
}

// noteInput gives noteFlow its query, header and body values.
func noteInput(t *testing.T, q, h, b string) input {
	t.Helper()
	in := input{}
	for name, v := range map[string]string{"q": q, "h": h, "b": b} {
		raw, err := json.Marshal(v)
		check(t, err)
		in[name] = raw
	}
	return in
}

func TestCalloutErrorsHideValues(t *testing.T) {
	f := newCalloutFixture(t)
	secrets := []string{"s3cr3t-q", "s3cr3t-h", "s3cr3t-b", "s3cr3t-p"}
	in := noteInput(t, secrets[0], secrets[1], secrets[2])
	spent := func(t *testing.T) *callout.Budget {
		b := callout.NewBudget()
		spend(t, b, 1, 120*time.Second, 1000*time.Second)
		return b
	}
	// A case without in sends the three values above; one without budget
	// has a fresh budget.
	for _, tc := range []struct {
		name, mode, code string
		gone             bool
		in               input
		budget           func(*testing.T) *callout.Budget
	}{
		{"listener gone", "ok", "CALLOUT_FAILED", true, nil, nil},
		{"undeclared status", "teapot", "CALLOUT_UNEXPECTED_STATUS", false, nil, nil},
		{"path parameter", secrets[3] + "/x", "CALLOUT_INVALID_PARAMETER", false, nil, nil},
		{"header value", "ok", "CALLOUT_INVALID_PARAMETER", false, noteInput(t, secrets[0], secrets[1]+"\r\nX: y", secrets[2]), nil},
		{"spent budget", "ok", "CALLOUT_FAILED", false, nil, spent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.gone {
				f.src.setURL(f.closed)
				defer f.src.setURL(f.live)
			}
			values := in
			if tc.in != nil {
				values = tc.in
			}
			var b *callout.Budget
			if tc.budget != nil {
				b = tc.budget(t)
			}
			r := f.run(t, f.compile(t, noteFlow(tc.mode)), values, b)
			if !hasCode(r, tc.code) {
				t.Fatalf("%+v", r)
			}
			if containsAny(r.Errors[0].Message, secrets...) {
				t.Errorf("the fault message holds a value: %q", r.Errors[0].Message)
			}
		})
	}
	// The request that drew the 418 carried all three values.
	seen := f.requests()
	if len(seen) != 1 || seen[0].query != "q="+secrets[0] || seen[0].header.Get("X-Note") != secrets[1] || string(seen[0].body) != secrets[2] {
		t.Fatalf("the listener saw %+v", seen)
	}
}

// TestExternalServiceVerbatim: flow data holding a $Credential merge field
// reaches the wire as it is (spec "Running an action" 5).
func TestExternalServiceVerbatim(t *testing.T) {
	f := newCalloutFixture(t)
	const merge = "{!$Credential.Password}"
	r := f.run(t, f.compile(t, noteFlow("ok")), noteInput(t, "x", merge, merge), nil)
	if !r.OK || r.Outputs["note"] != "noted" {
		t.Fatalf("%+v", r)
	}
	seen := f.requests()
	if len(seen) != 1 || string(seen[0].body) != merge || seen[0].header.Get("X-Note") != merge {
		t.Fatalf("the listener saw %+v", seen)
	}
}
