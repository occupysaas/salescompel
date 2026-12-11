package platform

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"salescompel/internal/metadata"
	"strings"
	"testing"
	"time"
)

func listViewIDs(out map[string]any) []string {
	ids := []string{}
	for _, r := range out["records"].([]any) {
		for _, c := range r.(map[string]any)["columns"].([]any) {
			cell := c.(map[string]any)
			if cell["fieldNameOrPath"] == "Id" {
				ids = append(ids, cell["value"].(string))
			}
		}
	}
	return ids
}
func TestListViewResultsSecurity(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("list-security", "Standard User")
	setOWD(t, f, "Account", "None")
	p, e := f.s.Authenticate(context.Background(), user.token)
	if e != nil {
		t.Fatal(e)
	}
	visible := mustCreate(t, f, p.User, "Account", map[string]any{"Name": "Visible", "Phone": "secretphone"})
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Hidden", "Phone": "secretphone"})
	id := lvCreate(t, f.readFixture, "Account", "Everyone")
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+id, map[string]any{"columns": []string{"Name", "Phone"}}, 204)
	_, e = f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Account.Phone'`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.s.pool.Exec(context.Background(), `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	query := lvRequest(t, user, "GET", "candidate/sobjects/Account/listviews/"+id+"/soql", nil, 200).(map[string]any)["query"].(string)
	direct := lvRequest(t, user, "GET", "query?q="+url.QueryEscape(query), nil, 200).(map[string]any)
	result := lvRequest(t, user, "GET", "sobjects/Account/listviews/"+id+"/results", nil, 200).(map[string]any)
	if !reflect.DeepEqual(listViewIDs(result), []string{visible}) || len(direct["records"].([]any)) != 1 {
		t.Fatal(direct, result)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "Phone") || strings.Contains(string(raw), "secretphone") {
		t.Fatal(string(raw))
	}
	// Other tenants cannot resolve even a known view ID.
	other := newWriteFixture(t)
	lvRequest(t, other.readFixture, "GET", "sobjects/Account/listviews/"+id, nil, 404)
}
func TestListViewRecentOrdering(t *testing.T) {
	f := newWriteFixture(t)
	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "A first alphabetically"})
	z := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Z newest"})
	forgetViews(t, f.readFixture)
	rows := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)["listviews"].([]any)
	var id string
	for _, r := range rows {
		v := r.(map[string]any)
		if v["developerName"] == "RecentlyViewedAccounts" {
			id = v["id"].(string)
		}
	}
	base := "sobjects/Account/listviews/" + id
	out := lvRequest(t, f.readFixture, "GET", base+"/results", nil, 200).(map[string]any)
	if len(listViewIDs(out)) != 0 {
		t.Fatal(out)
	}
	var objectID string
	if e := f.s.pool.QueryRow(context.Background(), `SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'`, f.tenant).Scan(&objectID); e != nil {
		t.Fatal(e)
	}
	for i, record := range []string{a, z} {
		_, e := f.s.pool.Exec(context.Background(), `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at) VALUES($1,$2,$3,$4,$5)`, f.tenant, f.user, objectID, record, time.Date(2026, 12, 3, 0, i, 0, 0, time.UTC))
		if e != nil {
			t.Fatal(e)
		}
	}
	out = lvRequest(t, f.readFixture, "GET", base+"/results?limit=1&offset=1", nil, 200).(map[string]any)
	if !reflect.DeepEqual(listViewIDs(out), []string{a}) {
		t.Fatal(out)
	}
	out = lvRequest(t, f.readFixture, "GET", base+"/results", nil, 200).(map[string]any)
	if !reflect.DeepEqual(listViewIDs(out), []string{z, a}) {
		t.Fatal(out)
	}
	compiled := lvRequest(t, f.readFixture, "GET", "candidate/"+base+"/soql", nil, 200).(map[string]any)
	recent := []string{}
	values, ok := compiled["recentIds"].([]any)
	if !ok {
		t.Fatal("missing recentIds", compiled)
	}
	for _, value := range values {
		recent = append(recent, value.(string))
	}
	if !reflect.DeepEqual(listViewIDs(out), recent) {
		t.Fatal(out, compiled)
	}
	lvRequest(t, f.readFixture, "PATCH", "candidate/"+base, map[string]any{"sortField": "Id", "sortDirection": "DESC"}, 204)
	desc := lvRequest(t, f.readFixture, "GET", base+"/describe", nil, 200).(map[string]any)
	if desc["scope"] != "mru" || !strings.Contains(desc["query"].(string), "Id IN (") {
		t.Fatal(desc)
	}
	// D42-05 records Name ascending for observed mru describe, independent of saved sort.
	order := desc["orderBy"].([]any)[0].(map[string]any)
	if order["fieldNameOrPath"] != "Name" || order["sortDirection"] != "ascending" {
		t.Fatal(desc)
	}
	user := f.newUser("recent-independent", "Standard User")
	out = lvRequest(t, user, "GET", base+"/results", nil, 200).(map[string]any)
	if len(listViewIDs(out)) != 0 {
		t.Fatal(out)
	}
}
func TestListViewDateTimeWire(t *testing.T) {
	f := metadata.Field{Type: "datetime"}
	if got := listViewValue(f, "2026-12-03T08:00:16.000Z"); got != "Thu Dec 03 08:00:16 GMT 2026" {
		t.Fatal(got)
	}
}
