package platform

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// forecastTeam is a three-level role hierarchy: top above boss above two reps,
// and an outsider with no role.
type forecastTeam struct{ top, boss, rep1, rep2, outsider readFixture }

func newForecastTeam(t *testing.T, f writeFixture) forecastTeam {
	t.Helper()
	ceo := f.created("UserRole", `{"Name":"F81 CEO","DeveloperName":"F81_CEO"}`)
	vp := f.created("UserRole", fmt.Sprintf(`{"Name":"F81 VP","DeveloperName":"F81_VP","ParentRoleId":%q}`, ceo))
	rep := f.created("UserRole", fmt.Sprintf(`{"Name":"F81 Rep","DeveloperName":"F81_Rep","ParentRoleId":%q}`, vp))
	team := forecastTeam{top: f.newUser("f81-top", "Standard User"), boss: f.newUser("f81-boss", "Standard User"),
		rep1: f.newUser("f81-rep1", "Standard User"), rep2: f.newUser("f81-rep2", "Standard User"), outsider: f.newUser("f81-out", "Standard User")}
	for user, role := range map[string]string{team.top.user: ceo, team.boss.user: vp, team.rep1.user: rep, team.rep2.user: rep} {
		if code, body := f.do("PATCH", "sobjects/User/"+user, `{"UserRoleId":"`+role+`"}`, false); code != 204 {
			t.Fatal(code, body)
		}
	}
	return team
}

// forecastOpp creates an opportunity owned by its creator and puts it in a
// forecast category.
func forecastOpp(t *testing.T, f writeFixture, owner readFixture, amount, closeDate, category string) string {
	t.Helper()
	id := owner.created("Opportunity", fmt.Sprintf(`{"Name":"F81 %s %s","StageName":"Prospecting","CloseDate":%q,"Amount":%q}`, category, amount, closeDate, amount))
	if _, err := f.s.pool.Exec(context.Background(), "SELECT set_config('salescompel.tenant_id',$1,false)", f.tenant); err != nil {
		t.Fatal(err)
	}
	tag, err := f.s.pool.Exec(context.Background(), "UPDATE public.opportunities SET forecast_category_name=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, id, category)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(err, tag)
	}
	return id
}

const forecastMarch, forecastApril = "026000000203103AAA", "026000000203104AAA"

// forecastItems lists what as reads of one month: "owner category own/total/owner's view/manager's view[*]".
func forecastItems(as readFixture, period string, names map[string]string) string {
	var out []string
	for _, r := range as.rows("SELECT OwnerId, ForecastingItemCategory, OwnerOnlyAmount, AmountWithoutAdjustments, AmountWithoutManagerAdjustment, ForecastAmount, HasAdjustment FROM ForecastingItem WHERE PeriodId = '" + period + "'") {
		m := r.(map[string]any)
		line := fmt.Sprintf("%s %s %v/%v/%v/%v", names[m["OwnerId"].(string)], m["ForecastingItemCategory"], m["OwnerOnlyAmount"], m["AmountWithoutAdjustments"], m["AmountWithoutManagerAdjustment"], m["ForecastAmount"])
		if m["HasAdjustment"] == true {
			line += "*"
		}
		out = append(out, line)
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

// D81-03 to D81-08: items are calculated from opportunities up the role
// hierarchy, adjustments replace what is below them, and each user reads
// their own part of the hierarchy.
func TestForecastItemsAndAdjustments(t *testing.T) {
	f := newWriteFixture(t)
	team := newForecastTeam(t, f)
	names := map[string]string{team.top.user: "top", team.boss.user: "boss", team.rep1.user: "rep1", team.rep2.user: "rep2", team.outsider.user: "out", f.user: "admin"}
	pipeline := forecastOpp(t, f, team.rep1, "100.00", "2031-03-10", "Pipeline")
	forecastOpp(t, f, team.rep1, "200.00", "2031-03-31", "Commit")
	forecastOpp(t, f, team.rep2, "50.00", "2031-03-01", "Commit")
	forecastOpp(t, f, team.boss, "1000.00", "2031-03-15", "Commit")
	forecastOpp(t, f, team.rep1, "70.00", "2031-04-01", "Closed")
	forecastOpp(t, f, team.rep1, "999.00", "2031-03-05", "Omitted")
	forecastOpp(t, f, team.outsider, "5.00", "2031-03-05", "Commit")

	march := "boss CommitOnly 1000/1250/1250/1250; boss PipelineOnly 0/100/100/100; rep1 CommitOnly 200/200/200/200; rep1 PipelineOnly 100/100/100/100; rep2 CommitOnly 50/50/50/50"
	if got := forecastItems(team.boss, forecastMarch, names); got != march {
		t.Fatalf("boss reads %s", got)
	}
	if got := forecastItems(team.rep1, forecastMarch, names); got != "rep1 CommitOnly 200/200/200/200; rep1 PipelineOnly 100/100/100/100" {
		t.Fatalf("rep1 reads %s", got)
	}
	if got := forecastItems(team.rep1, forecastApril, names); got != "rep1 ClosedOnly 70/70/70/70" {
		t.Fatalf("rep1 reads April %s", got)
	}
	if got := forecastItems(team.outsider, forecastMarch, names); got != "out CommitOnly 5/5/5/5" {
		t.Fatalf("outsider reads %s", got)
	}
	if got := forecastItems(f.readFixture, forecastMarch, names); !strings.Contains(got, "out CommitOnly") || !strings.Contains(got, "top CommitOnly 0/1250/1250/1250") {
		t.Fatalf("admin reads %s", got)
	}
	if got := team.boss.rows("SELECT Owner.Name, Period.StartDate, Period.Type, ForecastingType.DeveloperName, ForecastCategoryName FROM ForecastingItem WHERE OwnerId = '" + team.boss.user + "' AND ForecastingItemCategory = 'CommitOnly'"); len(got) != 1 ||
		got[0].(map[string]any)["Period"].(map[string]any)["StartDate"] != "2031-03-01" || got[0].(map[string]any)["ForecastingType"].(map[string]any)["DeveloperName"] != "OpportunityRevenue" || got[0].(map[string]any)["ForecastCategoryName"] != "Commit" {
		t.Fatalf("relationships %v", got)
	}

	// An item has a record ID: it is fetched and filtered by it, by those who can read it.
	item := team.boss.one("SELECT Id FROM ForecastingItem WHERE OwnerId = '"+team.boss.user+"' AND ForecastingItemCategory = 'CommitOnly'", "Id")
	if code, body := team.boss.do("GET", "sobjects/ForecastingItem/"+item, "", false); code != 200 || fmt.Sprint(body.(map[string]any)["ForecastAmount"]) != "1250" {
		t.Fatalf("retrieve an item: %d %v", code, body)
	}
	if got := team.top.rows("SELECT Id FROM ForecastingItem WHERE Id = '" + item + "'"); len(got) != 1 {
		t.Fatalf("filter by item ID: %v", got)
	}
	if code, body := team.rep1.do("GET", "sobjects/ForecastingItem/"+item, "", false); code != 404 {
		t.Fatalf("rep1 retrieves the boss's item: %d %v", code, body)
	}

	// The boss adjusts rep1's Commit forecast; everyone above sees it.
	adjust := func(as readFixture, owner, category, amount string) (int, any) {
		return as.do("POST", "sobjects/ForecastingAdjustment", fmt.Sprintf(`{"ForecastOwnerId":%q,"StartDate":"2031-03-20","ForecastingItemCategory":%q,"AdjustedAmount":%q,"AdjustmentNote":"F81"}`, owner, category, amount), false)
	}
	code, body := adjust(team.rep1, team.boss.user, "CommitOnly", "1")
	wantREST(t, "adjust upward", code, body, 400, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY")
	code, body = adjust(team.rep1, team.rep1.user, "CommitOnly", "1")
	wantREST(t, "adjust yourself", code, body, 400, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY")
	code, body = adjust(team.rep1, team.rep2.user, "CommitOnly", "1")
	wantREST(t, "adjust a peer", code, body, 400, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY")
	code, body = adjust(team.boss, team.rep1.user, "PipelineOnly", "1")
	wantREST(t, "adjust pipeline", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	code, body = adjust(team.boss, team.rep1.user, "CommitOnly", "500.00")
	if code != 201 {
		t.Fatal(code, body)
	}
	first := body.(map[string]any)["id"].(string)
	code, body = adjust(team.boss, team.rep1.user, "CommitOnly", "2")
	wantREST(t, "second adjustment of one item", code, body, 400, "DUPLICATE_VALUE")
	if got := forecastItems(team.top, forecastMarch, names); !strings.Contains(got, "rep1 CommitOnly 200/200/200/500*") || !strings.Contains(got, "boss CommitOnly 1000/1250/1550/1550;") || !strings.Contains(got, "top CommitOnly 0/1250/1550/1550") {
		t.Fatalf("after the boss's adjustment: %s", got)
	}
	if code, body = adjust(team.top, team.rep1.user, "CommitOnly", "900"); code != 201 {
		t.Fatal(code, body)
	}
	override := body.(map[string]any)["id"].(string)
	if got := forecastItems(team.top, forecastMarch, names); !strings.Contains(got, "rep1 CommitOnly 200/200/200/900*") || !strings.Contains(got, "top CommitOnly 0/1250/1950/1950") {
		t.Fatalf("top should replace the boss's adjustment once: %s", got)
	}
	if got := forecastItems(team.boss, forecastMarch, names); !strings.Contains(got, "boss CommitOnly 1000/1250/1550/1550;") || !strings.Contains(got, "rep1 CommitOnly 200/200/200/500*") {
		t.Fatalf("top changed the boss's forecast: %s", got)
	}
	stored := team.boss.rows("SELECT OwnerId, ForecastOwnerId, StartDate, PeriodId, ForecastCategoryName, ForecastingItem.ForecastAmount, AdjustedAmount FROM ForecastingAdjustment")
	if len(stored) != 1 {
		t.Fatalf("boss reads adjustments %v", stored)
	}
	if a := stored[0].(map[string]any); a["OwnerId"] != team.boss.user || a["StartDate"] != "2031-03-01" || a["PeriodId"] != forecastMarch || a["ForecastCategoryName"] != "Commit" ||
		fmt.Sprint(a["ForecastingItem"].(map[string]any)["ForecastAmount"]) != "500" {
		t.Fatalf("adjustment %v", a)
	}
	// rep1 reads their own forecast as they made it: no sign of the adjustment.
	if got := forecastItems(team.rep1, forecastMarch, names); got != "rep1 CommitOnly 200/200/200/200; rep1 PipelineOnly 100/100/100/100" {
		t.Fatalf("rep1 reads their adjusted item as %s", got)
	}
	if got := team.rep1.rows("SELECT Id FROM ForecastingAdjustment"); len(got) != 0 {
		t.Fatalf("rep1 reads the adjustment of their own forecast: %v", got)
	}

	if code, body = team.top.do("DELETE", "sobjects/ForecastingAdjustment/"+override, "", false); code != 204 {
		t.Fatal(code, body)
	}
	// The top adjusts the boss: the adjustment nearest a user replaces what is below it.
	if code, body = adjust(team.top, team.boss.user, "CommitOnly", "2000.00"); code != 201 {
		t.Fatal(code, body)
	}
	if got := forecastItems(team.top, forecastMarch, names); !strings.Contains(got, "boss CommitOnly 1000/1250/1550/2000*") || !strings.Contains(got, "top CommitOnly 0/1250/2000/2000") {
		t.Fatalf("after the top's adjustment: %s", got)
	}
	if got := team.boss.rows("SELECT Id FROM ForecastingAdjustment"); len(got) != 1 {
		t.Fatalf("boss reads the adjustment of their own forecast: %v", got)
	}
	if got := forecastItems(team.boss, forecastMarch, names); !strings.Contains(got, "boss CommitOnly 1000/1250/1550/1550;") || !strings.Contains(got, "rep1 CommitOnly 200/200/200/500*") {
		t.Fatalf("boss reads their adjusted item as %s", got)
	}
	if got := forecastItems(f.readFixture, forecastMarch, names); !strings.Contains(got, "boss CommitOnly 1000/1250/1550/2000*") || strings.Count(got, "boss CommitOnly") != 1 {
		t.Fatalf("admin reads %s", got)
	}

	// Only its owner (or Modify All Data) changes an adjustment.
	code, body = team.top.do("PATCH", "sobjects/ForecastingAdjustment/"+first, `{"AdjustedAmount":"1.00"}`, false)
	wantREST(t, "change another manager's adjustment", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = team.rep2.do("DELETE", "sobjects/ForecastingAdjustment/"+first, "", false)
	wantREST(t, "delete an unreadable adjustment", code, body, 404, "NOT_FOUND")
	for _, fixed := range []string{`{"OwnerId":"` + team.top.user + `"}`, `{"ForecastOwnerId":"` + team.rep2.user + `"}`, `{"StartDate":"2031-06-01"}`, `{"ForecastingItemCategory":"BestCaseOnly"}`} {
		code, body = team.boss.do("PATCH", "sobjects/ForecastingAdjustment/"+first, fixed, false)
		wantREST(t, "change what an adjustment is of: "+fixed, code, body, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
	}
	code, body = team.boss.do("POST", "sobjects/ForecastingAdjustment", fmt.Sprintf(`{"OwnerId":%q,"ForecastOwnerId":%q,"StartDate":"2031-07-01","ForecastingItemCategory":"CommitOnly","AdjustedAmount":"1.00"}`, team.top.user, team.rep2.user), false)
	wantREST(t, "create an adjustment in another's name", code, body, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
	if code, body = team.boss.do("PATCH", "sobjects/ForecastingAdjustment/"+first, `{"AdjustedAmount":"300.00"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if code, body = f.do("DELETE", "sobjects/ForecastingAdjustment/"+first, "", false); code != 204 {
		t.Fatal(code, body)
	}
	if got := forecastItems(team.boss, forecastMarch, names); !strings.Contains(got, "rep1 CommitOnly 200/200/200/200;") {
		t.Fatalf("after deleting the adjustment: %s", got)
	}

	// Items follow the opportunities: a new owner moves the amount at once.
	if code, body = f.do("PATCH", "sobjects/Opportunity/"+pipeline, `{"OwnerId":"`+team.rep2.user+`"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if got := forecastItems(team.boss, forecastMarch, names); !strings.Contains(got, "rep2 PipelineOnly 100/100/100/100") || strings.Contains(got, "rep1 PipelineOnly") || !strings.Contains(got, "boss PipelineOnly 0/100/100/100") {
		t.Fatalf("after the owner change: %s", got)
	}

	// A type that is switched off has no items.
	kind := f.one("SELECT Id FROM ForecastingType WHERE DeveloperName = 'OpportunityRevenue'", "Id")
	code, body = team.boss.do("PATCH", "sobjects/ForecastingType/"+kind, `{"IsActive":false}`, false)
	wantREST(t, "standard user changes the type", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	if code, body = f.do("PATCH", "sobjects/ForecastingType/"+kind, `{"IsActive":false}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if got := forecastItems(f.readFixture, forecastMarch, names); got != "" {
		t.Fatalf("items of an inactive type: %s", got)
	}
	if code, body = f.do("PATCH", "sobjects/ForecastingType/"+kind, `{"IsActive":true}`, false); code != 204 {
		t.Fatal(code, body)
	}

	// The numbers are sums of opportunity amounts: without Read on Opportunity none is readable.
	if got := forecastItems(team.boss, forecastMarch, names); got == "" {
		t.Fatal("the boss reads no items before the permission goes")
	}
	amount := f.one("SELECT Id FROM FieldPermissions WHERE Field = 'Opportunity.Amount' AND ParentId IN (SELECT PermissionSetId FROM PermissionSetAssignment WHERE AssigneeId = '"+team.boss.user+"')", "Id")
	if code, body = f.do("DELETE", "sobjects/FieldPermissions/"+amount, "", false); code != 204 {
		t.Fatal(code, body)
	}
	if got := forecastItems(team.boss, forecastMarch, names); got != "" {
		t.Fatalf("items without Read on Opportunity.Amount: %s", got)
	}
	code, body = adjust(team.boss, team.rep2.user, "CommitOnly", "9.00")
	wantREST(t, "adjust without Read on Opportunity.Amount", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	grant := f.one("SELECT Id FROM ObjectPermissions WHERE SobjectType = 'Opportunity' AND ParentId IN (SELECT PermissionSetId FROM PermissionSetAssignment WHERE AssigneeId = '"+team.boss.user+"')", "Id")
	if code, body = f.do("DELETE", "sobjects/ObjectPermissions/"+grant, "", false); code != 204 {
		t.Fatal(code, body)
	}
	if got := forecastItems(team.boss, forecastMarch, names); got != "" {
		t.Fatalf("items without Read on Opportunity: %s", got)
	}
	if got := team.boss.rows("SELECT Id FROM ForecastingAdjustment"); len(got) != 0 {
		t.Fatalf("adjustments without Read on Opportunity: %v", got)
	}
	code, body = adjust(team.boss, team.rep2.user, "CommitOnly", "9.00")
	wantREST(t, "adjust without Read on Opportunity", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	if got := team.boss.rows("SELECT Id FROM Period WHERE StartDate = 2031-03-01"); len(got) != 1 {
		t.Fatalf("periods %v", got)
	}
}

// D81-05, D81-07: quotas are per user and month, written with a setup
// permission and read by the owner and those above.
func TestForecastQuotasAndPeriods(t *testing.T) {
	f := newWriteFixture(t)
	team := newForecastTeam(t, f)
	quota := f.created("ForecastingQuota", fmt.Sprintf(`{"QuotaOwnerId":%q,"StartDate":"2031-03-15","QuotaAmount":"300.00"}`, team.rep1.user))
	code, body := f.do("POST", "sobjects/ForecastingQuota", fmt.Sprintf(`{"QuotaOwnerId":%q,"StartDate":"2031-03-01","QuotaAmount":"1.00"}`, team.rep1.user), false)
	wantREST(t, "second quota of a month", code, body, 400, "DUPLICATE_VALUE")
	code, body = team.boss.do("POST", "sobjects/ForecastingQuota", fmt.Sprintf(`{"QuotaOwnerId":%q,"StartDate":"2031-04-01","QuotaAmount":"1.00"}`, team.rep1.user), false)
	wantREST(t, "standard user sets a quota", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	for who, want := range map[string]int{"rep1": 1, "boss": 1, "top": 1, "rep2": 0, "out": 0} {
		as := map[string]readFixture{"rep1": team.rep1, "boss": team.boss, "top": team.top, "rep2": team.rep2, "out": team.outsider}[who]
		got := as.rows("SELECT Id, StartDate, PeriodId, QuotaAmount, Period.EndDate, QuotaOwner.Username FROM ForecastingQuota")
		if len(got) != want {
			t.Fatalf("%s reads %d quotas", who, len(got))
		}
		if want == 1 {
			if q := got[0].(map[string]any); q["Id"] != quota || q["StartDate"] != "2031-03-01" || q["PeriodId"] != forecastMarch || fmt.Sprint(q["QuotaAmount"]) != "300" || q["Period"].(map[string]any)["EndDate"] != "2031-03-31" {
				t.Fatalf("quota %v", q)
			}
		}
	}
	if code, body = f.do("PATCH", "sobjects/ForecastingQuota/"+quota, `{"QuotaAmount":"450.00","StartDate":"2031-04-30"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if got := f.one("SELECT PeriodId FROM ForecastingQuota WHERE Id = '"+quota+"'", "PeriodId"); got != forecastApril {
		t.Fatalf("moved quota period %s", got)
	}
	periods := team.outsider.rows("SELECT Id, Type, StartDate, EndDate, Number, FullyQualifiedLabel FROM Period WHERE StartDate = 2031-01-01 ORDER BY Type")
	var got []string
	for _, r := range periods {
		p := r.(map[string]any)
		got = append(got, fmt.Sprintf("%s %s %s %v %s", p["Type"], p["Id"], p["EndDate"], p["Number"], p["FullyQualifiedLabel"]))
	}
	if want := "Month 026000000203101AAA 2031-01-31 1 January FY 2031; Quarter 026000000q20311AAA 2031-03-31 1 Q1 FY 2031; Year 0260000000y2031AAA 2031-12-31 <nil> FY 2031"; strings.Join(got, "; ") != want {
		t.Fatalf("periods %s", strings.Join(got, "; "))
	}
	if code, body = f.do("DELETE", "sobjects/ForecastingQuota/"+quota, "", false); code != 204 {
		t.Fatal(code, body)
	}
}
