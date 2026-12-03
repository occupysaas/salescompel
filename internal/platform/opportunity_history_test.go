package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func historyCount(f writeFixture) int {
	return f.setupCount("SELECT count(*) FROM public.opportunity_history WHERE tenant_id=$1")
}
func TestOpportunityHistoryRows(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	if n := historyCount(f); n != 1 {
		t.Fatalf("create history: %d", n)
	}
	opportunityUpdate(t, f, id, map[string]any{"NextStep": "Call"})
	if n := historyCount(f); n != 1 {
		t.Fatalf("nontracked history: %d", n)
	}
	opportunityUpdate(t, f, id, map[string]any{"Amount": json.Number("125")})
	if n := historyCount(f); n != 2 {
		t.Fatalf("amount history: %d", n)
	}
	// Equivalent numeric/date values and an unchanged stage are no-ops.
	opportunityUpdate(t, f, id, map[string]any{"Amount": "125.00", "Probability": "10", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	if n := historyCount(f); n != 2 {
		t.Fatalf("no-op history: %d", n)
	}
	rows := queryAs(t, f, f.user, "SELECT Amount,StageName,Probability,CreatedById,CreatedDate,ForecastCategory FROM OpportunityHistory ORDER BY Amount NULLS FIRST").Records
	if rows[0]["Amount"] != nil || fmt.Sprint(rows[1]["Amount"]) != "125" {
		t.Fatal(rows)
	}
	for _, r := range rows {
		if r["CreatedById"] != f.user || r["StageName"] != "Qualify" || r["ForecastCategory"] != "Pipeline" || r["CreatedDate"] == nil {
			t.Fatal(r)
		}
	}
	for _, c := range []struct{ stage, category string }{{"Meet & Present", "Pipeline"}, {"Negotiate", "Pipeline"}, {"Closed Won", "Closed"}, {"Closed Lost", "Omitted"}} {
		opportunityUpdate(t, f, id, map[string]any{"StageName": c.stage})
		r := queryAs(t, f, f.user, "SELECT ForecastCategory FROM OpportunityHistory WHERE StageName = '"+c.stage+"'").Records
		if len(r) != 1 || r[0]["ForecastCategory"] != c.category {
			t.Fatal(r)
		}
	}
}
func TestOpportunityHistoryRefusesWrites(t *testing.T) {
	f := newWriteFixture(t)
	// Use a syntactically valid ID even before hooks can produce a row.
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		path := "sobjects/OpportunityHistory"
		body := "{}"
		if method != "POST" {
			path += "/008000000000000AAA"
		}
		if method == "DELETE" {
			body = ""
		}
		code, out := f.do(method, path, body, false)
		wantFailure(t, method, code, out, 400, "CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY")
		if got := out.([]any)[0].(map[string]any)["message"]; got != "entity type cannot be "+map[string]string{"POST": "inserted", "PATCH": "updated", "DELETE": "deleted"}[method]+": Opportunity History" {
			t.Fatal(got)
		}
	}
}
func TestOpportunityHistoryAtomicity(t *testing.T) {
	t.Run("Collections partial", func(t *testing.T) {
		f := newWriteFixture(t)
		code, out := f.do("POST", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"Valid","StageName":"Qualify","CloseDate":"2030-12-31"},{"attributes":{"type":"Opportunity"},"Name":"Invalid","Probability":101,"StageName":"Qualify","CloseDate":"2030-12-31"}]}`, false)
		if code != 200 {
			t.Fatal(code, out)
		}
		rows := out.([]any)
		if rows[0].(map[string]any)["success"] != true || rows[1].(map[string]any)["success"] != false {
			t.Fatal(out)
		}
		if n := historyCount(f); n != 1 {
			t.Fatal(n)
		}
		if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1"); n != 1 {
			t.Fatal(n)
		}
	})
	t.Run("Composite rollback", func(t *testing.T) {
		f := newWriteFixture(t)
		code, out := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","referenceId":"a","body":{"Name":"Valid","StageName":"Qualify","CloseDate":"2030-12-31"}},{"method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","referenceId":"b","body":{"Name":"Invalid","Probability":101,"StageName":"Qualify","CloseDate":"2030-12-31"}}]}`, false)
		if code != 200 {
			t.Fatal(code, out)
		}
		if n := historyCount(f); n != 0 {
			t.Fatal(n)
		}
		if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1"); n != 0 {
			t.Fatal(n)
		}
	})
}
func TestOpportunityHistoryFieldSecurity(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	opportunityUpdate(t, f, id, map[string]any{"Amount": json.Number("900")})
	std := f.newUser("history-reader", "Standard User")
	// Remove the profile grant; additive permission sets cannot deny a field.
	if _, e := f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Opportunity.Amount'`, f.tenant); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.pool.Exec(context.Background(), "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	code, out := std.query("SELECT Amount FROM OpportunityHistory")
	wantFailure(t, "hidden history amount", code, out, 400, "INVALID_FIELD")
	for _, q := range []string{
		"SELECT Id,(SELECT Amount FROM OpportunityHistories) FROM Opportunity",
		"SELECT SUM(Amount) FROM OpportunityHistory",
	} {
		code, out = std.query(q)
		wantFailure(t, q, code, out, 400, "INVALID_FIELD")
	}
	code, out = std.query("SELECT Id,StageName FROM OpportunityHistory")
	if code != 200 {
		t.Fatal(code, out)
	}
	rows := out.(map[string]any)["records"].([]any)
	if len(rows) != 2 {
		t.Fatal(out)
	}
	hid := rows[0].(map[string]any)["Id"].(string)
	code, out = std.do("GET", "sobjects/OpportunityHistory/"+hid, "", false)
	if code != 200 {
		t.Fatal(code, out)
	}
	if _, ok := out.(map[string]any)["Amount"]; ok {
		t.Fatal(out)
	}

	// The differently named category field inherits Opportunity FLS as well.
	code, out = std.query("SELECT ForecastCategory FROM OpportunityHistory")
	if code != 200 {
		t.Fatal(code, out)
	}
	if _, e := f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Opportunity.ForecastCategoryName'`, f.tenant); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.pool.Exec(context.Background(), "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	code, out = std.query("SELECT ForecastCategory FROM OpportunityHistory")
	wantFailure(t, "hidden history forecast category", code, out, 400, "INVALID_FIELD")
}
func TestOpportunityHistoryRecordAccess(t *testing.T) {
	f := newWriteFixture(t)
	owner := f.newUser("history-owner", "Standard User")
	peer := f.newUser("history-peer", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	id := mustCreate(t, f, owner.user, "Opportunity", opportunityData())
	hid := f.one("SELECT Id FROM OpportunityHistory", "Id")
	code, out := peer.query("SELECT Id FROM OpportunityHistory")
	if code != 200 || len(out.(map[string]any)["records"].([]any)) != 0 {
		t.Fatal(code, out)
	}
	code, out = peer.do("GET", "sobjects/OpportunityHistory/"+hid, "", false)
	wantFailure(t, "private history", code, out, 404, "NOT_FOUND")
	manualShare(t, f, "Opportunity", id, peer.user, "Read")
	code, out = peer.do("GET", "sobjects/OpportunityHistory/"+hid, "", false)
	if code != 200 {
		t.Fatal(code, out)
	}
}
func TestOpportunityDeleteCascades(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Person"})
	mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": c})
	manualShare(t, f, "Opportunity", id, f.user, "Read")
	if historyCount(f) != 1 {
		t.Fatal("missing initial history")
	}
	if e := deleteAs(t, f, f.user, "Opportunity", id); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"public.opportunity_history", "public.opportunity_contact_roles"} {
		if n := f.setupCount("SELECT count(*) FROM "+table+" WHERE tenant_id=$1 AND opportunity_id=$2", id); n != 0 {
			t.Fatal(table, n)
		}
	}
	if n := f.setupCount("SELECT count(*) FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", id); n != 0 {
		t.Fatal(n)
	}
}

// Exercise hooks with the restricted runtime login, whose history grants
// permit SELECT/INSERT only, including cascades driven by Opportunity DELETE.
func TestOpportunityRuntimeHistory(t *testing.T) {
	f := newWriteFixture(t)
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	id := f.created("Opportunity", opportunityJSON(t, opportunityData()))
	code, out := f.do("PATCH", "sobjects/Opportunity/"+id, `{"StageName":"Closed Won"}`, false)
	if code != 204 || historyCount(f) != 2 {
		t.Fatal(code, out, historyCount(f))
	}
	code, out = f.do("DELETE", "sobjects/Opportunity/"+id, "", false)
	if code != 204 || historyCount(f) != 0 {
		t.Fatal(code, out, historyCount(f))
	}
}

func TestOpportunityHistoryCollectionsRefusesWrites(t *testing.T) {
	f := newWriteFixture(t)
	mustCreate(t, f, f.user, "Opportunity", opportunityData())
	hid := f.one("SELECT Id FROM OpportunityHistory", "Id")
	for _, request := range []struct{ method, path, body string }{
		{"POST", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"OpportunityHistory"},"StageName":"Qualify"}]}`},
		{"PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"OpportunityHistory"},"Id":"` + hid + `","StageName":"Closed Won"}]}`},
		{"DELETE", "composite/sobjects?ids=" + hid + "&allOrNone=false", ""},
	} {
		code, out := f.do(request.method, request.path, request.body, false)
		rows, ok := out.([]any)
		if code != 200 || !ok || len(rows) != 1 {
			t.Fatalf("%s: %d %v", request.method, code, out)
		}
		item := rows[0].(map[string]any)
		if item["success"] != false || itemCode(item) != "CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY" {
			t.Fatalf("%s: %v", request.method, item)
		}
	}
	if n := historyCount(f); n != 1 {
		t.Fatal(n)
	}
}

func TestOpportunityHistoryUnknownCategoryRollsBack(t *testing.T) {
	f := newWriteFixture(t)
	if _, err := f.s.pool.Exec(context.Background(), "UPDATE sc_setup.opportunity_stages SET forecast_category_name='Unmapped' WHERE tenant_id=$1 AND api_name='Qualify'", f.tenant); err != nil {
		t.Fatal(err)
	}
	code, out := f.do("POST", "sobjects/Opportunity", opportunityJSON(t, opportunityData()), false)
	wantFailure(t, "unmapped category", code, out, 500, "SERVER_UNAVAILABLE")
	if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1"); n != 0 {
		t.Fatal(n)
	}
	if n := historyCount(f); n != 0 {
		t.Fatal(n)
	}
}
