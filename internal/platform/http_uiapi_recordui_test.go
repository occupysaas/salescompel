package platform

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/uiapi"
)

// uiRecordUI reads ui-api/record-ui/<ids>?<query> as f.
func uiRecordUI(f readFixture, ids, query string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/record-ui/"+ids+"?"+query, "", false)
}

// uiObjectInfos is the set of object names in a RecordUi's objectInfos.
func uiObjectInfos(t *testing.T, body any) map[string]bool {
	t.Helper()
	infos, ok := uiMap(body)["objectInfos"].(map[string]any)
	if !ok {
		t.Fatalf("no objectInfos: %v", body)
	}
	out := map[string]bool{}
	for name, info := range infos {
		if uiMap(info)["apiName"] != name {
			t.Fatal("objectInfos key", name, uiMap(info)["apiName"])
		}
		out[name] = true
	}
	return out
}

func TestUIRecordUI(t *testing.T) {
	f := newReadFixture(t)
	code, created := f.do("POST", "sobjects/Contact", `{"LastName":"Record UI","AccountId":"`+f.account+`"}`, false)
	if code != 201 {
		t.Fatal(code, created)
	}
	contact := uiMap(created)["id"].(string)
	ids := f.account + "," + contact[:15]
	t.Run("body", func(t *testing.T) {
		code, body := uiRecordUI(f, ids, "modes=View,Edit&optionalFields=Account.Compat_Text__c&fields=Account.NoSuch__c")
		if code != 200 {
			t.Fatal(code, body)
		}
		ui := uiMap(body)
		recs, _ := ui["records"].(map[string]any)
		account, contactRec := uiMap(recs[f.account]), uiMap(recs[contact])
		if len(recs) != 2 || account["apiName"] != "Account" || contactRec["apiName"] != "Contact" {
			t.Fatal("records", recs)
		}
		// The layout's fields and optionalFields; fields is not a parameter
		// of record-ui and is ignored (D99-40).
		accountFields := uiFields(t, account)
		if accountFields["Name"] == nil || accountFields["Compat_Text__c"] == nil {
			t.Fatal("account fields", accountFields)
		}
		if uiFields(t, contactRec)["Name"] == nil {
			t.Fatal("contact fields", contactRec)
		}
		// The records' objects and the targets of their lookups.
		infos := uiObjectInfos(t, body)
		for _, name := range []string{"Account", "Contact", "User"} {
			if !infos[name] {
				t.Fatal("no object info for", name, infos)
			}
		}
		layouts, _ := ui["layouts"].(map[string]any)
		for _, object := range []string{"Account", "Contact"} {
			byType := uiMap(uiMap(layouts[object])[metadata.MasterRecordTypeID])
			byMode := uiMap(byType["Full"])
			if len(uiMap(layouts[object])) != 1 || len(byType) != 1 || len(byMode) != 2 {
				t.Fatal(object, "layouts", layouts[object])
			}
			for _, mode := range []string{"View", "Edit"} {
				l := uiMap(byMode[mode])
				if l["mode"] != mode || l["objectApiName"] != object || l["recordTypeId"] != metadata.MasterRecordTypeID {
					t.Fatal(object, mode, l["mode"], l["objectApiName"], l["recordTypeId"])
				}
			}
		}
		if states, ok := ui["layoutUserStates"].(map[string]any); !ok || len(states) != 0 {
			t.Fatal("layoutUserStates", ui["layoutUserStates"])
		}
		if tag, _ := ui["eTag"].(string); len(tag) != 64 {
			t.Fatal("eTag", ui["eTag"])
		}
		if len(ui) != 5 {
			t.Fatal("keys", ui)
		}
	})
	t.Run("defaults", func(t *testing.T) {
		code, body := uiRecordUI(f, f.account, "layoutTypes=full&formFactor=large")
		byMode := uiMap(uiMap(uiMap(uiMap(body)["layouts"])["Account"])[metadata.MasterRecordTypeID])["Full"]
		if code != 200 || len(uiMap(byMode)) != 1 || uiMap(byMode)["View"] == nil {
			t.Fatal(code, body)
		}
		_, again := uiRecordUI(f, f.account, "")
		if stringJSON(again) != stringJSON(body) {
			t.Fatal("defaults differ", again)
		}
	})
	t.Run("record type", func(t *testing.T) {
		rt := rtFixture(t, f, "Account", true, true, true)
		code, created := f.do("POST", "sobjects/Account", `{"Name":"Typed UI","RecordTypeId":"`+rt+`"}`, false)
		if code != 201 {
			t.Fatal(code, created)
		}
		typed := uiMap(created)["id"].(string)
		code, body := uiRecordUI(f, typed+","+f.account, "")
		byType := uiMap(uiMap(uiMap(body)["layouts"])["Account"])
		l := uiMap(uiMap(uiMap(byType[rt])["Full"])["View"])
		if code != 200 || len(byType) != 2 || l["recordTypeId"] != rt || byType[metadata.MasterRecordTypeID] == nil {
			t.Fatal(code, byType)
		}
	})
	t.Run("etag", func(t *testing.T) {
		w := uiGet(f, "record-ui/"+ids)
		tag := w.Header().Get("ETag")
		if w.Code != 200 || tag == "" || w.Header().Get("Last-Modified") != "" {
			t.Fatal(w.Code, w.Header())
		}
		if again := uiGet(f, "record-ui/"+ids, "If-None-Match", tag); again.Code != 304 || again.Body.Len() != 0 {
			t.Fatal(again.Code, again.Body.String())
		}
	})
	t.Run("refused", func(t *testing.T) {
		many := strings.TrimSuffix(strings.Repeat(f.account+",", uiapi.MaxRecordIDs+1), ",")
		for _, c := range []struct{ what, ids, query, code string }{
			{"too many ids", many, "", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"malformed id", "001abc", "", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"empty id", f.account + ",", "", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"compact", f.account, "layoutTypes=Compact", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"unknown mode", f.account, "modes=Clone", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"small form factor", f.account, "formFactor=Small", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"childRelationships", f.account, "childRelationships=Account.Contacts", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"pageSize", f.account, "pageSize=5", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"updateMru", f.account, "updateMru=yes", "ILLEGAL_QUERY_PARAMETER_VALUE"},
		} {
			code, body := uiRecordUI(f, c.ids, c.query)
			wantFailure(t, c.what, code, body, 400, c.code)
		}
		code, body := f.do("POST", "ui-api/record-ui/"+f.account, "", false)
		wantFailure(t, "POST", code, body, 405, "METHOD_NOT_ALLOWED")
	})
	t.Run("updateMru", func(t *testing.T) {
		forgetViews(t, f)
		if code, body := uiRecordUI(f, ids, ""); code != 200 || len(storedViews(t, f)) != 0 {
			t.Fatal("viewed without updateMru", code, body, storedViews(t, f))
		}
		if code, body := uiRecordUI(f, ids, "updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
		if views := storedViews(t, f); len(views) != 2 || !slices.Contains(views, f.account) || !slices.Contains(views, contact) {
			t.Fatal("views", views)
		}
		// A request that fails as a whole records no view of the ids that
		// were read before the failing one (D99-40).
		forgetViews(t, f)
		unknown := "001000000000001" + idChecksum("001000000000001")
		code, body := uiRecordUI(f, f.account+","+unknown, "updateMru=true")
		wantUIBody(t, "failed request", code, body, 404, uiNotFound)
		if views := storedViews(t, f); len(views) != 0 {
			t.Fatal("views of a failed request", views)
		}
	})
	t.Run("repeated id", func(t *testing.T) {
		code, body := uiRecordUI(f, f.account+","+f.account[:15], "")
		if recs, _ := uiMap(body)["records"].(map[string]any); code != 200 || len(recs) != 1 {
			t.Fatal(code, body)
		}
	})
}

// TestRecordUIHiddenTarget: objectInfos holds a lookup's target only where
// the caller's describe holds both the lookup field and the target (D99-40).
func TestRecordUIHiddenTarget(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-recordui", "Standard User")
	contact := other.created("Contact", `{"LastName":"Target"}`)
	opportunity := other.created("Opportunity", `{"Name":"Target","StageName":"Prospecting","CloseDate":"2027-01-01"}`)
	infosOf := func(id string) map[string]bool {
		t.Helper()
		code, body := uiRecordUI(other, id, "")
		if code != 200 {
			t.Fatal(id, code, body)
		}
		return uiObjectInfos(t, body)
	}
	if !infosOf(contact)["Account"] || !infosOf(opportunity)["Account"] {
		t.Fatal("control: Account is a target of both")
	}
	hideStandardField(t, f, "Contact.AccountId")
	if infos := infosOf(contact); infos["Account"] || !infos["Contact"] {
		t.Fatal("hidden lookup field", infos)
	}
	if !infosOf(opportunity)["Account"] {
		t.Fatal("Opportunity.AccountId is still visible")
	}
	f.revoke("Standard User", "Account")
	if infos := infosOf(opportunity); infos["Account"] || !infos["Opportunity"] {
		t.Fatal("hidden target object", infos)
	}
}

// TestUIHiddenLooksMissingRecordUI: one id the caller can't see among
// visible ones fails the whole request with the body an unknown id gives
// (D99-05, D99-40).
func TestUIHiddenLooksMissingRecordUI(t *testing.T) {
	f := newWriteFixture(t)
	contact := f.created("Contact", `{"LastName":"Hidden object"}`)
	setOWD(t, f, "Account", "None")
	other := f.newUser("ui-recordui-hidden", "Standard User")
	mine := other.created("Account", `{"Name":"Visible to other"}`)
	if code, body := uiRecordUI(f.readFixture, f.account+","+contact+","+mine, ""); code != 200 {
		t.Fatal("the admin reads all three", code, body)
	}
	f.revoke("Standard User", "Contact")
	unknownAccount := "001000000000001" + idChecksum("001000000000001")
	unknownPrefix := "zZz000000000001" + idChecksum("zZz000000000001")
	if code, body := uiRecordUI(other, mine, ""); code != 200 {
		t.Fatal("visible alone", code, body)
	}
	var first []byte
	for _, c := range []struct{ what, id string }{
		{"unknown id", unknownAccount},
		{"record hidden by sharing", f.account},
		{"hidden object", contact},
		{"unknown prefix", unknownPrefix},
	} {
		for _, ids := range []string{mine + "," + c.id, c.id + "," + mine} {
			w := uiGet(other, "record-ui/"+ids)
			var body any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(c.what, w.Body.String())
			}
			wantUIBody(t, c.what, w.Code, body, 404, uiNotFound)
			if first == nil {
				first = w.Body.Bytes()
			} else if string(w.Body.Bytes()) != string(first) {
				t.Fatal(c.what, "differs byte for byte", w.Body.String(), string(first))
			}
		}
	}
}

func TestUITenantIsolationRecordUI(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	if code, body := uiRecordUI(g, g.account, ""); code != 200 {
		t.Fatal(code, body)
	}
	code, body := uiRecordUI(f, f.account+","+g.account, "")
	wantUIBody(t, "another tenant's id", code, body, 404, uiNotFound)
}
