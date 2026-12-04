package platform

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func TestCandidateListViewDefinitionFLS(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "ViewSecret__c", Label: "View Secret", Type: "Text", Length: 80})
	if e != nil {
		t.Fatal(e)
	}
	user := f.newUser("definition-fls", "Standard User")
	private := lvCreate(t, user, "Account", "Private")
	shared := lvCreate(t, f.readFixture, "Account", "Everyone")
	base := "candidate/sobjects/Account/listviews"
	lvRequest(t, f.readFixture, "PATCH", base+"/"+shared, map[string]any{"filters": []map[string]string{{"field": field.Name, "operation": "equals", "value": "hidden-list-literal"}}}, 204)
	// Persist a definition saved before this user's field access was revoked.
	cols, _ := json.Marshal([]string{"Name", field.Name, "Phone"})
	if _, e := f.s.pool.Exec(ctx, `UPDATE sc_ui.list_views SET columns=$3::jsonb,sort_field=$4,sort_direction='DESC' WHERE tenant_id=$1 AND id=$2`, f.tenant, private, string(cols), field.Name); e != nil {
		t.Fatal(e)
	}
	// Remove this custom field from all non-admin effective permissions.
	_, e = f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=false, permissions_edit=false WHERE tenant_id=$1 AND field=$2`, f.tenant, "Account."+field.Name)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.s.pool.Exec(ctx, `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	t.Run("filter reads fail without leaking literals", func(t *testing.T) {
		single := lvRequest(t, user, "GET", base+"/"+shared, nil, 400)
		describe := lvRequest(t, user, "GET", "sobjects/Account/listviews/"+shared+"/describe", nil, 400)
		if !reflect.DeepEqual(single, describe) {
			t.Fatal(single, describe)
		}
		collection := lvRequest(t, user, "GET", base, nil, 200)
		raw, _ := json.Marshal(collection)
		if strings.Contains(string(raw), field.Name) || strings.Contains(string(raw), "hidden-list-literal") || strings.Contains(string(raw), shared) {
			t.Fatalf("definition leaks unreadable data: %s", raw)
		}
		lvRequest(t, user, "PATCH", base+"/"+shared, map[string]any{"filters": []any{}}, 400)
		lvRequest(t, user, "PATCH", base+"/"+shared, map[string]any{"filters": []map[string]string{{"field": "Name", "operation": "equals", "value": "replacement"}}}, 400)
	})
	t.Run("round trip preserves hidden columns and saved sort", func(t *testing.T) {
		v := lvRequest(t, user, "GET", base+"/"+private, nil, 200).(map[string]any)
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), field.Name) {
			t.Fatalf("hidden field name leaked: %s", raw)
		}
		payload := map[string]any{}
		for _, key := range []string{"developerName", "label", "visibility", "filterScope", "filters", "columns", "sortField", "sortDirection"} {
			payload[key] = v[key]
		}
		payload["label"] = "Renamed safely"
		lvRequest(t, user, "PATCH", base+"/"+private, payload, 204)
		// The fixture temporarily shares the private view so an administrator can
		// inspect storage, without changing the original caller's FLS grants.
		_, e = f.s.pool.Exec(ctx, `UPDATE sc_ui.list_views SET visibility='Everyone' WHERE tenant_id=$1 AND id=$2`, f.tenant, private)
		if e != nil {
			t.Fatal(e)
		}
		admin := lvRequest(t, f.readFixture, "GET", base+"/"+private, nil, 200).(map[string]any)
		if !reflect.DeepEqual(admin["columns"], []any{"Name", field.Name, "Phone"}) || admin["sortField"] != field.Name || admin["sortDirection"] != "DESC" || admin["label"] != "Renamed safely" {
			t.Fatal(admin)
		}
		if _, e := f.s.pool.Exec(ctx, `UPDATE sc_ui.list_views SET visibility='Private' WHERE tenant_id=$1 AND id=$2`, f.tenant, private); e != nil {
			t.Fatal(e)
		}
	})
	t.Run("all hidden columns remain stored", func(t *testing.T) {
		cols, _ := json.Marshal([]string{field.Name})
		if _, e := f.s.pool.Exec(ctx, `UPDATE sc_ui.list_views SET columns=$3::jsonb WHERE tenant_id=$1 AND id=$2`, f.tenant, private, string(cols)); e != nil {
			t.Fatal(e)
		}
		v := lvRequest(t, user, "GET", base+"/"+private, nil, 200).(map[string]any)
		if len(v["columns"].([]any)) != 0 || v["sortField"] != "Id" || v["sortDirection"] != "ASC" {
			t.Fatal(v)
		}
		lvRequest(t, user, "PATCH", base+"/"+private, map[string]any{"columns": v["columns"], "sortField": v["sortField"], "sortDirection": v["sortDirection"]}, 204)
		if _, e := f.s.pool.Exec(ctx, `UPDATE sc_ui.list_views SET visibility='Everyone' WHERE tenant_id=$1 AND id=$2`, f.tenant, private); e != nil {
			t.Fatal(e)
		}
		admin := lvRequest(t, f.readFixture, "GET", base+"/"+private, nil, 200).(map[string]any)
		if !reflect.DeepEqual(admin["columns"], []any{field.Name}) || admin["sortField"] != field.Name || admin["sortDirection"] != "DESC" {
			t.Fatal(admin)
		}
	})
}
