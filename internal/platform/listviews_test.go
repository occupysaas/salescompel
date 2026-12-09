package platform

import (
	"context"
	"encoding/json"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func lvRequest(t *testing.T, f readFixture, verb, path string, v any, status int) any {
	t.Helper()
	data := ""
	if v != nil {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		data = string(b)
	}
	code, out := f.do(verb, path, data, false)
	if code != status {
		t.Fatalf("%s %s: %d %v", verb, path, code, out)
	}
	return out
}
func lvCreate(t *testing.T, f readFixture, object, visibility string) string {
	t.Helper()
	return lvRequest(t, f, "POST", "candidate/sobjects/"+object+"/listviews", map[string]any{"developerName": "Saved" + visibility, "label": "Saved", "columns": []string{"Name"}, "sortField": "Name", "sortDirection": "ASC", "visibility": visibility, "filterScope": "Everything"}, 201).(map[string]any)["id"].(string)
}
func TestListViewREST(t *testing.T) {
	f := newWriteFixture(t)
	base := "sobjects/Account/listviews"
	collection := lvRequest(t, f.readFixture, "GET", base, nil, 200).(map[string]any)
	if collection["size"] != float64(3) || collection["done"] != true || collection["nextRecordsUrl"] != nil || collection["sobjectType"] != "Account" {
		t.Fatal(collection)
	}
	var id string
	for _, v := range collection["listviews"].([]any) {
		entry := v.(map[string]any)
		if entry["developerName"] == "AllAccounts" {
			id = entry["id"].(string)
			if len(id) != 18 || !strings.HasPrefix(id, "00B") {
				t.Fatal(entry)
			}
		}
	}
	if id == "" {
		t.Fatal(collection)
	}
	entry := lvRequest(t, f.readFixture, "GET", base+"/"+id[:15], nil, 200).(map[string]any)
	if entry["id"] != id || entry["soqlCompatible"] != true || entry["describeUrl"] != apiBase+base+"/"+id+"/describe" {
		t.Fatal(entry)
	}
	desc := lvRequest(t, f.readFixture, "GET", base+"/"+id+"/describe", nil, 200).(map[string]any)
	if desc["id"] != id[:15] || desc["scope"] != "everything" || desc["relatedEntityId"] != nil {
		t.Fatal(desc)
	}
	cols := desc["columns"].([]any)
	if len(cols) < 4 {
		t.Fatal(cols)
	}
	tail := cols[len(cols)-4:]
	for i, name := range []string{"Id", "CreatedDate", "LastModifiedDate", "SystemModstamp"} {
		c := tail[i].(map[string]any)
		if c["fieldNameOrPath"] != name || c["hidden"] != true {
			t.Fatal(cols)
		}
		if name != "Id" && (c["type"] != "datetime" || c["ascendingLabel"] != "Newest to Oldest" || c["descendingLabel"] != "Oldest to Newest") {
			t.Fatal(c)
		}
	}
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "List view test"})
	for _, tc := range []struct {
		suffix string
		size   float64
	}{{"?limit=0", 0}, {"?limit=2001", 2}, {"?offset=1", 1}, {"", 2}} {
		out := lvRequest(t, f.readFixture, "GET", base+"/"+id+"/results"+tc.suffix, nil, 200).(map[string]any)
		if out["size"] != tc.size || out["id"] != id[:15] || out["records"] == nil {
			t.Fatal(out)
		}
	}
	for _, offset := range []string{"-1", "2001"} {
		out := lvRequest(t, f.readFixture, "GET", base+"/"+id+"/results?offset="+offset, nil, 400)
		if out.([]any)[0].(map[string]any)["errorCode"] != "NUMBER_OUTSIDE_VALID_RANGE" {
			t.Fatal(out)
		}
	}
	custom, e := metadata.CreateObject(context.Background(), f.s.pool, f.tenant, metadata.ObjectInput{Name: "Widget__c", Label: "Widget", PluralLabel: "Widgets"})
	if e != nil {
		t.Fatal(e)
	}
	out := lvRequest(t, f.readFixture, "GET", "sobjects/"+custom.Name+"/listviews", nil, 200).(map[string]any)
	if out["size"] != float64(3) {
		t.Fatal(out)
	}
	user := f.newUser("list-reader", "Standard User")
	out = lvRequest(t, user, "GET", base, nil, 200).(map[string]any)
	if out["size"] != float64(3) {
		t.Fatal(out)
	}
}
func TestListViewPermissions(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("view-owner", "Standard User")
	other := f.newUser("view-other", "Standard User")
	id := lvCreate(t, user, "Account", "Private")
	path := "candidate/sobjects/Account/listviews/" + id
	lvRequest(t, other, "GET", "sobjects/Account/listviews/"+id, nil, 404)
	lvRequest(t, user, "PATCH", path, map[string]any{"visibility": "Everyone"}, 403)
	lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"visibility": "Everyone"}, 404) // private belongs to owner
	shared := lvCreate(t, f.readFixture, "Account", "Everyone")
	lvRequest(t, user, "PATCH", "candidate/sobjects/Account/listviews/"+shared, map[string]any{"label": "Rename"}, 403)
	rows := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)["listviews"].([]any)
	for _, r := range rows {
		v := r.(map[string]any)
		if v["developerName"] != "AllAccounts" {
			continue
		}
		p := "candidate/sobjects/Account/listviews/" + v["id"].(string)
		lvRequest(t, f.readFixture, "DELETE", p, nil, 403)
		lvRequest(t, f.readFixture, "PATCH", p, map[string]any{"label": "Rename"}, 403)
		lvRequest(t, f.readFixture, "PATCH", p, map[string]any{"columns": []string{"Name", "Phone"}}, 204)
	}
	lvRequest(t, user, "DELETE", path, nil, 204)
}
func TestListViewUnreadableFilterField(t *testing.T) {
	f := newWriteFixture(t)
	id := lvCreate(t, f.readFixture, "Opportunity", "Everyone")
	path := "candidate/sobjects/Opportunity/listviews/" + id
	lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"filters": []map[string]string{{"field": "Amount", "operation": "greaterThan", "value": "978123"}}}, 204)
	user := f.newUser("filter-reader", "Standard User")
	_, e := f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Opportunity.Amount'`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.s.pool.Exec(context.Background(), `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"sobjects/Opportunity/listviews/" + id + "/results", path + "/soql"} {
		out := lvRequest(t, user, "GET", p, nil, 400)
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), "978123") {
			t.Fatal(out)
		}
	}
}
func TestListViewBuiltinsUpgrade(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	if _, e := f.s.pool.Exec(ctx, `DELETE FROM sc_ui.list_views WHERE tenant_id=$1`, f.tenant); e != nil {
		t.Fatal(e)
	}
	// Exercise the upgrade even when the earlier search pass already completed.
	if _, e := f.s.pool.Exec(ctx, `INSERT INTO sc_search.backfill(tenant_id,completed_at) VALUES($1,now()) ON CONFLICT DO NOTHING`, f.tenant); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := f.s.BackfillSearch(ctx, nil); e != nil {
			t.Fatal(e)
		}
	}
	out := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)
	if out["size"] != float64(3) {
		t.Fatal(out)
	}
}

func TestListViewBuiltinNamesAndEdits(t *testing.T) {
	f := newWriteFixture(t)
	for _, tc := range []struct{ object, plural string }{{"Account", "Accounts"}, {"Contact", "Contacts"}, {"Opportunity", "Opportunities"}} {
		result := lvRequest(t, f.readFixture, "GET", "sobjects/"+tc.object+"/listviews", nil, 200).(map[string]any)
		seen := map[string]bool{}
		for _, entry := range result["listviews"].([]any) {
			v := entry.(map[string]any)
			name := v["developerName"].(string)
			seen[name] = true
			if name == "My"+tc.plural {
				d := lvRequest(t, f.readFixture, "GET", "sobjects/"+tc.object+"/listviews/"+v["id"].(string)+"/describe", nil, 200).(map[string]any)
				if d["scope"] != "mine" || !strings.Contains(d["query"].(string), "OwnerId = '"+f.user+"'") {
					t.Fatal(d)
				}
			}
		}
		for _, prefix := range []string{"All", "My", "RecentlyViewed"} {
			if !seen[prefix+tc.plural] {
				t.Fatal(seen)
			}
		}
	}
	lvRequest(t, f.readFixture, "GET", "sobjects/User/listviews", nil, 404)
	id := lvCreate(t, f.readFixture, "Account", "Private")
	path := "candidate/sobjects/Account/listviews/" + id
	lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"visibility": "Everyone"}, 204)
	lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"visibility": "Private", "sortDirection": "DESC"}, 204)
	desc := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews/"+id+"/describe", nil, 200).(map[string]any)
	order := desc["orderBy"].([]any)[0].(map[string]any)
	if order["nullsPosition"] != "last" || order["sortDirection"] != "descending" {
		t.Fatal(desc)
	}
	lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"filters": []map[string]string{{"field": "Name", "operation": "contains", "value": "O'Brien"}}}, 204)
	desc = lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews/"+id+"/describe", nil, 200).(map[string]any)
	where := desc["whereCondition"].(map[string]any)
	if where["field"] != "Name" || where["operator"] != "contains" {
		t.Fatal(desc)
	}
	query := lvRequest(t, f.readFixture, "GET", path+"/soql?sort=Id&direction=ASC", nil, 200).(map[string]any)["query"].(string)
	if !strings.Contains(query, "ORDER BY Id ASC NULLS FIRST") {
		t.Fatal(query)
	}
	// Invalid values are reported using only the filter index.
	out := lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"filters": []map[string]string{{"field": "Name", "operation": "includes", "value": "sensitive-value"}}}, 400)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "sensitive-value") {
		t.Fatal(out)
	}
}
