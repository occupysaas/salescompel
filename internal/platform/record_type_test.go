package platform

import (
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"testing"
)

func rtFixture(t *testing.T, f readFixture, object string, active, visible, def bool) string {
	t.Helper()
	id, e := recordid.New("012")
	if e != nil {
		t.Fatal(e)
	}
	e = f.s.tenantTx(t.Context(), f.tenant, func(tx pgx.Tx, catalog metadata.Snapshot) error {
		_, missing := catalog.Field(object, "RecordTypeId")
		added, err := metadata.AddRecordTypeFieldTx(t.Context(), tx, f.tenant, object)
		if err != nil {
			return err
		}
		if added != (missing != nil) {
			return fmt.Errorf("unexpected added=%t for %s.RecordTypeId", added, object)
		}
		_, e := tx.Exec(t.Context(), `INSERT INTO sc_setup.record_types(id,tenant_id,sobject_type,developer_name,name,is_active,created_by,modified_by) VALUES($1,$2,$3,$1,$1,$4,$5,$5)`, id, f.tenant, object, active, f.user)
		if e != nil {
			return e
		}
		_, e = tx.Exec(t.Context(), `INSERT INTO sc_setup.record_type_visibilities SELECT p.tenant_id,p.permission_set_id,$1,$2,$3,$4 FROM sc_setup.profiles p WHERE tenant_id=$5 AND name='System Administrator'`, id, object, visible, def, f.tenant)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return id
}

func TestRecordTypeQueryable(t *testing.T) {
	f := newReadFixture(t)
	id := rtFixture(t, f, "Account", true, true, false)
	f.profile("Standard User")
	c, b := f.query("SELECT Id, Name, DeveloperName, SobjectType, IsActive FROM RecordType")
	if c != 200 || b.(map[string]any)["totalSize"] != float64(1) {
		t.Fatal(c, b)
	}
	c, b = f.do("GET", "sobjects/RecordType/"+id, "", false)
	if c != 200 || b.(map[string]any)["Name"] != id {
		t.Fatal(c, b)
	}
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		path := "sobjects/RecordType"
		if method != "POST" {
			path += "/" + id
		}
		c, b = f.do(method, path, "{}", false)
		wantFailure(t, method, c, b, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	}
}

func createTypedAccount(t *testing.T, f readFixture, extra string) string {
	t.Helper()
	c, b := f.do("POST", "sobjects/Account", `{"Name":"Example"`+extra+"}", false)
	if c != 201 {
		t.Fatal(c, b)
	}
	return b.(map[string]any)["id"].(string)
}

func checkType(t *testing.T, f readFixture, id string, want any) {
	t.Helper()
	c, b := f.do("GET", "sobjects/Account/"+id, "", false)
	v, ok := b.(map[string]any)["RecordTypeId"]
	if c != 200 || !ok || v != want {
		t.Fatal(c, b)
	}
}

func TestRecordTypeIdDefaults(t *testing.T) {
	f := newReadFixture(t)
	a := rtFixture(t, f, "Account", true, true, false)
	checkType(t, f, createTypedAccount(t, f, ""), nil)
	d := rtFixture(t, f, "Account", true, true, true)
	checkType(t, f, createTypedAccount(t, f, ""), d)
	checkType(t, f, createTypedAccount(t, f, `,"RecordTypeId":"`+a+`"`), a)
}

func TestRecordTypeIdRefusals(t *testing.T) {
	f := newReadFixture(t)
	for _, id := range []string{rtFixture(t, f, "Account", false, true, false), rtFixture(t, f, "Account", true, false, false), rtFixture(t, f, "Contact", true, true, false)} {
		for _, m := range []string{"POST", "PATCH"} {
			path := "sobjects/Account"
			if m == "PATCH" {
				path += "/" + f.account
			}
			c, b := f.do(m, path, fmt.Sprintf(`{"Name":"Example","RecordTypeId":%q}`, id), false)
			wantFailure(t, id, c, b, 400, "INVALID_CROSS_REFERENCE_KEY")
			e := b.([]any)[0].(map[string]any)
			if e["message"] != "Record Type ID: this ID value isn't valid for the user: "+id || fmt.Sprint(e["fields"]) != "[RecordTypeId]" {
				t.Fatal(e)
			}
		}
	}
}

func TestDescribeRecordTypeInfos(t *testing.T) {
	f := newReadFixture(t)
	check := func(want map[string][3]bool) {
		t.Helper()
		c, b := f.do("GET", "sobjects/Account/describe", "", false)
		if c != 200 {
			t.Fatal(c, b)
		}
		infos, ok := b.(map[string]any)["recordTypeInfos"].([]any)
		if !ok || len(infos) != len(want) {
			t.Fatal(infos)
		}
		for _, item := range infos {
			v := item.(map[string]any)
			id := v["recordTypeId"].(string)
			flags, ok := want[id]
			if !ok || v["master"] != (id == metadata.MasterRecordTypeID) || v["active"] != flags[0] || v["available"] != flags[1] || v["defaultRecordTypeMapping"] != flags[2] || v["urls"].(map[string]any)["layout"] != apiBase+"sobjects/Account/describe/layouts/"+id {
				t.Fatal(v)
			}
			delete(want, id)
		}
	}
	check(map[string][3]bool{metadata.MasterRecordTypeID: {true, true, true}})
	visible := rtFixture(t, f, "Account", true, true, true)
	hidden := rtFixture(t, f, "Account", true, false, false)
	inactive := rtFixture(t, f, "Account", false, true, false)
	check(map[string][3]bool{metadata.MasterRecordTypeID: {true, false, false}, visible: {true, true, true}, hidden: {true, false, false}, inactive: {false, false, false}})
}

func TestRecordTypeIdStays(t *testing.T) {
	f := newReadFixture(t)
	id := rtFixture(t, f, "Account", true, true, true)
	row := createTypedAccount(t, f, "")
	_, e := f.s.pool.Exec(t.Context(), "DELETE FROM sc_setup.record_types WHERE id=$1", id)
	if e != nil {
		t.Fatal(e)
	}
	checkType(t, f, row, id)
}

func TestRecordTypePermissionSetVisibility(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("reader", "Standard User")
	id := rtFixture(t, f.readFixture, "Account", true, true, true)
	set := f.created("PermissionSet", `{"Name":"RecordTypes","Label":"Record types"}`)
	f.created("PermissionSetAssignment", fmt.Sprintf(`{"AssigneeId":%q,"PermissionSetId":%q}`, user.user, set))
	_, err := f.s.pool.Exec(t.Context(), `INSERT INTO sc_setup.record_type_visibilities(tenant_id,parent_id,record_type_id,sobject_type,visible,is_default) VALUES($1,$2,$3,'Account',true,true)`, f.tenant, set, id)
	if err != nil {
		t.Fatal(err)
	}
	row := createTypedAccount(t, user, "")
	checkType(t, user, row, nil)
	code, body := user.do("PATCH", "sobjects/Account/"+row, fmt.Sprintf(`{"RecordTypeId":%q}`, id), false)
	if code != 204 {
		t.Fatal(code, body)
	}
	code, body = user.query("SELECT RecordTypeId FROM Account WHERE RecordTypeId = '" + id + "'")
	if code != 200 || body.(map[string]any)["totalSize"] != float64(1) {
		t.Fatal(code, body)
	}
}
