package platform

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/uiapi"
)

// uiObjectInfo reads ui-api/object-info/<path> as f.
func uiObjectInfo(f readFixture, path string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/object-info/"+path, "", false)
}

// uiMap is v as a JSON object, or nil.
func uiMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// uiInfoFields is the fields map of an ObjectInfo body.
func uiInfoFields(t *testing.T, body any) map[string]any {
	t.Helper()
	info, _ := body.(map[string]any)
	fields, ok := info["fields"].(map[string]any)
	if !ok {
		t.Fatalf("no fields in %v", info["apiName"])
	}
	return fields
}

func TestUIObjectInfo(t *testing.T) {
	f := newReadFixture(t)
	t.Run("one object", func(t *testing.T) {
		code, body := uiObjectInfo(f, "account")
		info, _ := body.(map[string]any)
		if code != 200 || info["apiName"] != "Account" || info["keyPrefix"] != "001" || info["defaultRecordTypeId"] != metadata.MasterRecordTypeID {
			t.Fatal(code, info["apiName"], info["keyPrefix"], info["defaultRecordTypeId"])
		}
		types, _ := info["recordTypeInfos"].(map[string]any)
		if _, ok := types[metadata.MasterRecordTypeID]; !ok || len(types) != 1 {
			t.Fatal(info["recordTypeInfos"])
		}
		// The admin reads the custom field and may write the object.
		if uiInfoFields(t, body)["Compat_Text__c"] == nil || info["createable"] != true {
			t.Fatal(info["createable"])
		}
	})
	t.Run("record types", func(t *testing.T) {
		rt := rtFixture(t, f, "Account", true, true, true)
		code, body := uiObjectInfo(f, "Account")
		info, _ := body.(map[string]any)
		types, _ := info["recordTypeInfos"].(map[string]any)
		if code != 200 || len(types) != 2 || types[rt] == nil || info["defaultRecordTypeId"] != rt {
			t.Fatal(code, info["recordTypeInfos"], info["defaultRecordTypeId"])
		}
	})
	t.Run("etag", func(t *testing.T) {
		w := uiGet(f, "object-info/Account")
		tag := w.Header().Get("ETag")
		if w.Code != 200 || tag == "" || w.Header().Get("Last-Modified") != "" {
			t.Fatal(w.Code, w.Header())
		}
		if again := uiGet(f, "object-info/Account", "If-None-Match", tag); again.Code != 304 || again.Body.Len() != 0 {
			t.Fatal(again.Code, again.Body.String())
		}
		if other := uiGet(f, "object-info/Account", "If-None-Match", `"other"`); other.Code != 200 {
			t.Fatal(other.Code)
		}
	})
	t.Run("flow view", func(t *testing.T) {
		// D99-09: a flow view has object info, though its records answer 404.
		code, body := uiObjectInfo(f, metadata.FlowDefinitionViewObject)
		if info, _ := body.(map[string]any); code != 200 || info["apiName"] != metadata.FlowDefinitionViewObject {
			t.Fatal(code, body)
		}
	})
	t.Run("directory", func(t *testing.T) {
		code, body := f.do("GET", "ui-api/object-info", "", false)
		objects, _ := uiMap(body)["objects"].(map[string]any)
		account, _ := objects["Account"].(map[string]any)
		if code != 200 || account["objectInfoUrl"] != "/services/data/v65.0/ui-api/object-info/Account" || objects[metadata.FlowDefinitionViewObject] == nil {
			t.Fatal(code, account)
		}
		// Every listed object has object info under its own name: one
		// batch read of them all.
		names := make([]string, 0, len(objects))
		for name := range objects {
			names = append(names, name)
		}
		code, body = uiObjectInfo(f, "batch/"+strings.Join(names, ","))
		results, _ := uiMap(body)["results"].([]any)
		if code != 200 || len(results) != len(names) {
			t.Fatal(code, len(results), len(names))
		}
		for i, r := range results {
			if entry, _ := r.(map[string]any); entry["statusCode"] != float64(200) || uiMap(entry["result"])["apiName"] != names[i] {
				t.Fatal(names[i], entry["statusCode"])
			}
		}
	})
	t.Run("batch", func(t *testing.T) {
		code, body := uiObjectInfo(f, "batch/Contact,Account,contact")
		results, _ := uiMap(body)["results"].([]any)
		if code != 200 || len(results) != 3 {
			t.Fatal(code, body)
		}
		for i, want := range []string{"Contact", "Account", "Contact"} {
			entry, _ := results[i].(map[string]any)
			info, _ := entry["result"].(map[string]any)
			if entry["statusCode"] != float64(200) || info["apiName"] != want {
				t.Fatal(i, entry["statusCode"], info["apiName"])
			}
		}
		w := uiGet(f, "object-info/batch/Contact,Account,contact")
		if tag := w.Header().Get("ETag"); w.Code != 200 || tag == "" || uiGet(f, "object-info/batch/Contact,Account,contact", "If-None-Match", tag).Code != 304 {
			t.Fatal(w.Code, w.Header())
		}
		// A name the catalog finds only by case folding (U+017F for s)
		// gets the object's own entry; one that lower-cases to a known
		// name but isn't one (U+0130) gets the not-found entry (D99-05).
		w = uiGet(f, "object-info/batch/"+url.PathEscape("User,U\u017fer,Opportunity,Opportun\u0130ty"))
		var folded struct{ Results []json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &folded); w.Code != 200 || err != nil || len(folded.Results) != 4 {
			t.Fatal(w.Code, err)
		}
		if string(folded.Results[0]) != string(folded.Results[1]) || !strings.Contains(string(folded.Results[0]), `"apiName":"User"`) {
			t.Fatal("U\u017fer differs from User")
		}
		if !strings.Contains(string(folded.Results[2]), `"apiName":"Opportunity"`) || string(folded.Results[3]) != `{"statusCode":404,"result":[{"errorCode":"NOT_FOUND","message":"The requested resource does not exist"}]}` {
			t.Fatal("Opportun\u0130ty", string(folded.Results[3][:min(len(folded.Results[3]), 60)]))
		}
		// The entry equals the single resource's body.
		_, single := uiObjectInfo(f, "Account")
		if !reflect.DeepEqual(uiMap(results[1])["result"], single) {
			t.Fatal("batch entry differs from object-info/Account")
		}
	})
	t.Run("batch limits", func(t *testing.T) {
		many := strings.Repeat("Account,", uiapi.MaxObjectNames) + "Account"
		code, body := uiObjectInfo(f, "batch/"+many)
		wantUIBody(t, "too many names", code, body, 400, []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Too many values in a query parameter"}})
		code, body = uiObjectInfo(f, "batch/Account,,Contact")
		wantUIBody(t, "empty name", code, body, 400, []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid query parameter value"}})
		// MaxObjectNames names are served; unknown names keep the answer small.
		code, body = uiObjectInfo(f, "batch/"+strings.Repeat("NoSuch__c,", uiapi.MaxObjectNames-1)+"NoSuch__c")
		results, _ := uiMap(body)["results"].([]any)
		if code != 200 || len(results) != uiapi.MaxObjectNames || uiMap(results[uiapi.MaxObjectNames-1])["statusCode"] != float64(404) {
			t.Fatal(code, len(results))
		}
	})
	t.Run("methods and paths", func(t *testing.T) {
		if code, _ := f.do("POST", "ui-api/object-info/Account", "{}", false); code != 405 {
			t.Fatal(code)
		}
		code, body := uiObjectInfo(f, "batch")
		wantUIBody(t, "batch without names", code, body, 404, uiNotServed)
	})
}

// TestWriteUIResults: the streamed batch answer equals, byte for byte and
// in its ETag, what writeUITagged writes for the same results, also when
// entries share one encoded slice; a matching If-None-Match answers 304.
func TestWriteUIResults(t *testing.T) {
	t.Parallel()
	entries := []uiapi.Entry{
		{StatusCode: 200, Result: map[string]any{"apiName": "Account", "label": "<a&b>"}},
		uiErrorEntry(uiapi.NotFound()),
		{StatusCode: 200, Result: map[string]any{"apiName": "Account", "label": "<a&b>"}},
	}
	pieces := make([][]byte, len(entries))
	for i, e := range entries {
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		pieces[i] = raw
	}
	pieces[2] = pieces[0]
	want := httptest.NewRecorder()
	writeUITagged(want, httptest.NewRequest("GET", "/", nil), map[string]any{"results": entries}, nil)
	got := httptest.NewRecorder()
	writeUIResults(got, httptest.NewRequest("GET", "/", nil), pieces)
	// Result().Header holds the headers as WriteHeader sent them.
	gotTag, wantTag := got.Result().Header.Get("ETag"), want.Result().Header.Get("ETag")
	if got.Code != 200 || got.Body.String() != want.Body.String() || gotTag == "" || gotTag != wantTag || got.Result().Header.Get("Content-Type") != "application/json" {
		t.Fatalf("%d %q %q, want %q %q", got.Code, got.Body.String(), gotTag, want.Body.String(), wantTag)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("If-None-Match", wantTag)
	cached := httptest.NewRecorder()
	writeUIResults(cached, r, pieces)
	if cached.Code != 304 || cached.Body.Len() != 0 {
		t.Fatal(cached.Code, cached.Body.String())
	}
}

// uiHiddenObjects: a hidden and an unknown object give one 404 body, alone
// and as batch entries; a hidden object is not in the directory; a hidden
// field is absent from object info (D99-05, D99-31, D99-32).
func uiHiddenObjects(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-objects", "Standard User")
	f.revoke("Standard User", "Contact")
	if code, _ := uiObjectInfo(f.readFixture, "Contact"); code != 200 {
		t.Fatal("the admin reads Contact", code)
	}
	if _, account := uiObjectInfo(f.readFixture, "Account"); uiInfoFields(t, account)["Compat_Text__c"] == nil {
		t.Fatal("the admin reads Compat_Text__c")
	}
	// Task.WhoId looks up Contact or Lead: each target lists the name
	// fields of the caller's own describe of it, none for a hidden one.
	for _, c := range []struct {
		who     readFixture
		contact bool
	}{{f.readFixture, true}, {other, false}} {
		code, task := uiObjectInfo(c.who, "Task")
		targets, _ := uiMap(uiInfoFields(t, task)["WhoId"])["referenceToInfos"].([]any)
		if code != 200 || len(targets) != 2 {
			t.Fatal(code, targets)
		}
		for _, target := range targets {
			names, _ := uiMap(target)["nameFields"].([]any)
			visible := uiMap(target)["apiName"] != "Contact" || c.contact
			if visible != (len(names) > 0) {
				t.Fatal(c.contact, target)
			}
		}
	}
	code, hidden := uiObjectInfo(other, "Contact")
	wantUIBody(t, "hidden object", code, hidden, 404, uiNotFound)
	code, unknown := uiObjectInfo(other, "NoSuch__c")
	wantUIBody(t, "unknown object", code, unknown, 404, uiNotFound)

	code, body := uiObjectInfo(other, "batch/Contact,NoSuch__c,Account")
	results, _ := uiMap(body)["results"].([]any)
	if code != 200 || len(results) != 3 {
		t.Fatal(code, body)
	}
	a, _ := json.Marshal(results[0])
	b, _ := json.Marshal(results[1])
	if string(a) != string(b) || string(a) != `{"result":[{"errorCode":"NOT_FOUND","message":"The requested resource does not exist"}],"statusCode":404}` {
		t.Fatal(string(a), string(b))
	}
	if uiMap(results[2])["statusCode"] != float64(200) {
		t.Fatal(results[2])
	}

	_, dir := other.do("GET", "ui-api/object-info", "", false)
	objects, _ := uiMap(dir)["objects"].(map[string]any)
	if objects["Contact"] != nil || objects["Account"] == nil {
		t.Fatal("directory", len(objects))
	}

	// Compat_Text__c is hidden from Standard User (TestUIHiddenLooksMissing,
	// records): it is absent from the object info the user gets.
	_, account := uiObjectInfo(other, "Account")
	if fields := uiInfoFields(t, account); fields["Compat_Text__c"] != nil || fields["Name"] == nil {
		t.Fatal("hidden field in object info")
	}
}
