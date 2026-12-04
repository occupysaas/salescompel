package platform

import (
	"context"
	"fmt"
	"reflect"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func TestListViewLiteralLike(t *testing.T) {
	f := newWriteFixture(t)
	ids := map[string]string{}
	for _, name := range []string{"50% off", "500", "a_b", "axb", `a\b`, "O'Brien"} {
		ids[name] = mustCreate(t, f, f.user, "Account", map[string]any{"Name": name})
	}
	id := lvCreate(t, f.readFixture, "Account", "Private")
	for _, tc := range []struct{ op, value, match string }{{"contains", "50%", "50% off"}, {"contains", "a_b", "a_b"}, {"contains", `a\b`, `a\b`}, {"startsWith", "O'Br", "O'Brien"}} {
		t.Run(tc.value, func(t *testing.T) {
			lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+id, map[string]any{"filters": []map[string]string{{"field": "Name", "operation": tc.op, "value": tc.value}}}, 204)
			out := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews/"+id+"/results", nil, 200).(map[string]any)
			if !reflect.DeepEqual(listViewIDs(out), []string{ids[tc.match]}) {
				t.Fatal(out)
			}
		})
	}
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+id, map[string]any{"filters": []map[string]string{{"field": "Name", "operation": "notContain", "value": "50%"}}}, 204)
	out := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews/"+id+"/results", nil, 200).(map[string]any)
	got := listViewIDs(out)
	if len(got) != 6 {
		t.Fatal(out)
	}
	for _, row := range got {
		if row == ids["50% off"] {
			t.Fatal(out)
		}
	}
}
func TestListViewDeletedFieldRepair(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "ViewField__c", Label: "View Field", Type: "Text", Length: 80})
	if e != nil {
		t.Fatal(e)
	}
	id := lvCreate(t, f.readFixture, "Account", "Private")
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+id, map[string]any{"columns": []string{field.Name}, "sortField": field.Name, "filters": []map[string]string{{"field": field.Name, "operation": "equals", "value": "private filter"}}}, 204)
	entries := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)["listviews"].([]any)
	var builtin string
	for _, entry := range entries {
		v := entry.(map[string]any)
		if v["developerName"] == "AllAccounts" {
			builtin = v["id"].(string)
		}
	}
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+builtin, map[string]any{"columns": []string{field.Name}, "sortField": field.Name}, 204)
	if e = metadata.DeleteField(ctx, f.s.pool, f.tenant, "Account", field.Name); e != nil {
		t.Fatal(e)
	}
	for _, view := range []string{id, builtin} {
		for _, resource := range []string{"describe", "results"} {
			out := lvRequest(t, f.readFixture, "GET", "sobjects/Account/listviews/"+view+"/"+resource, nil, 200).(map[string]any)
			if strings.Contains(fmt.Sprint(out), field.Name) {
				t.Fatal(out)
			}
			if len(out["columns"].([]any)) < 2 {
				t.Fatal("missing default columns", out)
			}
		}
	}
}
func TestListViewFloatWire(t *testing.T) {
	if got := listViewValue(metadata.Field{Type: "double"}, float64(123456789)); got != "123456789" {
		t.Fatal(got)
	}
}

func TestListViewRecentIDsCapped(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		o, e := p.Catalog.Object("Account")
		if e != nil {
			return e
		}
		_, e = s.tx.Exec(ctx, `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at) SELECT $1,$2,$3,'001'||lpad(n::text,12,'0'),now() + n * interval '1 second' FROM generate_series(1,201) n`, p.Tenant, p.User, o.ID)
		if e != nil {
			return e
		}
		views, e := listviews.List(ctx, s.tx, p, o.Name)
		if e != nil {
			return e
		}
		for _, view := range views {
			if view.Builtin != "Recent" {
				continue
			}
			v, e := listviews.Get(ctx, s.tx, p, o.Name, view.ID)
			if e != nil {
				return e
			}
			if len(v.RecentIDs) != 200 || v.RecentIDs[0] != "001000000000201" || v.RecentIDs[199] != "001000000000002" {
				t.Fatal(v.RecentIDs)
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
