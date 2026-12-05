package platform

import (
	"context"
	"reflect"
	"salescompel/internal/policy"
	"testing"
)

func TestLeadProfileDefaults(t *testing.T) {
	f := newReadFixture(t)
	ctx := context.Background()
	tx, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		profile              string
		read, write, convert bool
	}{
		{"System Administrator", true, true, true}, {"Standard User", true, true, true}, {"Read Only", true, false, false}, {"Minimum Access", false, false, false},
	} {
		var convert, all bool
		e = tx.QueryRow(ctx, `SELECT s.permissions_convert_leads,s.permissions_modify_all_data FROM sc_setup.profiles p JOIN sc_setup.permission_sets s ON s.tenant_id=p.tenant_id AND s.id=p.permission_set_id WHERE p.tenant_id=$1 AND p.name=$2`, f.tenant, tc.profile).Scan(&convert, &all)
		if e != nil {
			t.Fatal(e)
		}
		if convert != tc.convert {
			t.Errorf("%s ConvertLeads=%v", tc.profile, convert)
		}
		var access policy.ObjectAccess
		e = tx.QueryRow(ctx, `SELECT coalesce(bool_or(permissions_read),false),coalesce(bool_or(permissions_create),false),coalesce(bool_or(permissions_edit),false),coalesce(bool_or(permissions_delete),false),coalesce(bool_or(permissions_view_all_records),false),coalesce(bool_or(permissions_modify_all_records),false) FROM sc_setup.object_permissions op JOIN sc_setup.profiles p ON p.tenant_id=op.tenant_id AND p.permission_set_id=op.parent_id WHERE p.tenant_id=$1 AND p.name=$2 AND op.sobject_type='Lead'`, f.tenant, tc.profile).Scan(&access.Read, &access.Create, &access.Edit, &access.Delete, &access.ViewAll, &access.ModifyAll)
		if e != nil {
			t.Fatal(e)
		}
		effective := policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: all}, Objects: map[string]policy.ObjectAccess{"Lead": access}}).Object("Lead")
		want := policy.ObjectAccess{Read: tc.read, Create: tc.write, Edit: tc.write, Delete: tc.write, ViewAll: all, ModifyAll: all}
		if !reflect.DeepEqual(effective, want) {
			t.Errorf("%s Lead=%+v want %+v", tc.profile, effective, want)
		}

	}
	p := policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}})
	if a := p.Object("LeadStatus"); !a.Read || a.Create || a.Edit || a.Delete {
		t.Fatal(a)
	}
}

func TestLeadCatalogQueries(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Standard User")
	code, body := f.query("SELECT ApiName, IsConverted FROM LeadStatus ORDER BY SortOrder")
	if code != 200 {
		t.Fatal(code, body)
	}
	rows := body.(map[string]any)["records"].([]any)
	want := []string{"New", "Contacted", "Nurturing", "Qualified", "Unqualified"}
	if len(rows) != len(want) {
		t.Fatal(rows)
	}
	for i, name := range want {
		r := rows[i].(map[string]any)
		if r["ApiName"] != name || r["IsConverted"] != (name == "Qualified") {
			t.Fatal(r)
		}
	}
	code, body = f.do("GET", "sobjects/Lead/describe", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, raw := range body.(map[string]any)["fields"].([]any) {
		field := raw.(map[string]any)
		switch field["name"] {
		case "Name", "IsConverted", "ConvertedDate", "ConvertedAccountId", "ConvertedContactId", "ConvertedOpportunityId":
			if field["createable"] != false || field["updateable"] != false {
				t.Fatal(field)
			}
		}
	}
}

// The ordinary record path supplies defaults and validates the catalog without
// treating a converted Status value as conversion state (R4).
func TestLeadCatalogWrites(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Standard User")
	code, body := f.do("POST", "sobjects/Lead", `{"FirstName":"Ada","LastName":"Example","Company":"Example Co","LeadSource":"Seminar - Internal"}`, false)
	if code != 201 {
		t.Fatal(code, body)
	}
	id := body.(map[string]any)["id"].(string)
	code, body = f.do("GET", "sobjects/Lead/"+id, "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	record := body.(map[string]any)
	if record["Name"] != "Ada Example" || record["Status"] != "New" || record["IsConverted"] != false {
		t.Fatal(record)
	}
	code, body = f.do("PATCH", "sobjects/Lead/"+id, `{"Status":"Qualified"}`, false)
	if code != 204 {
		t.Fatal(code, body)
	}
	code, body = f.do("GET", "sobjects/Lead/"+id, "", false)
	if code != 200 || body.(map[string]any)["IsConverted"] != false {
		t.Fatal(code, body)
	}
	code, body = f.do("PATCH", "sobjects/Lead/"+id, `{"IsConverted":true}`, false)
	if code != 400 {
		t.Fatal(code, body)
	}
}
