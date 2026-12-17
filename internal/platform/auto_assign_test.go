package platform

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// The Sforce-Auto-Assign header on the REST-family writes (Plan 76, D76-09).

func TestAutoAssignHeaderParse(t *testing.T) {
	id, err := recordid.New("01Q")
	if err != nil {
		t.Fatal(err)
	}
	short := id[:15]
	long, err := recordid.Normalize("01Q", short)
	if err != nil {
		t.Fatal(err)
	}
	active := records.AutoAssign{Mode: records.AutoAssignActive}
	none := records.AutoAssign{Mode: records.AutoAssignNone}
	rule := func(id string) records.AutoAssign {
		return records.AutoAssign{Mode: records.AutoAssignRule, RuleID: id}
	}
	for _, c := range []struct {
		name  string
		set   bool
		value string
		want  records.AutoAssign
	}{
		{"absent", false, "", active},
		{"empty", true, "", active},
		{"true", true, "true", active},
		{"TRUE", true, "TRUE", active},
		{"spaced True", true, " True ", active},
		{"False", true, "False", none},
		{"FALSE", true, "FALSE", none},
		{"15-character ID", true, short, rule(long)},
		{"18-character ID", true, long, rule(long)},
		{"not an ID", true, "x", rule("x")},
	} {
		r := httptest.NewRequest("POST", apiBase+"sobjects/Lead", nil)
		if c.set {
			r.Header.Set("Sforce-Auto-Assign", c.value)
		}
		if got := autoAssignHeader(r); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestRESTCreateLeadAssigns: without the header a REST create runs the
// active rule (Review Focus 2).
func TestRESTCreateLeadAssigns(t *testing.T) {
	f := newAssignHTTP(t)
	f.postLead("Assign Web", "Web", nil)
	f.wantLeadOwner("Web", "Assign Web", f.ua.user)
	f.postLead("Assign Other", "Other", nil)
	f.wantLeadOwner("catch-all", "Assign Other", f.ub.user)
	f.postLead("Assign True", "Web", hdr("true"))
	f.wantLeadOwner("TRUE", "Assign True", f.ua.user)
}

func TestRESTCreateLeadHeaderFalse(t *testing.T) {
	f := newAssignHTTP(t)
	// Distinct names: SOQL equality ignores case.
	f.postLead("Assign upper FALSE", "Web", hdr("FALSE"))
	f.wantLeadOwner("FALSE", "Assign upper FALSE", f.user)
	f.postLead("Assign lower false", "Other", hdr("false"))
	f.wantLeadOwner("false", "Assign lower false", f.user)
}

// TestRESTCreateLeadHeaderRuleID: an inactive rule named by its 18- or
// 15-character ID runs instead of the active one.
func TestRESTCreateLeadHeaderRuleID(t *testing.T) {
	f := newAssignHTTP(t)
	id := f.one("SELECT Id FROM AssignmentRule WHERE Name = 'R2'", "Id")
	if id != f.rules["R2"] {
		t.Fatalf("R2 is %s by SOQL, %s stored", id, f.rules["R2"])
	}
	// R1 would give B for this source; R2 gives A.
	f.postLead("Assign R2 long", "Other", hdr(id))
	f.wantLeadOwner("18-character ID", "Assign R2 long", f.ua.user)
	f.postLead("Assign R2 short", "Other", hdr(id[:15]))
	f.wantLeadOwner("15-character ID", "Assign R2 short", f.ua.user)
}

// TestRESTPatchLeadReassigns: an update without the header runs the active
// rule; FALSE on an update keeps the owner.
func TestRESTPatchLeadReassigns(t *testing.T) {
	f := newAssignHTTP(t)
	id := f.postLead("Assign Patch", "Other", hdr("FALSE"))
	f.wantLeadOwner("created with FALSE", "Assign Patch", f.user)
	if code, out := f.assignDo("PATCH", "sobjects/Lead/"+id, `{"LeadSource":"Web"}`, nil); code != 204 {
		t.Fatalf("PATCH: %d %v", code, out)
	}
	f.wantLeadOwner("PATCH without header", "Assign Patch", f.ua.user)

	kept := f.postLead("Assign Patch False", "Other", hdr("FALSE"))
	if code, out := f.assignDo("PATCH", "sobjects/Lead/"+kept, `{"LeadSource":"Web"}`, hdr("FALSE")); code != 204 {
		t.Fatalf("PATCH FALSE: %d %v", code, out)
	}
	f.wantLeadOwner("PATCH with FALSE", "Assign Patch False", f.user)
}

// TestRESTInvalidAssignmentRuleID: another tenant's rule ID, or a value that
// is no ID, fails a Lead write and stores nothing; an Account create ignores
// the header (Review Focus 4).
func TestRESTInvalidAssignmentRuleID(t *testing.T) {
	f := newAssignHTTP(t)
	other := newWriteFixture(t)
	if other.tenant == f.tenant {
		t.Fatal("one tenant")
	}
	theirs := installLeadRules(other.readFixture, "T2", leadRule("T2", leadEntry(other.user)))["T2"]
	for i, value := range []string{theirs, theirs[:15], "x"} {
		company := fmt.Sprintf("Assign Invalid %d", i)
		code, out := f.assignDo("POST", "sobjects/Lead", "{"+leadFields(company, "Web")+"}", hdr(value))
		wantFailure(t, "Lead create with "+value, code, out, 400, "INVALID_CROSS_REFERENCE_KEY")
		if msg := out.([]any)[0].(map[string]any)["message"]; msg != "Invalid assignment rule ID" {
			t.Fatalf("message %v", msg)
		}
		if owners := f.leadsNamed(company); len(owners) != 0 {
			t.Fatalf("%s stored: %v", company, owners)
		}
	}
	code, out := f.assignDo("POST", "sobjects/Account", `{"Name":"Assign Invalid Account"}`, hdr(theirs))
	if code != 201 {
		t.Fatalf("Account create with a foreign rule ID: %d %v", code, out)
	}
}

// TestAutoAssignEveryRESTPath: every REST-family write reads the header.
func TestAutoAssignEveryRESTPath(t *testing.T) {
	f := newAssignHTTP(t)
	in := metadata.FieldInput{Object: "Lead", Name: "Assign_Key__c", Label: "Assign Key", Type: "Text", Length: 40, ExternalID: true}
	if _, e := metadata.CreateField(context.Background(), f.s.pool, f.tenant, in); e != nil {
		t.Fatal(e)
	}
	sub := func(company string) string {
		return `{"method":"POST","url":"/services/data/v65.0/sobjects/Lead","referenceId":"lead","body":{` + leadFields(company, "Web") + `}}`
	}
	paths := []struct {
		name, method string
		path         func(company string) string
		body         func(company string) string
		status       int
	}{
		{"composite allOrNone", "POST", func(string) string { return "composite" },
			func(c string) string { return `{"allOrNone":true,"compositeRequest":[` + sub(c) + `]}` }, 200},
		{"composite partial", "POST", func(string) string { return "composite" },
			func(c string) string { return `{"allOrNone":false,"compositeRequest":[` + sub(c) + `]}` }, 200},
		{"collections allOrNone", "POST", func(string) string { return "composite/sobjects" },
			func(c string) string {
				return `{"allOrNone":true,"records":[{"attributes":{"type":"Lead"},` + leadFields(c, "Web") + `}]}`
			}, 200},
		{"collections partial", "POST", func(string) string { return "composite/sobjects" },
			func(c string) string {
				return `{"allOrNone":false,"records":[{"attributes":{"type":"Lead"},` + leadFields(c, "Web") + `}]}`
			}, 200},
		{"tree", "POST", func(string) string { return "composite/tree/Lead" },
			func(c string) string {
				return `{"records":[{"attributes":{"type":"Lead","referenceId":"lead"},` + leadFields(c, "Web") + `}]}`
			}, 201},
		{"graph", "POST", func(string) string { return "composite/graph" },
			func(c string) string { return `{"graphs":[{"graphId":"g1","compositeRequest":[` + sub(c) + `]}]}` }, 200},
		{"batch", "POST", func(string) string { return "composite/batch" },
			func(c string) string {
				return batchJSON(batchItem("POST", "v65.0/sobjects/Lead", "{"+leadFields(c, "Web")+"}"))
			}, 200},
		{"upsert", "PATCH", func(c string) string { return "sobjects/Lead/Assign_Key__c/" + url.PathEscape(c) },
			func(c string) string { return "{" + leadFields(c, "Web") + "}" }, 201},
	}
	for _, p := range paths {
		for _, header := range []*string{nil, hdr("FALSE")} {
			want, label := f.ua.user, p.name+" without header"
			company := "Assign " + p.name + " default"
			if header != nil {
				want, label = f.user, p.name+" with FALSE"
				company = "Assign " + p.name + " false"
			}
			code, out := f.assignDo(p.method, p.path(company), p.body(company), header)
			if code != p.status {
				t.Fatalf("%s: %d %v", label, code, out)
			}
			f.wantLeadOwner(label, company, want)
		}
	}
}
