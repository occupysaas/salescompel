package platform

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func TestListViewUnreadableStoredSortFallback(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "PrivateSort__c", Label: "Private Sort", Type: "Text", Length: 80})
	if e != nil {
		t.Fatal(e)
	}
	user := f.newUser("sort-fallback", "Standard User")
	id := lvCreate(t, f.readFixture, "Account", "Everyone")
	base := "candidate/sobjects/Account/listviews/" + id
	lvRequest(t, f.readFixture, "PATCH", base, map[string]any{"columns": []string{"Phone", "Name", field.Name}, "sortField": field.Name, "sortDirection": "DESC"}, 204)
	_, e = f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field=$2`, f.tenant, "Account."+field.Name)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.s.pool.Exec(ctx, `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	for _, cols := range [][]string{{"Phone", "Name", field.Name}, {field.Name}} {
		lvRequest(t, f.readFixture, "PATCH", base, map[string]any{"columns": cols}, 204)
		definition := lvRequest(t, user, "GET", base, nil, 200).(map[string]any)
		sort := definition["sortField"].(string)
		if sort != "Phone" && sort != "Id" || definition["sortDirection"] != "ASC" {
			t.Fatal(definition)
		}
		query := lvRequest(t, user, "GET", base+"/soql", nil, 200).(map[string]any)["query"].(string)
		desc := lvRequest(t, user, "GET", "sobjects/Account/listviews/"+id+"/describe", nil, 200).(map[string]any)
		result := lvRequest(t, user, "GET", "sobjects/Account/listviews/"+id+"/results", nil, 200).(map[string]any)
		order := desc["orderBy"].([]any)[0].(map[string]any)
		if desc["query"] != query || order["fieldNameOrPath"] != sort || order["sortDirection"] != "ascending" || !strings.Contains(query, "ORDER BY "+sort+" ASC NULLS FIRST") {
			t.Fatal(definition, desc, query)
		}
		raw, _ := json.Marshal(result)
		if strings.Contains(string(raw), field.Name) {
			t.Fatal(result)
		}
		out := lvRequest(t, user, "GET", base+"/soql?sort="+field.Name, nil, 400).([]any)[0].(map[string]any)
		if out["errorCode"] != "INVALID_FIELD" || out["message"] != "Field is unavailable" {
			t.Fatal(out)
		}
		// A direction-only request still uses the stored-sort fallback.
		lvRequest(t, user, "GET", base+"/soql?direction=DESC", nil, 200)
	}
}
func TestListViewServerOwnedBuiltinNames(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	for _, tc := range []struct{ name, plural string }{{"Cafe__c", "Café Items & More"}, {"LongLabel__c", strings.Repeat("Long", 20)}} {
		o, e := metadata.CreateObject(ctx, f.s.pool, f.tenant, metadata.ObjectInput{Name: tc.name, Label: "Items", PluralLabel: tc.plural})
		if e != nil {
			t.Fatal(e)
		}
		base := "sobjects/" + o.Name + "/listviews"
		entries := lvRequest(t, f.readFixture, "GET", base, nil, 200).(map[string]any)["listviews"].([]any)
		if len(entries) != 3 {
			t.Fatal(entries)
		}
		for _, raw := range entries {
			v := raw.(map[string]any)
			id := v["id"].(string)
			lvRequest(t, f.readFixture, "PATCH", "candidate/"+base+"/"+id, map[string]any{"columns": []string{"Name"}}, 204)
		}
		// A plural-label change must not conflict with the existing deterministic ID.
		if _, e = f.s.pool.Exec(ctx, `UPDATE sc_catalog.objects SET plural_label='Renamed Items' WHERE tenant_id=$1 AND id=$2`, f.tenant, o.ID); e != nil {
			t.Fatal(e)
		}
		if e = f.s.BackfillSearch(ctx, nil); e != nil {
			t.Fatal(e)
		}
		again := lvRequest(t, f.readFixture, "GET", base, nil, 200).(map[string]any)["listviews"].([]any)
		if !reflect.DeepEqual(entries, again) {
			t.Fatal(entries, again)
		}
	}
}
