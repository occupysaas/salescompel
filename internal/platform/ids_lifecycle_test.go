package platform

import (
	"encoding/json"
	"net/url"
	"testing"

	"salescompel/internal/recordid"
)

// idForms returns the 15-character form and the 18-character form with the
// suffix case swapped. Both must be accepted; responses carry the canonical id.
func idForms(id string) map[string]string {
	swapped := []byte(id[15:])
	for i, c := range swapped {
		if c >= 'A' && c <= 'Z' {
			swapped[i] = c + 32
		} else if c >= 'a' && c <= 'z' {
			swapped[i] = c - 32
		}
	}
	return map[string]string{"15": id[:15], "18-swapped": id[:15] + string(swapped)}
}

// forEachForm runs fn once per id form, each with fresh records.
func forEachForm(t *testing.T, fn func(t *testing.T, f writeFixture, form func(id string) string)) {
	for name := range idForms("001000000000000AAA") {
		t.Run(name, func(t *testing.T) {
			f := newWriteFixture(t)
			fn(t, f, func(id string) string { return idForms(id)[name] })
		})
	}
}

func wantStatus(t *testing.T, label string, got, want int, body any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: %d %v", label, got, body)
	}
}

func idsOf(t *testing.T, body any) []string {
	t.Helper()
	m, _ := body.(map[string]any)
	var out []string
	for _, r := range m["records"].([]any) {
		out = append(out, r.(map[string]any)["Id"].(string))
	}
	return out
}

// field reads one field of a record by canonical id.
func (f readFixture) field(object, id, name string) string {
	f.t.Helper()
	return f.one("SELECT "+name+" FROM "+object+" WHERE Id='"+id+"'", name)
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", v)
	}
	return m
}

func TestIDFormsEverywhere(t *testing.T) {
	t.Run("rest", func(t *testing.T) {
		forEachForm(t, func(t *testing.T, f writeFixture, form func(string) string) {
			acct := f.account
			code, body := f.do("GET", "sobjects/Account/"+form(acct)+"?fields=Id,Name", "", false)
			if m, _ := body.(map[string]any); code != 200 || m["Id"] != acct {
				t.Fatal("read", code, body)
			}
			code, body = f.do("PATCH", "sobjects/Account/"+form(acct), `{"Name":"Renamed"}`, false)
			wantStatus(t, "update", code, 204, body)
			if got := f.field("Account", acct, "Name"); got != "Renamed" {
				t.Fatal("update not applied to canonical record", got)
			}
			// Lookup values in create and update bodies.
			contact := f.created("Contact", `{"LastName":"L","AccountId":"`+form(acct)+`"}`)
			if got := f.field("Contact", contact, "AccountId"); got != acct {
				t.Fatal("create lookup", got)
			}
			other := f.created("Account", `{"Name":"Other"}`)
			code, body = f.do("PATCH", "sobjects/Contact/"+form(contact), `{"AccountId":"`+form(other)+`"}`, false)
			wantStatus(t, "update lookup", code, 204, body)
			if got := f.field("Contact", contact, "AccountId"); got != other {
				t.Fatal("update lookup", got)
			}
			code, body = f.do("DELETE", "sobjects/Contact/"+form(contact), "", false)
			wantStatus(t, "delete", code, 204, body)
			code, body = f.do("GET", "queryAll?q="+url.QueryEscape("SELECT Id,IsDeleted FROM Contact WHERE Id='"+contact+"'"), "", false)
			recs, _ := asMap(t, body)["records"].([]any)
			if code != 200 || len(recs) != 1 || recs[0].(map[string]any)["IsDeleted"] != true {
				t.Fatal("delete not applied to canonical record", code, body)
			}
		})
	})
	t.Run("composite", func(t *testing.T) {
		forEachForm(t, func(t *testing.T, f writeFixture, form func(string) string) {
			acct := f.account
			base := "/services/data/v65.0/sobjects/"
			req := `{"allOrNone":true,"compositeRequest":[` +
				`{"method":"POST","url":"` + base + `Account","referenceId":"a","body":{"Name":"Ref"}},` +
				`{"method":"POST","url":"` + base + `Contact","referenceId":"c1","body":{"LastName":"C1","AccountId":"` + form(acct) + `"}},` +
				`{"method":"POST","url":"` + base + `Contact","referenceId":"c2","body":{"LastName":"C2"}},` +
				`{"method":"POST","url":"` + base + `Contact","referenceId":"c3","body":{"LastName":"C3"}},` +
				`{"method":"PATCH","url":"` + base + `Contact/@{c2.id}","referenceId":"u","body":{"AccountId":"@{a.id}"}},` +
				`{"method":"GET","url":"` + base + `Account/` + form(acct) + `?fields=Id,Name","referenceId":"g"},` +
				`{"method":"PATCH","url":"` + base + `Account/` + form(acct) + `","referenceId":"p","body":{"Name":"P"}},` +
				`{"method":"DELETE","url":"` + base + `Contact/@{c3.id}","referenceId":"d"}]}`
			code, body := f.do("POST", "composite", req, false)
			wantStatus(t, "composite", code, 200, body)
			got := map[string]map[string]any{}
			for _, r := range body.(map[string]any)["compositeResponse"].([]any) {
				m := r.(map[string]any)
				if st := m["httpStatusCode"].(float64); st >= 300 {
					t.Fatal("subrequest", m)
				}
				got[m["referenceId"].(string)] = m
			}
			if asMap(t, got["g"]["body"])["Id"] != acct {
				t.Fatal("read id", got["g"])
			}
			canon := func(v any) string {
				id, _ := v.(string)
				if len(id) != 18 || id != recordIDCanonical(id) {
					t.Fatalf("not a canonical 18-character id: %v", v)
				}
				return id
			}
			var newID = map[string]string{}
			for _, ref := range []string{"a", "c1", "c2", "c3"} {
				newID[ref] = canon(asMap(t, got[ref]["body"])["id"])
			}
			if got["u"]["httpStatusCode"].(float64) != 204 || got["p"]["httpStatusCode"].(float64) != 204 || got["d"]["httpStatusCode"].(float64) != 204 {
				t.Fatal("patch/delete statuses", got)
			}
			if v := f.field("Contact", newID["c1"], "AccountId"); v != acct {
				t.Fatal("composite create lookup", v)
			}
			if v := f.field("Contact", newID["c2"], "AccountId"); v != newID["a"] {
				t.Fatal("composite patch lookup from @{a.id}", v)
			}
			if v := f.field("Account", acct, "Name"); v != "P" {
				t.Fatal("composite patch not applied", v)
			}
			code, body = f.do("GET", "queryAll?q="+url.QueryEscape("SELECT Id,IsDeleted FROM Contact WHERE Id='"+newID["c3"]+"'"), "", false)
			if recs, _ := asMap(t, body)["records"].([]any); code != 200 || len(recs) != 1 || recs[0].(map[string]any)["IsDeleted"] != true {
				t.Fatal("composite delete", code, body)
			}
		})
	})
	t.Run("collections", func(t *testing.T) {
		forEachForm(t, func(t *testing.T, f writeFixture, form func(string) string) {
			acct := f.account
			two := f.created("Account", `{"Name":"Two"}`)
			code, body := f.do("GET", "composite/sobjects/Account?fields=Id,Name&ids="+form(acct)+","+form(two), "", false)
			list, _ := body.([]any)
			if code != 200 || len(list) != 2 || list[0] == nil || list[0].(map[string]any)["Id"] != acct || list[1].(map[string]any)["Id"] != two {
				t.Fatal("collection read", code, body)
			}
			// PATCH carries a lookup value in the tested form.
			contact := f.created("Contact", `{"LastName":"P"}`)
			code, body = f.do("PATCH", "composite/sobjects", `{"allOrNone":true,"records":[{"attributes":{"type":"Contact"},"id":"`+form(contact)+`","AccountId":"`+form(two)+`"}]}`, false)
			if list, _ = body.([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["success"] != true || list[0].(map[string]any)["id"] != contact {
				t.Fatal("collection update", code, body)
			}
			if got := f.field("Contact", contact, "AccountId"); got != two {
				t.Fatal("collection update lookup", got)
			}
			code, body = f.do("POST", "composite/sobjects", `{"allOrNone":true,"records":[{"attributes":{"type":"Contact"},"LastName":"K","AccountId":"`+form(acct)+`"}]}`, false)
			if list, _ = body.([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["success"] != true {
				t.Fatal("collection create", code, body)
			}
			created, _ := list[0].(map[string]any)["id"].(string)
			if len(created) != 18 || created != recordIDCanonical(created) {
				t.Fatal("collection create id not canonical", created)
			}
			if got := f.field("Contact", created, "AccountId"); got != acct {
				t.Fatal("collection create lookup", got)
			}
			code, body = f.do("DELETE", "composite/sobjects?ids="+form(two), "", false)
			if list, _ = body.([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["success"] != true || list[0].(map[string]any)["id"] != two {
				t.Fatal("collection delete", code, body)
			}
		})
	})
}

// recordIDCanonical returns the 18-character form of a 15- or 18-character id.
func recordIDCanonical(id string) string {
	out, err := recordid.Normalize(id[:3], id)
	if err != nil {
		return ""
	}
	return out
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
