package platform

import (
	"context"
	"strings"
	"testing"
)

// Plan 124: User.FederationIdentifier links a person to an identity provider.
// It is unique in the organization without regard to case (G124-01).
func TestFederationIdentifier(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("fed-other", "Standard User")
	set := func(as readFixture, user, value string) (int, any) {
		return as.do("PATCH", "sobjects/User/"+user, `{"FederationIdentifier":`+value+`}`, false)
	}
	read := func(user string) any {
		t.Helper()
		code, body := f.do("GET", "sobjects/User/"+user+"?fields=FederationIdentifier", "", false)
		if code != 200 {
			t.Fatal(code, body)
		}
		return body.(map[string]any)["FederationIdentifier"]
	}
	fields := `"LastName":"Fed","Alias":"fed","Email":"fed@example.com","ProfileId":"` + f.profileID("Standard User") + `","TimeZoneSidKey":"America/New_York","LocaleSidKey":"en_US","LanguageLocaleKey":"en_US","EmailEncodingKey":"UTF-8"`
	created := f.created("User", `{"Username":"fed.`+f.tenant+`@example.com",`+fields+`,"FederationIdentifier":" Ada@Example.com "}`)
	if got := read(created); got != "Ada@Example.com" {
		t.Fatalf("created with %v", got)
	}
	for _, same := range []string{`"Ada@Example.com"`, `"ada@example.COM"`, `" ada@example.com "`} {
		code, body := set(f.readFixture, other.user, same)
		wantFailure(t, "duplicate "+same, code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
		if _, names := failure(body); len(names) != 1 || names[0] != "FederationIdentifier" ||
			failureMessage(body) != "This Federation ID is already in use. Use a different Federation ID.: SAML Federation ID" {
			t.Fatalf("duplicate %s: %v", same, body)
		}
	}
	code, body := f.do("POST", "sobjects/User", `{"Username":"fed2.`+f.tenant+`@example.com",`+fields+`,"FederationIdentifier":"ADA@example.com"}`, false)
	wantFailure(t, "duplicate on create", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	if code, body = set(f.readFixture, other.user, `"`+strings.Repeat("x", 512)+`"`); code != 204 {
		t.Fatal("512 characters", code, body)
	}
	code, body = set(f.readFixture, other.user, `"`+strings.Repeat("x", 513)+`"`)
	wantFailure(t, "513 characters", code, body, 400, "STRING_TOO_LONG")
	// Empty and blank values clear it; several users can have none.
	for _, empty := range []string{`""`, `"  "`, `null`} {
		if code, body = set(f.readFixture, other.user, `"x"`); code != 204 {
			t.Fatal(code, body)
		}
		if code, body = set(f.readFixture, other.user, empty); code != 204 {
			t.Fatal(empty, code, body)
		}
		if got := read(other.user); got != nil {
			t.Fatalf("after %s: %v", empty, got)
		}
	}
	if code, body = set(other, other.user, `"mine"`); code < 400 || read(other.user) != nil {
		t.Fatal("a user without Manage Users set it", code, body)
	}
	second := newWriteFixture(t)
	if code, body = set(second.readFixture, second.user, `"ada@example.com"`); code != 204 {
		t.Fatal("same value in another organization", code, body)
	}
}

func TestSetFederationID(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("fed-cli", "Standard User")
	ctx := context.Background()
	name := func(user string) (v string) {
		t.Helper()
		if e := f.s.pool.QueryRow(ctx, "SELECT username FROM users WHERE id=$1", user).Scan(&v); e != nil {
			t.Fatal(e)
		}
		return v
	}
	if e := f.s.SetFederationID(ctx, strings.ToUpper(name(f.user)), " Admin@example.com "); e != nil {
		t.Fatal(e)
	}
	stored := func() int {
		return f.setupCount("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND federation_identifier='Admin@example.com'", f.user)
	}
	if stored() != 1 {
		t.Fatal("not stored")
	}
	if e := f.s.SetFederationID(ctx, name(other.user), "admin@EXAMPLE.com"); e == nil || !strings.Contains(e.Error(), "already") {
		t.Fatalf("duplicate: %v", e)
	}
	if e := f.s.SetFederationID(ctx, name(other.user), strings.Repeat("x", 513)); e == nil {
		t.Fatal("513 characters accepted")
	}
	if e := f.s.SetFederationID(ctx, "nobody."+f.tenant+"@example.com", "x"); e == nil {
		t.Fatal("unknown user accepted")
	}
	if e := f.s.SetFederationID(ctx, name(f.user), ""); e != nil || stored() != 0 {
		t.Fatalf("clearing: %v", e)
	}
}
