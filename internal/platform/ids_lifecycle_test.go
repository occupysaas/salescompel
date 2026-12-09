package platform

import (
	"encoding/json"
	"testing"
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
			// Lookup values in create and update bodies.
			contact := f.created("Contact", `{"LastName":"L","AccountId":"`+form(acct)+`"}`)
			if got := f.one("SELECT AccountId FROM Contact WHERE Id='"+contact+"'", "AccountId"); got != acct {
				t.Fatal("create lookup", got)
			}
			other := f.created("Account", `{"Name":"Other"}`)
			code, body = f.do("PATCH", "sobjects/Contact/"+form(contact), `{"AccountId":"`+form(other)+`"}`, false)
			wantStatus(t, "update lookup", code, 204, body)
			if got := f.one("SELECT AccountId FROM Contact WHERE Id='"+contact+"'", "AccountId"); got != other {
				t.Fatal("update lookup", got)
			}
			code, body = f.do("DELETE", "sobjects/Contact/"+form(contact), "", false)
			wantStatus(t, "delete", code, 204, body)
		})
	})
	t.Run("composite", func(t *testing.T) {
		forEachForm(t, func(t *testing.T, f writeFixture, form func(string) string) {
			acct := f.account
			base := "/services/data/v65.0/sobjects/"
			req := `{"allOrNone":true,"compositeRequest":[` +
				`{"method":"POST","url":"` + base + `Account","referenceId":"a","body":{"Name":"Ref"}},` +
				`{"method":"POST","url":"` + base + `Contact","referenceId":"c","body":{"LastName":"C","AccountId":"` + form(acct) + `"}},` +
				`{"method":"PATCH","url":"` + base + `Contact/@{c.id}","referenceId":"u","body":{"AccountId":"@{a.id}"}},` +
				`{"method":"GET","url":"` + base + `Account/` + form(acct) + `?fields=Id,Name","referenceId":"g"},` +
				`{"method":"PATCH","url":"` + base + `Account/` + form(acct) + `","referenceId":"p","body":{"Name":"P"}},` +
				`{"method":"DELETE","url":"` + base + `Contact/@{c.id}","referenceId":"d"}]}`
			code, body := f.do("POST", "composite", req, false)
			wantStatus(t, "composite", code, 200, body)
			for _, r := range body.(map[string]any)["compositeResponse"].([]any) {
				m := r.(map[string]any)
				if st := m["httpStatusCode"].(float64); st >= 300 {
					t.Fatal("subrequest", m)
				}
				if m["referenceId"] == "g" && m["body"].(map[string]any)["Id"] != acct {
					t.Fatal("canonical id", m)
				}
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
			code, body = f.do("PATCH", "composite/sobjects", `{"allOrNone":true,"records":[{"attributes":{"type":"Account"},"id":"`+form(acct)+`","Name":"Co"}]}`, false)
			if list, _ = body.([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["success"] != true || list[0].(map[string]any)["id"] != acct {
				t.Fatal("collection update", code, body)
			}
			code, body = f.do("POST", "composite/sobjects", `{"allOrNone":true,"records":[{"attributes":{"type":"Contact"},"LastName":"K","AccountId":"`+form(acct)+`"}]}`, false)
			if list, _ = body.([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["success"] != true {
				t.Fatal("collection create", code, body)
			}
			code, body = f.do("DELETE", "composite/sobjects?ids="+form(two), "", false)
			if list, _ = body.([]any); code != 200 || len(list) != 1 || list[0].(map[string]any)["success"] != true || list[0].(map[string]any)["id"] != two {
				t.Fatal("collection delete", code, body)
			}
		})
	})
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
