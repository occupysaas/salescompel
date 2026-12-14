package platform

import (
	"reflect"
	"testing"
)

func rowNames(rows []any) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.(map[string]any)["Name"].(string))
	}
	return out
}

// Creating or changing a record counts as viewing it (D58-03), so it joins
// the user's recent items and gets a LastViewedDate without FOR VIEW.
func TestCreateAndUpdateRecordViews(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("touch-user", "Standard User")
	code, body := user.do("POST", "sobjects/Account", `{"Name":"Touched first"}`, false)
	if code != 201 {
		t.Fatal(code, body)
	}
	first := body.(map[string]any)["id"].(string)
	code, body = user.do("POST", "sobjects/Account", `{"Name":"Touched second"}`, false)
	if code != 201 {
		t.Fatal(code, body)
	}
	second := body.(map[string]any)["id"].(string)
	if ids := recentIDs(t, user, ""); !reflect.DeepEqual(ids, []string{second, first}) {
		t.Fatal(ids)
	}
	if code, body = user.do("PATCH", "sobjects/Account/"+first, `{"Phone":"555-0100"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if ids := recentIDs(t, user, ""); !reflect.DeepEqual(ids, []string{first, second}) {
		t.Fatal(ids)
	}
	// The fixture's own user created nothing here and sees none of it.
	rows := viewQuery(t, f.readFixture, "SELECT Name, LastViewedDate FROM Account WHERE Id = '"+first+"'")["records"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["LastViewedDate"] != nil {
		t.Fatal(rows)
	}
}

// LastViewedDate and LastReferencedDate are per user, filterable and
// sortable, in SOQL, REST retrieve and describe (D58-02).
func TestLastViewedDateFields(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("dates-user", "Standard User")
	seen := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Dates seen"})
	later := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Dates later"})
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Dates unseen"})
	for _, id := range []string{seen, later} {
		viewQuery(t, user, "SELECT Id FROM Account WHERE Id = '"+id+"' FOR VIEW")
	}
	rows := viewQuery(t, user, "SELECT Name, LastViewedDate, LastReferencedDate FROM Account WHERE Name LIKE 'Dates%' AND LastViewedDate != null ORDER BY LastViewedDate DESC")["records"].([]any)
	if !reflect.DeepEqual(rowNames(rows), []string{"Dates later", "Dates seen"}) {
		t.Fatal(rows)
	}
	for _, r := range rows {
		m := r.(map[string]any)
		viewed, _ := m["LastViewedDate"].(string)
		if len(viewed) != len("2026-01-02T03:04:05.000+0000") || m["LastReferencedDate"] != viewed {
			t.Fatal(m)
		}
	}
	rows = viewQuery(t, user, "SELECT Name FROM Account WHERE Name LIKE 'Dates%' AND LastViewedDate = null")["records"].([]any)
	if !reflect.DeepEqual(rowNames(rows), []string{"Dates unseen"}) {
		t.Fatal(rows)
	}
	rows = viewQuery(t, user, "SELECT Name FROM Account WHERE Name LIKE 'Dates%' AND LastViewedDate = TODAY ORDER BY Name")["records"].([]any)
	if !reflect.DeepEqual(rowNames(rows), []string{"Dates later", "Dates seen"}) {
		t.Fatal(rows)
	}
	// A parent path and a child subquery read the dates of their own rows.
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Dates contact", "AccountId": seen})
	rows = viewQuery(t, user, "SELECT Account.LastViewedDate, LastViewedDate FROM Contact WHERE Id = '"+contact+"'")["records"].([]any)
	m := rows[0].(map[string]any)
	if m["LastViewedDate"] != nil || m["Account"].(map[string]any)["LastViewedDate"] == nil {
		t.Fatal(m)
	}
	rows = viewQuery(t, user, "SELECT Id, (SELECT LastViewedDate FROM Contacts) FROM Account WHERE Id = '"+seen+"'")["records"].([]any)
	if rows[0].(map[string]any)["Contacts"].(map[string]any)["records"].([]any)[0].(map[string]any)["LastViewedDate"] != nil {
		t.Fatal(rows)
	}
	code, body := user.do("GET", "sobjects/Account/"+seen, "", false)
	if code != 200 || body.(map[string]any)["LastViewedDate"] == nil || body.(map[string]any)["LastReferencedDate"] == nil {
		t.Fatal(code, body)
	}
	code, body = user.do("GET", "sobjects/Account/describe", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	found := 0
	for _, x := range body.(map[string]any)["fields"].([]any) {
		d := x.(map[string]any)
		if d["name"] == "LastViewedDate" || d["name"] == "LastReferencedDate" {
			found++
			if d["type"] != "datetime" || d["nillable"] != true || d["createable"] != false || d["updateable"] != false || d["filterable"] != true || d["sortable"] != true {
				t.Fatal(d)
			}
		}
	}
	if found != 2 {
		t.Fatalf("describe has %d view date fields", found)
	}
	// The dates can't be written.
	if code, body = user.do("PATCH", "sobjects/Account/"+seen, `{"LastViewedDate":"2026-01-01T00:00:00.000+0000"}`, false); code != 400 {
		t.Fatal(code, body)
	}
	// An object that is not searchable has neither field.
	if code, body = user.do("GET", "query?q=SELECT+LastViewedDate+FROM+OpportunityContactRole", "", false); code != 400 {
		t.Fatal(code, body)
	}
}

// RecentlyViewed lists the running user's recent records across objects,
// and only those the user can still read (D58-04).
func TestRecentlyViewedObject(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("rv-user", "Standard User")
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "RV account"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"FirstName": "Ada", "LastName": "RV contact", "Email": "ada@example.com", "AccountId": account})
	if rows := viewQuery(t, user, "SELECT Id FROM RecentlyViewed")["records"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	viewQuery(t, user, "SELECT Id FROM Account WHERE Id = '"+account+"' FOR VIEW")
	viewQuery(t, user, "SELECT Id FROM Contact WHERE Id = '"+contact+"' FOR VIEW")
	rows := viewQuery(t, user, "SELECT Id, Name, Type, FirstName, LastName, Email, LastViewedDate FROM RecentlyViewed WHERE LastViewedDate != null ORDER BY LastViewedDate DESC")["records"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	c, a := rows[0].(map[string]any), rows[1].(map[string]any)
	if c["Id"] != contact || c["Name"] != "Ada RV contact" || c["Type"] != "Contact" || c["FirstName"] != "Ada" || c["LastName"] != "RV contact" || c["Email"] != "ada@example.com" || c["LastViewedDate"] == nil {
		t.Fatal(c)
	}
	if a["Id"] != account || a["Name"] != "RV account" || a["Type"] != "Account" || a["FirstName"] != nil || a["Email"] != nil {
		t.Fatal(a)
	}
	if c["attributes"].(map[string]any)["type"] != "RecentlyViewed" {
		t.Fatal(c)
	}
	rows = viewQuery(t, user, "SELECT Name FROM RecentlyViewed WHERE Type IN ('Account') ORDER BY LastViewedDate DESC LIMIT 5")["records"].([]any)
	if !reflect.DeepEqual(rowNames(rows), []string{"RV account"}) {
		t.Fatal(rows)
	}
	if got := viewQuery(t, user, "SELECT COUNT() FROM RecentlyViewed")["totalSize"]; got != float64(2) {
		t.Fatal(got)
	}
	// Another user's list is their own.
	other := f.newUser("rv-other", "Standard User")
	if rows = viewQuery(t, other, "SELECT Id FROM RecentlyViewed")["records"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	// A deleted record leaves the list.
	if err := deleteAs(t, f, f.user, "Contact", contact); err != nil {
		t.Fatal(err)
	}
	rows = viewQuery(t, user, "SELECT Name FROM RecentlyViewed")["records"].([]any)
	if !reflect.DeepEqual(rowNames(rows), []string{"RV account"}) {
		t.Fatal(rows)
	}
	// It can be described and is read-only.
	code, body := user.do("GET", "sobjects/RecentlyViewed/describe", "", false)
	if code != 200 || body.(map[string]any)["queryable"] != true || body.(map[string]any)["createable"] != false {
		t.Fatal(code, body)
	}
	if code, body = user.do("POST", "sobjects/RecentlyViewed", `{"Name":"x"}`, false); code < 400 {
		t.Fatal(code, body)
	}
}

// GET listviews/recent lists the list views the user opened, newest first
// (D58-06).
func TestRecentListViews(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("lv-user", "Standard User")
	recent := func(who readFixture) []string {
		t.Helper()
		body := lvRequest(t, who, "GET", "sobjects/Account/listviews/recent", nil, 200).(map[string]any)
		if body["done"] != true || body["sobjectType"] != "Account" || body["nextRecordsUrl"] != nil {
			t.Fatal(body)
		}
		out := []string{}
		for _, v := range body["listviews"].([]any) {
			out = append(out, v.(map[string]any)["developerName"].(string))
		}
		if body["size"] != float64(len(out)) {
			t.Fatal(body)
		}
		return out
	}
	if got := recent(user); len(got) != 0 {
		t.Fatal(got)
	}
	ids := map[string]string{}
	for _, v := range lvRequest(t, user, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)["listviews"].([]any) {
		m := v.(map[string]any)
		ids[m["developerName"].(string)] = m["id"].(string)
	}
	lvRequest(t, user, "GET", "sobjects/Account/listviews/"+ids["AllAccounts"]+"/results", nil, 200)
	lvRequest(t, user, "GET", "sobjects/Account/listviews/"+ids["MyAccounts"]+"/describe", nil, 200)
	if got := recent(user); !reflect.DeepEqual(got, []string{"MyAccounts", "AllAccounts"}) {
		t.Fatal(got)
	}
	lvRequest(t, user, "GET", "candidate/sobjects/Account/listviews/"+ids["AllAccounts"]+"/soql", nil, 200)
	if got := recent(user); !reflect.DeepEqual(got, []string{"AllAccounts", "MyAccounts"}) {
		t.Fatal(got)
	}
	// Reading the collection or one entry is not opening it.
	lvRequest(t, user, "GET", "sobjects/Account/listviews/"+ids["RecentlyViewedAccounts"], nil, 200)
	if got := recent(user); len(got) != 2 {
		t.Fatal(got)
	}
	if got := recent(f.readFixture); len(got) != 0 {
		t.Fatal(got)
	}
	if got := lvRequest(t, user, "GET", "sobjects/Contact/listviews/recent", nil, 200).(map[string]any)["size"]; got != float64(0) {
		t.Fatal(got)
	}
	lvRequest(t, user, "POST", "sobjects/Account/listviews/recent", nil, 405)
}
