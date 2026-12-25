package platform

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// TestHomePageQueries runs the web app's home page queries, which
// web/test/home-queries.test.ts keeps equal to this file, as a Standard User
// in one batch per page, and checks the numbers they give.
func TestHomePageQueries(t *testing.T) {
	raw, err := os.ReadFile("testdata/home/queries.json")
	if err != nil {
		t.Fatal(err)
	}
	var pages map[string]map[string]string
	if err := json.Unmarshal(raw, &pages); err != nil {
		t.Fatal(err)
	}
	f := newWriteFixture(t)
	setOWD(t, f, "Opportunity", "None")
	setOWD(t, f, "Lead", "Read")
	u := f.newUser("home-page", "Standard User")
	// The person's day: CloseDate has no time, and their month is what counts.
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	if code, out := f.do("PATCH", "sobjects/User/"+u.user, `{"TimeZoneSidKey":"America/Los_Angeles"}`, false); code != 204 {
		t.Fatal(code, out)
	}
	now := time.Now().In(zone)
	today := now.Format("2006-01-02")
	deal := func(who readFixture, name, stage, amount, date string) {
		who.created("Opportunity", fmt.Sprintf(`{"Name":%q,"StageName":%q,"Amount":%s,"CloseDate":%q}`, name, stage, amount, date))
	}
	deal(u, "Open A", "Prospecting", "100", today)
	deal(u, "Open B", "Prospecting", "50.5", now.AddDate(1, 0, 0).Format("2006-01-02"))
	deal(u, "Won A", "Closed Won", "30", today)
	deal(u, "Won B", "Closed Won", "12", time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -5, 0).Format("2006-01-02"))
	deal(u, "Too old", "Closed Won", "999", time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -5, -1).Format("2006-01-02"))
	deal(f.readFixture, "Hidden by sharing", "Prospecting", "7000", today)
	u.created("Lead", `{"LastName":"One","Company":"C","LeadSource":"Web"}`)
	u.created("Lead", `{"LastName":"Two","Company":"C","LeadSource":"Web"}`)
	f.created("Lead", `{"LastName":"Three","Company":"C"}`)
	u.created("Task", `{"Subject":"Due","ActivityDate":"`+today+`"}`)
	u.created("Task", `{"Subject":"Later","ActivityDate":"`+now.AddDate(0, 0, 3).Format("2006-01-02")+`"}`)

	run := func(page string) map[string][]any {
		t.Helper()
		var keys, subs []string
		for key, soql := range pages[page] {
			soql = strings.ReplaceAll(soql, "005000000000001AAA", u.user)
			sub, _ := json.Marshal(map[string]string{"method": "GET", "url": "v65.0/query?q=" + url.QueryEscape(soql)})
			keys, subs = append(keys, key), append(subs, string(sub))
		}
		code, out := u.do("POST", "composite/batch", batchJSON(subs...), false)
		if code != 200 {
			t.Fatal(page, code, out)
		}
		rows := map[string][]any{}
		for i, r := range out.(map[string]any)["results"].([]any) {
			part := r.(map[string]any)
			if keys[i] == "dealsWithCurrency" { // one currency: there is no CurrencyIsoCode
				if part["statusCode"] != float64(400) || part["result"].([]any)[0].(map[string]any)["errorCode"] != "INVALID_FIELD" {
					t.Error(page, keys[i], part)
				}
				continue
			}
			if part["statusCode"] != float64(200) {
				t.Error(page, keys[i], pages[page][keys[i]], part)
				continue
			}
			rows[keys[i]] = part["result"].(map[string]any)["records"].([]any)
		}
		return rows
	}
	field := func(rows []any, i int, name string) any {
		if i >= len(rows) {
			return "no row"
		}
		return rows[i].(map[string]any)[name]
	}
	want := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	for _, scope := range []string{"mine", "all"} {
		sales := run("sales/" + scope)
		want("main currency", field(sales["currency"], 0, "DefaultCurrencyIsoCode"), "USD")
		want("pipeline count", field(sales["pipeline"], 0, "n"), 2)
		want("pipeline total", field(sales["pipeline"], 0, "total"), 150.5)
		want("closing total", field(sales["closing"], 0, "total"), 100)
		want("won total", field(sales["won"], 0, "total"), 30)
		want("stages by name", field(sales["byStage"], 0, "StageName"), "Prospecting")
		want("deals listed", len(sales["deals"]), 1)
		want("tasks due", len(sales["tasks"]), 1)
		want("task", field(sales["tasks"], 0, "Subject"), "Due")
		if len(sales["stages"]) == 0 {
			t.Error("no stages")
		}
		sum := 0.0
		for i := range sales["wonByMonth"] {
			sum += field(sales["wonByMonth"], i, "total").(float64)
		}
		want("won in six months", sum, 42)
		want("months with a win", len(sales["wonByMonth"]), 2)
	}
	want("my new leads", field(run("home/mine")["newLeads"], 0, "n"), 2)
	want("all new leads", field(run("home/all")["newLeads"], 0, "n"), 3)
	marketing := run("marketing/all")
	want("sources", len(marketing["leadSources"]), 2)
	want("this week", field(marketing["week0"], 0, "n"), 3)
	want("a week ago", field(marketing["week1"], 0, "n"), 0)
	want("open leads", field(marketing["openLeads"], 0, "n"), 3)
	run("service/mine")
}
