// Tests of the request header (Review Focus 10, D104-33, D104-34): CR, LF
// and NUL from every source, the refused names, Authorization while
// generation is on, and the order and override of credential and caller
// headers. No database and, but for one end-to-end check, no network.
package callout

import (
	"encoding/base64"
	"net/http"
	"testing"
)

// headerCase is a Custom SecuredEndpoint with the given Named Credential
// headers, External Credential AuthHeaders and the principal secret Token.
func headerCase(generate bool, token string, named []Header, auth ...Parameter) *Loaded {
	l := secured("https://h.example.com", protoCustom, sec("Token", token))
	l.Named.GenerateAuthorizationHeader = generate
	l.Named.Headers = named
	for i := range auth {
		auth[i].Type = paramAuthHeader
	}
	l.External.Parameters = auth
	return l
}

func headersOf(l *Loaded, caller http.Header) (http.Header, bool) {
	return buildHeaders(l, caller, credentialValues(l), false)
}

func TestHeaderRefusals(t *testing.T) {
	t.Parallel()
	type tc struct {
		what   string
		load   *Loaded
		caller http.Header
	}
	nc := func(name, value string) []Header { return []Header{{Name: name, Value: value, Sequence: 1}} }
	ec := func(name, value string) Parameter { return Parameter{Name: name, Value: value, Sequence: 1} }
	cases := []tc{
		{"CR in a Named Credential value", headerCase(false, "x", nc("X-A", "a\rb")), nil},
		{"LF in a Named Credential value", headerCase(false, "x", nc("X-A", "a\nX-Evil: 1")), nil},
		{"NUL in a Named Credential value", headerCase(false, "x", nc("X-A", "a\x00")), nil},
		{"CR in a Named Credential name", headerCase(false, "x", nc("X-A\r", "a")), nil},
		{"LF in a Named Credential name", headerCase(false, "x", nc("X-A\nX-B", "a")), nil},
		{"NUL in a Named Credential name", headerCase(false, "x", nc("X-A\x00", "a")), nil},
		{"space in a name", headerCase(false, "x", nc("X A", "a")), nil},
		{"empty name", headerCase(false, "x", nc("", "a")), nil},
		{"CR in a formula literal", headerCase(false, "x", nc("X-A", "{!'a' & '\r'}")), nil},
		{"LF in an External Credential value", headerCase(false, "x", nil, ec("X-A", "a\nb")), nil},
		{"NUL in an External Credential name", headerCase(false, "x", nil, ec("X\x00", "a")), nil},
		{"CR LF from a $Credential value", headerCase(false, "a\r\nX-Evil: 1", nc("X-A", "{!$Credential.Ext.Token}")), nil},
		{"LF from a $Credential value in an AuthHeader", headerCase(false, "a\nb", nil, ec("X-A", "Key {!$Credential.Ext.Token}")), nil},
		{"NUL from a $Credential value", headerCase(false, "a\x00", nc("X-A", "{!$Credential.Ext.Token}")), nil},
		{"CR in a caller value", headerCase(false, "x", nil), http.Header{"X-A": {"a\rb"}}},
		{"LF in a caller value", headerCase(false, "x", nil), http.Header{"X-A": {"a\nb"}}},
		{"NUL in a caller value", headerCase(false, "x", nil), http.Header{"X-A": {"a\x00b"}}},
		{"CR in a caller name", headerCase(false, "x", nil), http.Header{"X-A\r": {"a"}}},
		{"LF in a caller name", headerCase(false, "x", nil), http.Header{"X-A\nB": {"a"}}},
		{"NUL in a caller name", headerCase(false, "x", nil), http.Header{"X\x00": {"a"}}},
		{"a refused formula", headerCase(false, "x", nc("X-A", "{!IF(true,'a','b')}")), nil},
		{"an unclosed formula", headerCase(false, "x", nc("X-A", "{!'a'")), nil},
	}
	for _, name := range []string{"Host", "content-length", "Transfer-Encoding", "CONNECTION", "TE", "Upgrade",
		"Proxy-Authorization", "proxy-connection", "Proxy-X"} {
		cases = append(cases,
			tc{"Named Credential " + name, headerCase(false, "x", nc(name, "v")), nil},
			tc{"External Credential " + name, headerCase(false, "x", nil, ec(name, "v")), nil},
			tc{"caller " + name, headerCase(false, "x", nil), http.Header{name: {"v"}}})
	}
	for _, name := range []string{"Authorization", "authorization"} {
		cases = append(cases,
			tc{"generated and Named Credential " + name, headerCase(true, "x", nc(name, "v")), nil},
			tc{"generated and External Credential " + name, headerCase(true, "x", nil, ec(name, "v")), nil},
			tc{"generated and caller " + name, headerCase(true, "x", nil), http.Header{name: {"v"}}})
	}
	for _, c := range cases {
		if _, ok := headersOf(c.load, c.caller); ok {
			t.Errorf("%s: accepted", c.what)
		}
	}

	// A value encoded by BASE64ENCODE is checked after evaluation and passes.
	if h, ok := headersOf(headerCase(false, "a\r\nb", nc("X-A", "{!BASE64ENCODE(BLOB($Credential.Ext.Token))}")), nil); !ok ||
		h.Get("X-A") != base64.StdEncoding.EncodeToString([]byte("a\r\nb")) {
		t.Error("an encoded value holding CR LF was refused or changed")
	}
	// With generation off, Authorization may come from any source.
	for what, l := range map[string]*Loaded{
		"Named Credential":    headerCase(false, "x", nc("Authorization", "Token {!$Credential.Ext.Token}")),
		"External Credential": headerCase(false, "x", nil, ec("Authorization", "Token {!$Credential.Ext.Token}")),
	} {
		if h, ok := headersOf(l, nil); !ok || h.Get("Authorization") != "Token x" {
			t.Errorf("generation off, %s Authorization: refused or changed", what)
		}
	}
	if h, ok := headersOf(headerCase(false, "x", nil), http.Header{"Authorization": {"Token caller"}}); !ok || h.Get("Authorization") != "Token caller" {
		t.Error("generation off, caller Authorization: refused or changed")
	}
}

func TestHeaderOrderAndOverride(t *testing.T) {
	t.Parallel()
	l := headerCase(false, "secret-token",
		[]Header{{Name: "X-B", Value: "nc-b", Sequence: 2}, {Name: "X-A", Value: "nc-a", Sequence: 1}},
		Parameter{Name: "x-a", Value: "ec-a", Sequence: 1},
		Parameter{Name: "X-C", Value: "ec-c {!$Credential.Ext.Token}", Sequence: 3},
		Parameter{Name: "X-E", Value: "ec-e", Sequence: 2})
	caller := http.Header{"X-C": {"caller-c"}, "x-b": {"caller-b"}, "X-D": {"caller-d1", "caller-d2"}}
	h, ok := headersOf(l, caller)
	if !ok {
		t.Fatal("refused")
	}
	for name, want := range map[string][]string{
		"X-A": {"nc-a"}, "X-B": {"nc-b"}, "X-C": {"ec-c secret-token"}, "X-E": {"ec-e"}, "X-D": {"caller-d1", "caller-d2"},
	} {
		got := h.Values(name)
		if len(got) != len(want) {
			t.Errorf("%s: %d values, want %d", name, len(got), len(want))
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: value %d differs from the expected one", name, i)
			}
		}
	}
	if len(h) != 5 {
		t.Errorf("%d header names, want 5", len(h))
	}
	// AuthHeaders count only for a Custom External Credential.
	l.External.Protocol = protoNone
	if h, ok := headersOf(l, nil); !ok || h.Get("X-E") != "" || h.Get("X-A") != "nc-a" {
		t.Error("a NoAuthentication credential sent an AuthHeader")
	}
}

// TestHeadersOnTheWire: the headers reach the endpoint, and a refusal sends
// nothing.
func TestHeadersOnTheWire(t *testing.T) {
	t.Parallel()
	srv := startEcho(t)
	l := secured(srv.URL, protoCustom, sec("Token", secretMarker))
	l.Named.Headers = []Header{{Name: "X-Key", Value: "{!$Credential.Ext.Token}", Sequence: 1}}
	src := newSource("t1", l)
	r := newRuntime(t, src, srv.testServer)
	if _, err := doCall(t, r, Call{Header: http.Header{"X-Key": {"caller"}, "X-Caller": {"c"}}}); err != nil {
		t.Fatalf("callout: %s", kindOf(err))
	}
	got := srv.last().header
	if got.Get("X-Key") != secretMarker || got.Get("X-Caller") != "c" {
		t.Error("the credential header or the caller's header did not arrive as built")
	}
	for _, caller := range []http.Header{{"Host": {"evil.example"}}, {"X-A": {"a\r\nb"}}, {"Proxy-Authorization": {"x"}}} {
		if _, err := doCall(t, r, Call{Header: caller}); kindOf(err) != KindConfig || markerIn(err, "evil", secretMarker) {
			t.Errorf("refused caller header: want config, got %s", kindOf(err))
		}
	}
	src.change("t1", func(l *Loaded) { l.Secrets = []OpenSecret{sec("Token", "a\r\nX-Evil: 1")} })
	if _, err := doCall(t, r, Call{}); kindOf(err) != KindConfig || markerIn(err, "X-Evil") {
		t.Errorf("CR LF from a secret: want config, got %s", kindOf(err))
	}
	if n := srv.hits(); n != 1 {
		t.Errorf("the endpoint was reached %d times, want 1", n)
	}
}
