package platform

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

// uiPicklists reads ui-api/object-info/<path> as f.
func uiPicklists(f readFixture, path string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/object-info/"+path, "", false)
}

// uiPicklistMap is the picklistFieldValues map of a collection body.
func uiPicklistMap(t *testing.T, body any) map[string]any {
	t.Helper()
	m, ok := uiMap(body)["picklistFieldValues"].(map[string]any)
	if !ok {
		t.Fatalf("no picklistFieldValues: %v", body)
	}
	return m
}

func TestUIPicklistValues(t *testing.T) {
	f := newReadFixture(t)
	master := metadata.MasterRecordTypeID
	_, masterBody := uiPicklists(f, "Account/picklist-values/"+master)
	t.Run("master", func(t *testing.T) {
		code, body := uiPicklists(f, "Account/picklist-values/"+master)
		if code != 200 {
			t.Fatal(code, body)
		}
		fields := uiPicklistMap(t, body)
		industry := uiMap(fields["Industry"])
		if industry == nil || fields["Type"] == nil || fields["Name"] != nil {
			t.Fatal(len(fields), fields["Industry"] == nil, fields["Type"] == nil, fields["Name"] != nil)
		}
		if industry["url"] != "/services/data/v65.0/ui-api/object-info/Account/picklist-values/012000000000000AAA/Industry" {
			t.Fatal(industry["url"])
		}
		if values, _ := industry["values"].([]any); len(values) == 0 {
			t.Fatal("no Industry values")
		}
		if tag, _ := uiMap(body)["eTag"].(string); tag == "" {
			t.Fatal("eTag", uiMap(body)["eTag"])
		}
		_, lower := uiPicklists(f, "account/picklist-values/"+master)
		if !reflect.DeepEqual(lower, body) {
			t.Fatal("account differs from Account")
		}
	})
	t.Run("record types", func(t *testing.T) {
		rt := rtFixture(t, f, "Account", true, true, false)
		hidden := rtFixture(t, f, "Account", true, false, false)
		want := uiMap(uiPicklistMap(t, masterBody)["Industry"])["values"]
		for _, id := range []string{rt, hidden} {
			code, body := uiPicklists(f, "Account/picklist-values/"+id)
			if got := uiMap(uiPicklistMap(t, body)["Industry"])["values"]; code != 200 || !reflect.DeepEqual(got, want) {
				t.Fatal(id, code, got)
			}
		}
		// The lookup uses the catalog's name, so a lower-case object finds
		// its record types too.
		_, upper := uiPicklists(f, "Account/picklist-values/"+rt)
		if code, lower := uiPicklists(f, "account/picklist-values/"+rt); code != 200 || !reflect.DeepEqual(lower, upper) {
			t.Fatal("account with a record type", code, lower)
		}
		code, body := uiPicklists(f, "Account/picklist-values/"+rt[:15])
		url, _ := uiMap(uiPicklistMap(t, body)["Industry"])["url"].(string)
		if code != 200 || !strings.HasSuffix(url, "/"+rt+"/Industry") {
			t.Fatal(code, url)
		}
	})
	t.Run("one field", func(t *testing.T) {
		want := uiPicklistMap(t, masterBody)["Industry"]
		for _, name := range []string{"Industry", "industry"} {
			code, body := uiPicklists(f, "Account/picklist-values/"+master+"/"+name)
			if code != 200 || !reflect.DeepEqual(body, want) {
				t.Fatal(name, code, body)
			}
		}
		for _, name := range []string{"Name", "NoSuch__c"} {
			code, body := uiPicklists(f, "Account/picklist-values/"+master+"/"+name)
			wantUIBody(t, name, code, body, 404, uiNotFound)
		}
	})
	t.Run("refused ids", func(t *testing.T) {
		malformed := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid record ID"}}
		unknown := "012000000000001" + idChecksum("012000000000001")
		code, body := uiPicklists(f, "Account/picklist-values/"+unknown)
		wantUIBody(t, "unknown id", code, body, 404, uiNotFound)
		contact := rtFixture(t, f, "Contact", true, true, false)
		code, body = uiPicklists(f, "Account/picklist-values/"+contact)
		wantUIBody(t, "another object's id", code, body, 404, uiNotFound)
		code, body = uiPicklists(f, "Account/picklist-values/012abc")
		wantUIBody(t, "malformed id", code, body, 400, malformed)
		code, body = uiPicklists(f, "Account/picklist-values/"+f.account)
		wantUIBody(t, "an Account id", code, body, 400, malformed)
		code, body = uiPicklists(f, "NoSuch__c/picklist-values/"+master)
		wantUIBody(t, "unknown object", code, body, 404, uiNotFound)
	})
	t.Run("etag", func(t *testing.T) {
		for _, path := range []string{"object-info/Account/picklist-values/" + master, "object-info/Account/picklist-values/" + master + "/Industry"} {
			w := uiGet(f, path)
			tag := w.Header().Get("ETag")
			if w.Code != 200 || tag == "" || w.Header().Get("Last-Modified") != "" {
				t.Fatal(path, w.Code, w.Header())
			}
			if again := uiGet(f, path, "If-None-Match", tag); again.Code != 304 || again.Body.Len() != 0 {
				t.Fatal(path, again.Code, again.Body.String())
			}
		}
	})
	t.Run("methods and paths", func(t *testing.T) {
		if code, _ := f.do("POST", "ui-api/object-info/Account/picklist-values/"+master, "{}", false); code != 405 {
			t.Fatal(code)
		}
		code, body := uiPicklists(f, "Account/picklist-values/"+master+"/Industry/extra")
		wantUIBody(t, "extra segment", code, body, 404, uiNotServed)
		code, body = uiPicklists(f, "Account/picklist-values/"+master+"//")
		wantUIBody(t, "empty field", code, body, 404, uiNotServed)
	})
}

// uiHiddenPicklists: a picklist field hidden from the caller is absent from
// the map, and its single-field resource answers as an unknown field's; a
// hidden object answers as an unknown one (D99-05, D99-36).
func uiHiddenPicklists(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-picklists", "Standard User")
	master := metadata.MasterRecordTypeID
	ctx := context.Background()
	hide := `UPDATE sc_setup.field_permissions g SET permissions_read=false,permissions_edit=false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User' AND g.tenant_id=p.tenant_id AND g.parent_id=p.permission_set_id AND g.field='Account.Industry'`
	tag, e := f.s.pool.Exec(ctx, hide, f.tenant)
	if e != nil || tag.RowsAffected() == 0 {
		t.Fatal("hide Account.Industry", e)
	}
	if _, e := f.s.pool.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	if code, body := uiPicklists(f.readFixture, "Contact/picklist-values/"+master); code != 200 {
		t.Fatal("the admin reads Contact", code, body)
	}
	contactRT := rtFixture(t, f.readFixture, "Contact", true, true, false)
	f.revoke("Standard User", "Contact")
	if _, body := uiPicklists(f.readFixture, "Account/picklist-values/"+master); uiPicklistMap(t, body)["Industry"] == nil {
		t.Fatal("the admin reads Industry")
	}
	code, body := uiPicklists(other, "Account/picklist-values/"+master)
	if fields := uiPicklistMap(t, body); code != 200 || fields["Industry"] != nil || fields["Type"] == nil {
		t.Fatal("hidden field in the map", code)
	}
	for _, path := range []string{
		"Account/picklist-values/" + master + "/Industry",
		"Account/picklist-values/" + master + "/NoSuch__c",
		"Contact/picklist-values/" + master,
		"NoSuch__c/picklist-values/" + master,
		// The object is checked before the id (D99-05): a hidden object
		// with one of its own record types, and a malformed id on a hidden
		// or an unknown object, answer as an unknown object does.
		"Contact/picklist-values/" + contactRT,
		"NoSuch__c/picklist-values/" + contactRT,
		"Contact/picklist-values/012abc",
		"NoSuch__c/picklist-values/012abc",
	} {
		code, body := uiPicklists(other, path)
		wantUIBody(t, path, code, body, 404, uiNotFound)
	}
}

// uiTenantPicklists: another tenant's record type id answers not found.
func uiTenantPicklists(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	rt := rtFixture(t, g, "Account", true, true, false)
	if code, body := uiPicklists(g, "Account/picklist-values/"+rt); code != 200 {
		t.Fatal(code, body)
	}
	code, body := uiPicklists(f, "Account/picklist-values/"+rt)
	wantUIBody(t, "another tenant's record type", code, body, 404, uiNotFound)
}
