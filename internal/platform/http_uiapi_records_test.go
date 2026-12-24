package platform

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// The fixed bodies of Plan 99 (D99-04): they never repeat the request, so a
// hidden and an unknown target compare equal byte for byte.
var (
	uiNotFound     = []any{map[string]any{"errorCode": "NOT_FOUND", "message": "The requested resource does not exist"}}
	uiFieldRefused = []any{map[string]any{"errorCode": "INVALID_FIELD", "message": "Field is unavailable"}}
	uiNotServed    = []any{map[string]any{"errorCode": "NOT_FOUND", "message": "Resource not implemented by this candidate"}}
)

// uiGet sends GET ui-api/<path> as f with the given header name and value
// pairs and returns the recorder, for the headers of the answer.
func uiGet(f readFixture, path string, headers ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest("GET", apiBase+"ui-api/"+path, nil)
	r.Header.Set("Authorization", "Bearer "+f.token)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

// uiRecord reads ui-api/records/<id>?<query> as f.
func uiRecord(f readFixture, id, query string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/records/"+id+"?"+query, "", false)
}

// uiFields is the fields map of a Record body.
func uiFields(t *testing.T, body any) map[string]any {
	t.Helper()
	rec, _ := body.(map[string]any)
	fields, ok := rec["fields"].(map[string]any)
	if !ok {
		t.Fatalf("no fields: %v", body)
	}
	return fields
}

// wantUIBody fails unless the answer has status and exactly the body want.
func wantUIBody(t *testing.T, what string, code int, body any, status int, want []any) {
	t.Helper()
	if code != status || !reflect.DeepEqual(body, want) {
		t.Fatalf("%s: %d %v, want %d %v", what, code, body, status, want)
	}
}

func TestUIRecordRead(t *testing.T) {
	f := newReadFixture(t)
	t.Run("fields", func(t *testing.T) {
		code, body := uiRecord(f, f.account, "fields=Account.Name")
		rec, _ := body.(map[string]any)
		if code != 200 {
			t.Fatal(code, body)
		}
		keys := make([]string, 0, len(rec))
		for k := range rec {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		want := []string{"apiName", "childRelationships", "eTag", "fields", "id", "lastModifiedById", "lastModifiedDate", "recordTypeId", "recordTypeInfo", "systemModstamp", "weakEtag"}
		if !reflect.DeepEqual(keys, want) {
			t.Fatal(keys)
		}
		// D99-19: Account has no record types unless one is created.
		if rec["apiName"] != "Account" || rec["id"] != f.account || rec["recordTypeId"] != nil || rec["recordTypeInfo"] != nil {
			t.Fatal(rec)
		}
		if children, ok := rec["childRelationships"].(map[string]any); !ok || len(children) != 0 {
			t.Fatal(rec)
		}
		if _, ok := rec["weakEtag"].(float64); !ok {
			t.Fatal(rec)
		}
		if s, _ := rec["lastModifiedDate"].(string); s == "" {
			t.Fatal(rec)
		}
		fields := uiFields(t, body)
		name, ok := fields["Name"].(map[string]any)
		_, hasDisplay := name["displayValue"]
		if len(fields) != 1 || !ok || name["value"] != "Read fixture" || !hasDisplay || name["displayValue"] != nil {
			t.Fatal(fields)
		}
	})
	t.Run("optional parent", func(t *testing.T) {
		code, body := uiRecord(f, f.account, "optionalFields=Account.Owner.Name")
		if code != 200 {
			t.Fatal(code, body)
		}
		owner, _ := uiFields(t, body)["Owner"].(map[string]any)
		parent, _ := owner["value"].(map[string]any)
		parentFields, _ := parent["fields"].(map[string]any)
		name, _ := parentFields["Name"].(map[string]any)
		if parent["apiName"] != "User" || parent["id"] != f.user || name["value"] == nil || owner["displayValue"] != nil {
			t.Fatal(body)
		}
	})
	t.Run("layout", func(t *testing.T) {
		// The default Account layout places Name first (TestDescribeLayoutsShape).
		code, body := uiRecord(f, f.account, "layoutTypes=Full&modes=View,Edit")
		if name, _ := uiFields(t, body)["Name"].(map[string]any); code != 200 || name["value"] != "Read fixture" {
			t.Fatal(code, body)
		}
		// Each mode reads the fields layout/{object} places in it: Create
		// leaves out the fields no one can create (D99-15, D99-38).
		sizes := map[string]int{}
		for _, mode := range []string{"Edit", "Create"} {
			_, l := uiLayout(f, "Account?mode="+mode)
			want := slices.Sorted(maps.Keys(uiLayoutFields(t, l)))
			code, body := uiRecord(f, f.account, "layoutTypes=Full&modes="+mode)
			got := slices.Sorted(maps.Keys(uiFields(t, body)))
			if code != 200 || !slices.Equal(got, want) {
				t.Fatal(mode, code, got, want)
			}
			sizes[mode] = len(got)
		}
		if sizes["Create"] >= sizes["Edit"] {
			t.Fatal("the Account layout has no field Create leaves out", sizes)
		}
	})
	t.Run("etag", func(t *testing.T) {
		path := "records/" + f.account + "?fields=Account.Name"
		w := uiGet(f, path)
		etag := w.Header().Get("ETag")
		if w.Code != 200 || !regexp.MustCompile(`^"[0-9a-f]{16}"$`).MatchString(etag) {
			t.Fatal(w.Code, etag, w.Body.String())
		}
		if _, err := http.ParseTime(w.Header().Get("Last-Modified")); err != nil {
			t.Fatal("Last-Modified", w.Header().Get("Last-Modified"), err)
		}
		if again := uiGet(f, path); again.Code != 200 || again.Header().Get("ETag") != etag {
			t.Fatal("tag of an unchanged record changed", again.Header().Get("ETag"), etag)
		}
		if w := uiGet(f, path, "If-None-Match", etag); w.Code != 304 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w := uiGet(f, path, "If-None-Match", `"0000000000000000"`); w.Code != 200 || w.Body.Len() == 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w := uiGet(f, "records/"+f.account+"?fields=Account.Name,Account.Compat_Text__c"); w.Code != 200 || w.Header().Get("ETag") == etag {
			t.Fatal("another body kept the tag", w.Code, w.Header().Get("ETag"))
		}
	})
	t.Run("updateMru", func(t *testing.T) {
		forgetViews(t, f)
		if code, body := uiRecord(f, f.account, "fields=Account.Name"); code != 200 {
			t.Fatal(code, body)
		}
		if ids := recentIDs(t, f, ""); slices.Contains(ids, f.account) {
			t.Fatal("viewed without updateMru", ids)
		}
		if code, body := uiRecord(f, f.account, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
		if ids := recentIDs(t, f, ""); !slices.Contains(ids, f.account) {
			t.Fatal("not viewed with updateMru", ids)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		code, body := uiRecord(f, "001xyz", "fields=Account.Name")
		wantFailure(t, "malformed id", code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		if strings.Contains(stringJSON(body), "001xyz") {
			t.Fatal("id echoed", body)
		}
		code, body = f.do("GET", "ui-api/records/"+f.account, "", false)
		wantFailure(t, "no selection", code, body, 400, "INVALID_INPUT")
	})
	t.Run("routes", func(t *testing.T) {
		for _, path := range []string{"ui-api", "ui-api/records", "ui-api/nothing", "ui-api/records/" + f.account + "/more"} {
			code, body := f.do("GET", path, "", false)
			wantUIBody(t, path, code, body, 404, uiNotServed)
		}
		code, body := f.do("POST", "ui-api/records/"+f.account+"?fields=Account.Name", "{}", false)
		wantFailure(t, "POST", code, body, 405, "METHOD_NOT_ALLOWED")
	})
	t.Run("composite", func(t *testing.T) {
		// D99-41: a ui-api subrequest keeps the answer of an unserved path.
		code, body := f.do("POST", "composite", `{"allOrNone":false,"compositeRequest":[{"method":"GET","url":"/services/data/v65.0/ui-api/records/`+f.account+`","referenceId":"r"}]}`, false)
		status, _ := compositeFailure(t, code, body)
		if status != 404 {
			t.Fatal(status, body)
		}
	})
}

func TestUIHiddenLooksMissing(t *testing.T) {
	t.Run("objects", uiHiddenObjects)
	t.Run("picklists", uiHiddenPicklists)
	t.Run("layouts", uiHiddenLayouts)
	t.Run("records", func(t *testing.T) {
		f := newWriteFixture(t)
		contact := f.created("Contact", `{"LastName":"Hidden object"}`)
		flowView, _ := deployFlowVersions(t, f.readFixture, "UI_Hidden_Flow", "One")
		setOWD(t, f, "Account", "None")
		other := f.newUser("ui-hidden", "Standard User")
		mine := other.created("Account", `{"Name":"Visible to other"}`)
		// Each target exists: the admin reads it.
		for _, id := range []string{f.account, contact, mine} {
			if code, body := uiRecord(f.readFixture, id, "optionalFields=Account.Name"); code != 200 {
				t.Fatal(id, code, body)
			}
		}
		if code, body := uiRecord(f.readFixture, mine, "fields=Account.Compat_Text__c"); code != 200 {
			t.Fatal("admin reads the field", code, body)
		}
		f.revoke("Standard User", "Contact")
		unknownPrefix := "zZz000000000001" + idChecksum("zZz000000000001")
		unknownAccount := "001000000000001" + idChecksum("001000000000001")
		for _, c := range []struct{ what, id string }{
			{"unknown prefix", unknownPrefix},
			{"hidden object", contact},
			{"record hidden by sharing", f.account},
			{"unknown id", unknownAccount},
			{"flow view, not retrieveable", flowView},
		} {
			for _, q := range []string{"fields=Account.Name", "optionalFields=Account.Name"} {
				code, body := uiRecord(other, c.id, q)
				wantUIBody(t, c.what+" "+q, code, body, 404, uiNotFound)
			}
		}
		code, hidden := uiRecord(other, mine, "fields=Account.Compat_Text__c")
		wantUIBody(t, "hidden field", code, hidden, 400, uiFieldRefused)
		code, unknown := uiRecord(other, mine, "fields=Account.NoSuch__c")
		wantUIBody(t, "unknown field", code, unknown, 400, uiFieldRefused)
		// In optionalFields both are left out (D99-12).
		code, body := uiRecord(other, mine, "optionalFields=Account.Name,Account.Compat_Text__c,Account.NoSuch__c")
		if fields := uiFields(t, body); code != 200 || len(fields) != 1 || fields["Name"] == nil {
			t.Fatal(code, body)
		}
	})
}

func TestUIRecordHiddenPaths(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-paths", "Standard User")
	account := other.created("Account", `{"Name":"Path account"}`)
	contact := other.created("Contact", `{"LastName":"Path","AccountId":"`+account+`"}`)
	const through = "Contact.Account.Owner.Name"
	t.Run("hidden last hop", func(t *testing.T) {
		code, body := uiRecord(other, contact, "optionalFields=Contact.Account.Name,Contact.Account.Compat_Text__c")
		parent, _ := uiFields(t, body)["Account"].(map[string]any)
		value, _ := parent["value"].(map[string]any)
		nested, _ := value["fields"].(map[string]any)
		if _, leaked := nested["Compat_Text__c"]; code != 200 || nested["Name"] == nil || leaked {
			t.Fatal(code, body)
		}
		code, body = uiRecord(other, contact, "fields=Contact.Account.Compat_Text__c")
		wantUIBody(t, "hidden last hop in fields", code, body, 400, uiFieldRefused)
	})
	if code, body := uiRecord(other, contact, "optionalFields="+through); code != 200 || uiFields(t, body)["Account"] == nil {
		t.Fatal("visible path", code, body)
	}
	hideStandardField(t, f, "Contact.AccountId")
	t.Run("hidden middle hop", func(t *testing.T) {
		code, body := uiRecord(other, contact, "fields=Contact.LastName&optionalFields=Contact.Account.Name,"+through)
		fields := uiFields(t, body)
		_, hasAccount := fields["Account"]
		_, hasAccountID := fields["AccountId"]
		if code != 200 || fields["LastName"] == nil || hasAccount || hasAccountID {
			t.Fatal(code, body)
		}
		for _, name := range []string{"Contact.Account.Name", through} {
			code, body := uiRecord(other, contact, "fields="+name)
			wantUIBody(t, name, code, body, 400, uiFieldRefused)
		}
	})
}

func TestUIRefusedOptions(t *testing.T) {
	t.Run("reads", func(t *testing.T) {
		f := newReadFixture(t)
		// D99-16: refused before any query, so nothing is taken for empty.
		for _, q := range []string{"fields=Account.Name&childRelationships=Account.Contacts", "fields=Account.Name&pageSize=5", "layoutTypes=Compact"} {
			code, body := uiRecord(f, f.account, q)
			wantFailure(t, q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		}
	})
}

// TestUIEngineErrorsMapped: no query built from the seeded catalog passes
// CheckPaths and is refused by the engine, so the mapping is tested on its
// own: a refused query is the fixed INVALID_FIELD, anything else the fixed
// 500, and the engine's text never reaches the body (D99-04, D99-10).
func TestUIEngineErrorsMapped(t *testing.T) {
	t.Parallel()
	refused, failed := uiQueryError(fmt.Errorf("bind: %w", problem(400, "QUERY_TOO_COMPLICATED", "too many joined objects")))
	entry := uiErrorEntry(refused)
	if failed != nil || entry.StatusCode != 400 || !reflect.DeepEqual(entry, uiErrorEntry(uiapi.InvalidField())) {
		t.Fatal(refused, failed)
	}
	if text := stringJSON(entry.Result); text != `[{"errorCode":"INVALID_FIELD","message":"Field is unavailable"}]` {
		t.Fatal(text)
	}
	for _, err := range []error{
		problem(500, "INTERNAL_ERROR", "relation sc_records.private_table does not exist"),
		problem(403, "INSUFFICIENT_ACCESS", "Account.Compat_Text__c"),
		errors.New("connection reset while reading Compat_Text__c"),
	} {
		refused, failed := uiQueryError(err)
		entry := uiErrorEntry(failed)
		if text := stringJSON(entry.Result); refused != nil || entry.StatusCode != 500 || text != `[{"errorCode":"INTERNAL_ERROR","message":"Request failed"}]` {
			t.Fatal(err, refused, text)
		}
	}
}

func TestUITenantIsolation(t *testing.T) {
	t.Run("records", func(t *testing.T) {
		f, g := newReadFixture(t), newReadFixture(t)
		if f.tenant == g.tenant {
			t.Fatal("one tenant", f.tenant)
		}
		if code, body := uiRecord(g, g.account, "fields=Account.Name"); code != 200 {
			t.Fatal(code, body)
		}
		code, body := uiRecord(f, g.account, "fields=Account.Name")
		wantUIBody(t, "another tenant's id", code, body, 404, uiNotFound)
		// In a batch, the other tenant's id is the fixed 404 entry beside
		// f's own record.
		results, hasErrors := uiBatchResults(t, f, []string{f.account, g.account}, "fields=Account.Name")
		if status, _ := uiEntry(t, results, 0); status != 200 || len(results) != 2 || !hasErrors {
			t.Fatal(results, hasErrors)
		}
		if !reflect.DeepEqual(results[1], map[string]any{"statusCode": float64(404), "result": uiNotFound}) {
			t.Fatal("another tenant's id in a batch", results[1])
		}
	})
	t.Run("picklists", uiTenantPicklists)
	t.Run("layouts", uiTenantLayouts)
}

// TestUIEngineErrorsMappedOnRead: a refusal of the engine on the read path
// itself reaches the caller as the fixed INVALID_FIELD. A describe that names
// a field the catalog lacks lets the path pass the checks, so the binder
// refuses the query; the engine's own error would name that field.
func TestUIEngineErrorsMappedOnRead(t *testing.T) {
	f := newReadFixture(t)
	p := Principal{Tenant: f.tenant, User: f.user}
	if e := f.s.authorize(t.Context(), &p); e != nil {
		t.Fatal(e)
	}
	name := uiapi.Path{Object: "Account", Hops: []string{"Name"}}
	forgedPath := uiapi.Path{Object: "Account", Hops: []string{"NoSuch__c"}}
	err := f.s.within(t.Context(), p, func(s *Store, p Principal) error {
		real := uiDescriber(p)
		found, refused, err := s.uiReadObject(t.Context(), p, "Account", []string{f.account}, []uiapi.Path{name}, real, false)
		if err != nil || refused != nil || found[strings.ToLower(f.account)] == nil {
			t.Fatal("control read", found, refused, err)
		}
		forged := func(object string) (records.Object, bool) {
			o, ok := real(object)
			if ok && object == "Account" {
				o.Fields = append(slices.Clone(o.Fields), metadata.Field{Name: "NoSuch__c", Type: "string"})
			}
			return o, ok
		}
		found, refused, err = s.uiReadObject(t.Context(), p, "Account", []string{f.account}, []uiapi.Path{name, forgedPath}, forged, false)
		if err != nil || found != nil || !reflect.DeepEqual(uiErrorEntry(refused), uiErrorEntry(uiapi.InvalidField())) {
			t.Fatal("forged read", found, refused, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestUIRecordType: a record of an object with record types carries its
// record type and that type's recordTypeInfo; a record without one carries
// the master record type (D99-19).
func TestUIRecordType(t *testing.T) {
	f := newReadFixture(t)
	rt := rtFixture(t, f, "Account", true, true, true)
	code, body := f.do("POST", "sobjects/Account", `{"Name":"Typed","RecordTypeId":"`+rt+`"}`, false)
	if code != 201 {
		t.Fatal(code, body)
	}
	typed := body.(map[string]any)["id"].(string)
	for _, c := range []struct {
		id, rt string
		info   map[string]any
	}{
		{typed, rt, map[string]any{"available": true, "defaultRecordTypeMapping": true, "master": false, "name": rt, "recordTypeId": rt}},
		{f.account, metadata.MasterRecordTypeID, map[string]any{"available": false, "defaultRecordTypeMapping": false, "master": true, "name": "Master", "recordTypeId": metadata.MasterRecordTypeID}},
	} {
		code, body := uiRecord(f, c.id, "fields=Account.Name")
		rec, _ := body.(map[string]any)
		if code != 200 || rec["recordTypeId"] != c.rt || !reflect.DeepEqual(rec["recordTypeInfo"], c.info) {
			t.Fatal(c.id, code, body)
		}
	}
}
