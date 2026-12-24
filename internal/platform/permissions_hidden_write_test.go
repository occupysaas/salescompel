package platform

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestHiddenWriteFieldLooksMissing: a field the caller can't read, named in a
// create or update body, gets the status and body an unknown field gets,
// also when another value of the body would be refused by a later check
// (D33-04). Each body is sent once with the hidden Compat_Text__c and once
// with the unknown Compat_Nope__c; the two answers must match byte for byte
// once the name is replaced.
func TestHiddenWriteFieldLooksMissing(t *testing.T) {
	f := newWriteFixture(t)
	std := f.newUser("std", "Standard User")
	cases := []struct{ name, method, path, body string }{
		{"update", "PATCH", "sobjects/Account/" + f.account, `{"<F>":"y"}`},
		{"create", "POST", "sobjects/Account", `{"Name":"x","<F>":"y"}`},
		{"update with a bad record type", "PATCH", "sobjects/Account/" + f.account, `{"RecordTypeId":"bad","<F>":"y"}`},
		{"create with a bad owner", "POST", "sobjects/Account", `{"Name":"x","OwnerId":"bad","<F>":"y"}`},
		{"create with a bad parent", "POST", "sobjects/Account", `{"Name":"x","ParentId":"001000000000000AAA","<F>":"y"}`},
	}
	answer := func(c struct{ name, method, path, body string }, field string) (int, string) {
		code, body := std.do(c.method, c.path, strings.ReplaceAll(c.body, "<F>", field), false)
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return code, strings.ReplaceAll(string(raw), field, "<F>")
	}
	want := `[{"errorCode":"INVALID_FIELD","fields":["<F>"],"message":"Field is unavailable"}]`
	for _, c := range cases {
		hiddenCode, hidden := answer(c, "Compat_Text__c")
		unknownCode, unknown := answer(c, "Compat_Nope__c")
		if hiddenCode != unknownCode || hidden != unknown {
			t.Errorf("%s: hidden %d %s, unknown %d %s", c.name, hiddenCode, hidden, unknownCode, unknown)
		}
		if hiddenCode != 400 || hidden != want {
			t.Errorf("%s: hidden %d %s, want 400 %s", c.name, hiddenCode, hidden, want)
		}
	}
}
