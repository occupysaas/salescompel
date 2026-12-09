package platform

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// An audit field in a create, update, upsert, Composite or Collections write
// is refused with the observed error object (D30-06) and nothing is written.
func TestAuditFieldRefusalOnEveryWritePath(t *testing.T) {
	c := newColl(t)
	const message = "Unable to create/update fields: CreatedDate, LastModifiedDate. Please check the security settings of this field and verify that it is read/write for your profile or permission set."
	audit := `"CreatedDate":"2020-01-01T00:00:00.000+0000","LastModifiedDate":"2020-01-01T00:00:00.000+0000"`
	checkList := func(where string, out any) {
		t.Helper()
		list, _ := out.([]any)
		if len(list) != 1 {
			t.Fatal(where, out)
		}
		e, _ := list[0].(map[string]any)
		fields, _ := e["fields"].([]any)
		if e["errorCode"] != "INVALID_FIELD_FOR_INSERT_UPDATE" || e["message"] != message || fmt.Sprint(fields) != "[CreatedDate LastModifiedDate]" {
			t.Fatal(where, e)
		}
	}
	code, out := c.call("POST", "sobjects/Account", `{"Name":"A31 audit",`+audit+`}`)
	if code != 400 {
		t.Fatal(code, out)
	}
	checkList("create", out)
	id := c.items(c.call("POST", "composite/sobjects", `{"records":[{"attributes":{"type":"Account"},"Name":"A31 audit base"}]}`))[0]["id"].(string)
	code, out = c.call("PATCH", "sobjects/Account/"+id, `{`+audit+`}`)
	if code != 400 {
		t.Fatal(code, out)
	}
	checkList("update", out)
	code, out = c.call("PATCH", "sobjects/Account/Compat_Key__c/a31-audit-"+c.a.Tenant, `{"Name":"A31 up",`+audit+`}`)
	if code != 400 {
		t.Fatal(code, out)
	}
	checkList("upsert", out)
	code, out = c.call("POST", "composite", `{"allOrNone":false,"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"a","body":{"Name":"A31 comp",`+audit+`}}]}`)
	sub, _ := out.(map[string]any)["compositeResponse"].([]any)
	if code != 200 || len(sub) != 1 {
		t.Fatal(code, out)
	}
	one, _ := sub[0].(map[string]any)
	if one["httpStatusCode"] != float64(400) {
		t.Fatal(one)
	}
	checkList("composite", one["body"])
	got := c.items(c.call("POST", "composite/sobjects", `{"records":[{"attributes":{"type":"Account"},"Name":"A31 coll",`+audit+`}]}`))[0]
	errs, _ := got["errors"].([]any)
	first, _ := errs[0].(map[string]any)
	if got["success"] != false || len(errs) != 1 || first["statusCode"] != "INVALID_FIELD_FOR_INSERT_UPDATE" || first["message"] != message || fmt.Sprint(first["fields"]) != "[CreatedDate LastModifiedDate]" {
		t.Fatal(got)
	}
	for _, name := range []string{"A31 audit", "A31 up", "A31 comp", "A31 coll"} {
		if n := c.named(c.a, name); n != 0 {
			t.Fatal(name, n)
		}
	}
}

// Load mode (Plan 45) is set only by internal/load: no header and no body
// field of a REST request turns it on, so CreatedDate stays refused.
func TestLoadModeUnreachableFromREST(t *testing.T) {
	c := newColl(t)
	body := `{"Name":"P45 load","CreatedDate":"2019-03-04T05:06:07.000Z"}`
	for _, header := range []string{"Load", "X-SalesCompel-Load", "Sforce-Load"} {
		r := httptest.NewRequest("POST", apiBase+"sobjects/Account", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+c.token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(header, "true")
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		var out any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 400 || errorCode(out) != "INVALID_FIELD_FOR_INSERT_UPDATE" {
			t.Fatal(header, w.Code, w.Body.String())
		}
	}
	for _, field := range []string{"Load", "load"} {
		code, out := c.call("POST", "sobjects/Account", `{"Name":"P45 load","`+field+`":true,"CreatedDate":"2019-03-04T05:06:07.000Z"}`)
		if code != 400 || errorCode(out) == "" {
			t.Fatal(field, code, out)
		}
	}
	if n := c.named(c.a, "P45 load"); n != 0 {
		t.Fatal("created", n)
	}
}
