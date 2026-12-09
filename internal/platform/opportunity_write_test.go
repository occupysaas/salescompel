package platform

import (
	"encoding/json"
	"fmt"
	"testing"
)

func opportunityData() map[string]any {
	return map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2030-12-31"}
}
func opportunityRow(t *testing.T, f writeFixture, id string) map[string]any {
	t.Helper()
	return queryAs(t, f, f.user, "SELECT StageName,Probability,IsClosed,IsWon,ForecastCategoryName,CloseDate FROM Opportunity WHERE Id = '"+id+"'").Records[0]
}
func opportunityUpdate(t *testing.T, f writeFixture, id string, data map[string]any) {
	t.Helper()
	if e := updateAs(t, f, f.user, "Opportunity", id, data); e != nil {
		t.Fatal(e)
	}
}
func TestOpportunityStageDefaults(t *testing.T) {
	f := newWriteFixture(t)
	std := sharingUser(t, f, "opp-default", "Standard User")
	id := mustCreate(t, f, std, "Opportunity", opportunityData())
	r := opportunityRow(t, f, id)
	if fmt.Sprint(r["Probability"]) != "10" || r["IsClosed"] != false || r["IsWon"] != false || r["ForecastCategoryName"] != "Pipeline" {
		t.Fatal(r)
	}
	for _, tc := range []struct{ stage, probability string }{{"Meet & Present", "25"}, {"Propose", "50"}, {"Negotiate", "75"}} {
		opportunityUpdate(t, f, id, map[string]any{"StageName": tc.stage})
		if r := opportunityRow(t, f, id); fmt.Sprint(r["Probability"]) != tc.probability || r["ForecastCategoryName"] != "Pipeline" || r["IsClosed"] != false || r["IsWon"] != false {
			t.Fatal(r)
		}
	}
	opportunityUpdate(t, f, id, map[string]any{"StageName": "Closed Won"})
	r = opportunityRow(t, f, id)
	if fmt.Sprint(r["Probability"]) != "100" || r["IsClosed"] != true || r["IsWon"] != true || r["ForecastCategoryName"] != "Closed" || r["CloseDate"] != "2030-12-31" {
		t.Fatal(r)
	}
}
func TestOpportunityProbabilityKept(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for _, data := range []map[string]any{
		{"StageName": "Propose", "Probability": json.Number("35")}, {"Amount": json.Number("25")}, {"StageName": "Propose"},
	} {
		opportunityUpdate(t, f, id, data)
		if r := opportunityRow(t, f, id); fmt.Sprint(r["Probability"]) != "35" {
			t.Fatal(r)
		}
	}
}
func TestOpportunityDerivedFieldsReadOnly(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for _, field := range []string{"IsClosed", "IsWon", "ForecastCategoryName"} {
		for _, method := range []string{"POST", "PATCH"} {
			data := map[string]any{field: true}
			path := "sobjects/Opportunity/" + id
			if field == "ForecastCategoryName" {
				data[field] = "Closed"
			}
			if method == "POST" {
				path = "sobjects/Opportunity"
				for k, v := range opportunityData() {
					data[k] = v
				}
			}
			body := opportunityJSON(t, data)
			code, out := f.do(method, path, body, false)
			wantFailure(t, field, code, out, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
			wantFields(t, field, out, field)
			if got := out.([]any)[0].(map[string]any)["message"]; got != "Unable to create/update fields: "+field+". Please check the security settings of this field and verify that it is read/write for your profile or permission set." {
				t.Fatal(got)
			}
		}
	}
}
func TestOpportunityUnknownStage(t *testing.T) {
	f := newWriteFixture(t)
	for _, tc := range []struct{ stage, category string }{{"No Such Stage", "Omitted"}, {"Prospecting", "Closed"}} {
		data := opportunityData()
		data["StageName"] = tc.stage
		id := mustCreate(t, f, f.user, "Opportunity", data)
		check := func() {
			t.Helper()
			r := opportunityRow(t, f, id)
			if fmt.Sprint(r["Probability"]) != "0" || r["ForecastCategoryName"] != tc.category || r["IsClosed"] != false || r["IsWon"] != false {
				t.Fatal(r)
			}
		}
		check()
		opportunityUpdate(t, f, id, map[string]any{"Probability": "37"})
		opportunityUpdate(t, f, id, map[string]any{"StageName": tc.stage})
		if r := opportunityRow(t, f, id); fmt.Sprint(r["Probability"]) != "37" {
			t.Fatal(r)
		}
		opportunityUpdate(t, f, id, map[string]any{"StageName": "Closed Won"})
		opportunityUpdate(t, f, id, map[string]any{"StageName": tc.stage})
		check()
		rows := queryAs(t, f, f.user, "SELECT Probability,ForecastCategory FROM OpportunityHistory WHERE OpportunityId = '"+id+"' AND StageName = '"+tc.stage+"'").Records
		if len(rows) != 3 {
			t.Fatal(rows)
		}
		for _, r := range rows {
			if r["ForecastCategory"] != tc.category {
				t.Fatal(r)
			}
		}
	}
}

// Contact.AccountId and Opportunity.AccountId cascade (Plan 30): deleting
// the Account deletes its open opportunities and contacts with it.
func TestOpportunityAccountCascadeDelete(t *testing.T) {
	f := newWriteFixture(t)
	data := opportunityData()
	data["AccountId"] = f.account
	mustCreate(t, f, f.user, "Opportunity", data)
	mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Cascaded", "AccountId": f.account})
	if e := deleteAs(t, f, f.user, "Account", f.account); e != nil {
		t.Fatal(e)
	}
	for _, q := range []string{"SELECT Id FROM Opportunity WHERE AccountId = '" + f.account + "'", "SELECT Id FROM Contact WHERE AccountId = '" + f.account + "'"} {
		if rows := queryAs(t, f, f.user, q).Records; len(rows) != 0 {
			t.Fatal(q, rows)
		}
	}
}
func TestOpportunityContactRolePrimary(t *testing.T) {
	f := newWriteFixture(t)
	a := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	b := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Person"})
	role := func(opp string, primary bool) string {
		return mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": c, "IsPrimary": primary})
	}
	r1, r2, r3 := role(a, true), role(a, false), role(b, true)
	if e := updateAs(t, f, f.user, "OpportunityContactRole", r2, map[string]any{"IsPrimary": true}); e != nil {
		t.Fatal(e)
	}
	for id, want := range map[string]bool{r1: false, r2: true, r3: true} {
		r := queryAs(t, f, f.user, "SELECT IsPrimary FROM OpportunityContactRole WHERE Id = '"+id+"'").Records[0]
		if r["IsPrimary"] != want {
			t.Fatal(id, r)
		}
	}
	// A newly created primary also demotes the current primary.
	role(a, true)
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2 AND is_primary", a); n != 1 {
		t.Fatal(n)
	}
	if e := deleteAs(t, f, f.user, "Contact", c); e != nil {
		t.Fatal(e)
	}
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_contact_roles WHERE tenant_id=$1"); n != 0 {
		t.Fatal(n)
	}
}

func opportunityJSON(t *testing.T, value any) string {
	t.Helper()
	b, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
