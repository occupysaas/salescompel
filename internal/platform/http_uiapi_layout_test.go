package platform

import (
	"testing"

	"salescompel/internal/metadata"
)

// uiLayout reads ui-api/layout/<path> as f.
func uiLayout(f readFixture, path string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/layout/"+path, "", false)
}

// uiLayoutFields is every item of a RecordLayout body by the apiName of its
// component.
func uiLayoutFields(t *testing.T, body any) map[string]map[string]any {
	t.Helper()
	sections, ok := uiMap(body)["sections"].([]any)
	if !ok {
		t.Fatalf("no sections: %v", body)
	}
	out := map[string]map[string]any{}
	for _, section := range sections {
		rows, _ := uiMap(section)["layoutRows"].([]any)
		for _, row := range rows {
			items, _ := uiMap(row)["layoutItems"].([]any)
			for _, item := range items {
				components, _ := uiMap(item)["layoutComponents"].([]any)
				for _, c := range components {
					if name, _ := uiMap(c)["apiName"].(string); name != "" {
						out[name] = uiMap(item)
					}
				}
			}
		}
	}
	return out
}

func TestUILayout(t *testing.T) {
	f := newReadFixture(t)
	t.Run("default", func(t *testing.T) {
		code, body := uiLayout(f, "Account")
		l := uiMap(body)
		if code != 200 || l["layoutType"] != "Full" || l["mode"] != "View" || l["objectApiName"] != "Account" || l["recordTypeId"] != metadata.MasterRecordTypeID {
			t.Fatal(code, l["layoutType"], l["mode"], l["objectApiName"], l["recordTypeId"])
		}
		if sections, _ := l["sections"].([]any); len(sections) == 0 {
			t.Fatal("no sections")
		}
		if uiLayoutFields(t, body)["Name"] == nil {
			t.Fatal("no Name item")
		}
	})
	t.Run("modes", func(t *testing.T) {
		code, edit := uiLayout(f, "Account?mode=Edit")
		if code != 200 || uiMap(edit)["mode"] != "Edit" {
			t.Fatal(code, uiMap(edit)["mode"])
		}
		code, create := uiLayout(f, "Account?mode=create")
		if code != 200 || uiMap(create)["mode"] != "Create" {
			t.Fatal(code, uiMap(create)["mode"])
		}
		editItems, createItems := uiLayoutFields(t, edit), uiLayoutFields(t, create)
		for name := range createItems {
			if editItems[name] == nil {
				t.Fatal("in Create, not in Edit:", name)
			}
		}
		// Create leaves out only fields no one can create: the caller can't
		// create them either.
		for name, item := range editItems {
			if createItems[name] == nil && item["editableForNew"] != false {
				t.Fatal("left out of Create but editable for new:", name)
			}
		}
		if createItems["Name"] == nil {
			t.Fatal("no Name in Create")
		}
	})
	t.Run("record types", func(t *testing.T) {
		rt := rtFixture(t, f, "Account", true, true, false)
		for _, id := range []string{rt, rt[:15]} {
			code, body := uiLayout(f, "Account?recordTypeId="+id)
			if code != 200 || uiMap(body)["recordTypeId"] != rt {
				t.Fatal(id, code, uiMap(body)["recordTypeId"])
			}
		}
		def := rtFixture(t, f, "Account", true, true, true)
		code, body := uiLayout(f, "Account")
		if code != 200 || uiMap(body)["recordTypeId"] != def {
			t.Fatal("default record type", code, uiMap(body)["recordTypeId"])
		}
	})
	t.Run("refused", func(t *testing.T) {
		malformed := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid record ID"}}
		illegal := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid query parameter value"}}
		unknown := "012000000000001" + idChecksum("012000000000001")
		code, body := uiLayout(f, "Account?recordTypeId="+unknown)
		wantUIBody(t, "unknown id", code, body, 404, uiNotFound)
		contact := rtFixture(t, f, "Contact", true, true, false)
		code, body = uiLayout(f, "Account?recordTypeId="+contact)
		wantUIBody(t, "another object's id", code, body, 404, uiNotFound)
		for _, query := range []string{"recordTypeId=012abc", "recordTypeId="} {
			code, body = uiLayout(f, "Account?"+query)
			wantUIBody(t, query, code, body, 400, malformed)
		}
		for _, query := range []string{"layoutType=Compact", "mode=Clone", "formFactor=Small", "mode=View&mode=Edit"} {
			code, body = uiLayout(f, "Account?"+query)
			wantUIBody(t, query, code, body, 400, illegal)
		}
		code, body = uiLayout(f, "NoSuch__c")
		wantUIBody(t, "unknown object", code, body, 404, uiNotFound)
	})
	t.Run("etag", func(t *testing.T) {
		w := uiGet(f, "layout/Account")
		tag := w.Header().Get("ETag")
		if w.Code != 200 || tag == "" || w.Header().Get("Last-Modified") != "" {
			t.Fatal(w.Code, w.Header())
		}
		if again := uiGet(f, "layout/Account", "If-None-Match", tag); again.Code != 304 || again.Body.Len() != 0 {
			t.Fatal(again.Code, again.Body.String())
		}
	})
	t.Run("methods and paths", func(t *testing.T) {
		if code, _ := f.do("POST", "ui-api/layout/Account", "{}", false); code != 405 {
			t.Fatal(code)
		}
		code, body := uiLayout(f, "Account/extra")
		wantUIBody(t, "extra segment", code, body, 404, uiNotServed)
		if code, body := uiLayout(f, ""); code != 404 {
			t.Fatal("empty object", code, body)
		}
	})
}

// uiHiddenLayouts: a hidden object answers as an unknown one, also with a
// record type id of its own or a malformed one, since the object is checked
// first; a hidden field is absent from every mode (D99-05, D99-38).
func uiHiddenLayouts(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-layouts", "Standard User")
	contactRT := rtFixture(t, f.readFixture, "Contact", true, true, false)
	if code, body := uiLayout(f.readFixture, "Contact"); code != 200 {
		t.Fatal("the admin reads Contact", code, body)
	}
	f.revoke("Standard User", "Contact")
	for _, path := range []string{
		"Contact",
		"NoSuch__c",
		"Contact?recordTypeId=" + contactRT,
		"NoSuch__c?recordTypeId=" + contactRT,
		"Contact?recordTypeId=012abc",
		"NoSuch__c?recordTypeId=012abc",
		"Contact?recordTypeId=",
		"NoSuch__c?recordTypeId=",
	} {
		code, body := uiLayout(other, path)
		wantUIBody(t, path, code, body, 404, uiNotFound)
	}
	// Compat_Text__c is hidden from Standard User (uiHiddenObjects).
	for _, mode := range []string{"View", "Edit", "Create"} {
		_, admin := uiLayout(f.readFixture, "Account?mode="+mode)
		// The seeded Account layout places it in its detail sections,
		// which Edit and Create show too, since it has no edit section.
		if uiLayoutFields(t, admin)["Compat_Text__c"] == nil {
			t.Fatal("the admin's layout lacks Compat_Text__c in", mode)
		}
		code, body := uiLayout(other, "Account?mode="+mode)
		items := uiLayoutFields(t, body)
		if code != 200 || items["Compat_Text__c"] != nil || items["Name"] == nil {
			t.Fatal("hidden field in", mode, code)
		}
	}
}

// uiTenantLayouts: another tenant's record type id answers not found.
func uiTenantLayouts(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	rt := rtFixture(t, g, "Account", true, true, false)
	if code, body := uiLayout(g, "Account?recordTypeId="+rt); code != 200 {
		t.Fatal(code, body)
	}
	code, body := uiLayout(f, "Account?recordTypeId="+rt)
	wantUIBody(t, "another tenant's record type", code, body, 404, uiNotFound)
}
