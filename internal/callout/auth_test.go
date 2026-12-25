// Tests of the credential's authorization and values without a database:
// Basic and legacy Password, $Credential values of a Custom credential,
// merge fields in a body and in a caller's header. Tests print only whether
// a marker was found, never a secret.
package callout

import (
	"encoding/base64"
	"net/http"
	"testing"
)

func basic(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func TestBasicAndLegacyPassword(t *testing.T) {
	t.Parallel()
	srv := startEcho(t)
	basicCred := secured(srv.URL, protoBasic, sec("username", "svc-user"), sec("Password", secretMarker))
	basicCred.Named.GenerateAuthorizationHeader = true
	src := &fakeSource{tenants: map[string]*Loaded{"basic": basicCred, "legacy": legacyPassword(srv.URL, "legacy-user", secretMarker)}}
	r := newRuntime(t, src, srv.testServer)

	for tenant, user := range map[string]string{"basic": "svc-user", "legacy": "legacy-user"} {
		if _, err := doCall(t, r, Call{Tenant: tenant}); err != nil {
			t.Fatalf("%s: %s", tenant, kindOf(err))
		}
		if got := srv.last().header.Get("Authorization"); got != basic(user, secretMarker) {
			t.Errorf("%s: the Authorization header is not Basic of the user and password", tenant)
		}
	}
	if !src.allCleared() {
		t.Error("a secret was not cleared after the callout")
	}

	// Each refusal starts from a fresh, otherwise valid credential, so one
	// case can't mask another.
	for _, c := range []struct {
		what string
		edit func(*Loaded)
	}{
		{"colon in the user name", func(l *Loaded) { l.Named.Username = "a:b" }},
		{"control in the user name", func(l *Loaded) { l.Named.Username = "a\nb" }},
		{"empty user name", func(l *Loaded) { l.Named.Username = "" }},
		{"no password", func(l *Loaded) { l.Secrets = nil }},
	} {
		src.change("legacy", func(l *Loaded) {
			*l = *legacyPassword(srv.URL, "legacy-user", secretMarker)
			c.edit(l)
		})
		if _, err := doCall(t, r, Call{Tenant: "legacy"}); kindOf(err) != KindConfig || markerIn(err, secretMarker) {
			t.Errorf("legacy, %s: want config, got %s", c.what, kindOf(err))
		}
	}
	src.change("basic", func(l *Loaded) { l.Secrets = l.Secrets[:1] })
	if _, err := doCall(t, r, Call{Tenant: "basic"}); kindOf(err) != KindConfig {
		t.Errorf("Basic without a password: want config, got %s", kindOf(err))
	}
	src.change("basic", func(l *Loaded) { l.Named.GenerateAuthorizationHeader = false })
	if _, err := doCall(t, r, Call{Tenant: "basic"}); err != nil || srv.last().header.Get("Authorization") != "" {
		t.Errorf("generation off: %s, Authorization sent: %v", kindOf(err), srv.last().header.Get("Authorization") != "")
	}
	if !src.allCleared() {
		t.Error("a secret was not cleared after a refused callout")
	}
}

func TestCustomCredentialValues(t *testing.T) {
	t.Parallel()
	srv := startEcho(t)
	l := secured(srv.URL, protoCustom, sec("token", secretMarker))
	l.External.Parameters = []Parameter{
		{Type: paramAuthParameter, Name: "Token", Value: "param-value"},
		{Type: paramAuthParameter, Name: "Region", Value: "eu"},
		{Type: paramAuthHeader, Name: "X-Sig", Value: "{!BASE64ENCODE(BLOB($Credential.Ext.Token))}", Sequence: 1},
	}
	l.Named.Headers = []Header{
		{Name: "X-Key", Value: "Key {!$Credential.Ext.Token}", Sequence: 1},
		{Name: "X-Region", Value: "{!$Credential.ext.REGION}", Sequence: 2},
		{Name: "X-Other", Value: "[{!$Credential.Other.Token}]", Sequence: 3},
	}
	src := newSource("t1", l)
	r := newRuntime(t, src, srv.testServer)
	if _, err := doCall(t, r, Call{}); err != nil {
		t.Fatalf("callout: %s", kindOf(err))
	}
	h := srv.last().header
	if h.Get("X-Key") != "Key "+secretMarker {
		t.Error("X-Key does not hold the principal's secret, which overrides the AuthParameter")
	}
	if h.Get("X-Region") != "eu" || h.Get("X-Other") != "[]" {
		t.Errorf("X-Region or X-Other differs from the expected value")
	}
	if h.Get("X-Sig") != base64.StdEncoding.EncodeToString([]byte(secretMarker)) {
		t.Error("X-Sig is not the encoded secret")
	}
	if !src.allCleared() {
		t.Error("a secret was not cleared")
	}
}

func TestBodyMergeFields(t *testing.T) {
	t.Parallel()
	srv := startEcho(t)
	leg := legacyPassword(srv.URL, `u<&>"'`, secretMarker)
	leg.Named.AllowMergeFieldsInBody = true
	cust := secured(srv.URL, protoCustom, sec("Token", "t<1>"))
	cust.Named.AllowMergeFieldsInBody = true
	src := &fakeSource{tenants: map[string]*Loaded{"legacy": leg, "custom": cust}}
	r := newRuntime(t, src, srv.testServer)

	body := `{"u":"{!$Credential.Username}","p":"{! $credential.PASSWORD }","o":"{!$Credential.Ext.Token}","x":"{!plain}"}`
	if _, err := doCall(t, r, Call{Tenant: "legacy", Method: http.MethodPost, Body: []byte(body)}); err != nil {
		t.Fatalf("legacy: %s", kindOf(err))
	}
	want := `{"u":"u&lt;&amp;&gt;&#34;&#39;","p":"` + secretMarker + `","o":"{!$Credential.Ext.Token}","x":"{!plain}"}`
	if string(srv.last().body) != want {
		t.Error("legacy body: the merge fields are not replaced HTML-encoded")
	}
	body = `a={!$Credential.Ext.Token}&b={!$Credential.Other.Token}&c={!$Credential.Password}`
	if _, err := doCall(t, r, Call{Tenant: "custom", Method: http.MethodPost, Body: []byte(body)}); err != nil {
		t.Fatalf("custom: %s", kindOf(err))
	}
	if string(srv.last().body) != `a=t&lt;1&gt;&b={!$Credential.Other.Token}&c={!$Credential.Password}` {
		t.Error("custom body differs from the expected merge")
	}

	hits := srv.hits()
	src.change("legacy", func(l *Loaded) { l.Named.AllowMergeFieldsInBody = false })
	for _, b := range []string{"{!$Credential.Password}", "x {!  $CREDENTIAL.Username} y"} {
		if _, err := doCall(t, r, Call{Tenant: "legacy", Method: http.MethodPost, Body: []byte(b)}); kindOf(err) != KindConfig {
			t.Errorf("merge field without the flag: want config, got %s", kindOf(err))
		}
	}
	if _, err := doCall(t, r, Call{Tenant: "legacy", Method: http.MethodPost, Body: []byte("{!plain} $Credential")}); err != nil {
		t.Errorf("a body without a merge field: %s", kindOf(err))
	}
	if string(srv.last().body) != "{!plain} $Credential" {
		t.Error("a body without the flag was changed")
	}
	if n := srv.hits(); n != hits+1 {
		t.Errorf("%d callouts after the refusals, want %d", n, hits+1)
	}
}

func TestCallerHeaderMergeFields(t *testing.T) {
	t.Parallel()
	srv := startEcho(t)
	src := newSource("t1", legacyPassword(srv.URL, "u", secretMarker))
	r := newRuntime(t, src, srv.testServer)
	merge := http.Header{"X-A": {"{! $credential.Password}"}}
	if _, err := doCall(t, r, Call{Header: merge}); kindOf(err) != KindConfig {
		t.Errorf("caller merge field without the flag: want config, got %s", kindOf(err))
	}
	if _, err := doCall(t, r, Call{Header: http.Header{"X-A": {"{!plain}"}}}); err != nil || srv.last().header.Get("X-A") != "{!plain}" {
		t.Errorf("a caller header without a $Credential field: %s", kindOf(err))
	}
	src.change("t1", func(l *Loaded) { l.Named.AllowMergeFieldsInHeader = true })
	if _, err := doCall(t, r, Call{Header: merge}); err != nil || srv.last().header.Get("X-A") != secretMarker {
		t.Errorf("caller merge field with the flag: %s", kindOf(err))
	}
	if _, err := doCall(t, r, Call{Header: http.Header{"X-A": {"{!IF(true,'a','b')}"}}}); kindOf(err) != KindConfig {
		t.Errorf("caller formula with a refused function: want config, got %s", kindOf(err))
	}
}
