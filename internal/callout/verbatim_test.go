// Tests of Call.Verbatim, which External Services set: flow data holding a
// $Credential merge field reaches the wire unchanged whatever the
// credential's two flags say (Review Focus 9), and the header and path
// checks still refuse what they refuse without it (Review Focus 3). No
// database; listeners are TLS servers on 127.0.0.1.
package callout

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const mergeText = "{!$Credential.Password}"

func TestVerbatimMergeFields(t *testing.T) {
	t.Parallel()
	query := "q=" + url.QueryEscape(mergeText)
	body := `{"v":"` + mergeText + `"}`
	call := func(t *testing.T, allow, verbatim bool) (*echoServer, error) {
		t.Helper()
		api := startEcho(t)
		l := legacyPassword(api.URL, "svc", secretMarker)
		l.Named.AllowMergeFieldsInHeader, l.Named.AllowMergeFieldsInBody = allow, allow
		src := newSource("t1", l)
		resp, err := doCall(t, newRuntime(t, src, api.testServer), Call{Method: http.MethodPost, Path: "/p?" + query,
			Header: http.Header{"X-Data": {mergeText}}, Body: []byte(body), Verbatim: verbatim})
		resp.Release()
		if !src.allCleared() {
			t.Error("a secret was not cleared")
		}
		return api, err
	}
	for _, allow := range []bool{false, true} {
		api, err := call(t, allow, true)
		if err != nil {
			t.Fatalf("allow %v: callout: %s", allow, kindOf(err))
		}
		seen := api.last()
		if got := seen.header.Values("X-Data"); len(got) != 1 || got[0] != mergeText {
			t.Errorf("allow %v: header changed on the wire (secret present: %v)", allow, strings.Contains(strings.Join(got, ""), secretMarker))
		}
		if string(seen.body) != body {
			t.Errorf("allow %v: body changed on the wire (secret present: %v)", allow, strings.Contains(string(seen.body), secretMarker))
		}
		if seen.query != query {
			t.Errorf("allow %v: query changed on the wire (secret present: %v)", allow, strings.Contains(seen.query, secretMarker))
		}
	}
	// Without Verbatim the flags still decide: off refuses, on expands. The
	// second shows that the checks above would see an expansion.
	if api, err := call(t, false, false); kindOf(err) != KindConfig || api.hits() != 0 {
		t.Errorf("flags off, not verbatim: %s with %d requests; want config and none", kindOf(err), api.hits())
	}
	api, err := call(t, true, false)
	if err != nil {
		t.Fatalf("flags on, not verbatim: %s", kindOf(err))
	}
	if seen := api.last(); !strings.Contains(string(seen.body), secretMarker) || seen.header.Get("X-Data") != secretMarker {
		t.Error("flags on, not verbatim: the merge fields were not expanded")
	}
}

func TestVerbatimStillChecksHeaders(t *testing.T) {
	t.Parallel()
	api := startEcho(t)
	for _, c := range []struct {
		name string
		call Call
	}{
		{"CRLF in a value", Call{Header: http.Header{"X-Data": {"a\r\nX-Evil: 1"}}}},
		{"NUL in a value", Call{Header: http.Header{"X-Data": {"a\x00b"}}}},
		{"Host header", Call{Header: http.Header{"Host": {"evil.example.com"}}}},
		{"bad header name", Call{Header: http.Header{"X Data": {"a"}}}},
		{"dot segment", Call{Path: "/a/../b"}},
		{"encoded slash", Call{Path: "/a%2Fb"}},
	} {
		l := legacyPassword(api.URL, "svc", secretMarker)
		l.Named.AllowMergeFieldsInHeader, l.Named.AllowMergeFieldsInBody = true, true
		c.call.Verbatim = true
		resp, err := doCall(t, newRuntime(t, newSource("t1", l), api.testServer), c.call)
		resp.Release()
		if kindOf(err) != KindConfig {
			t.Errorf("%s: got %s, want config", c.name, kindOf(err))
		}
	}
	if api.hits() != 0 {
		t.Errorf("%d requests reached the listener, want none", api.hits())
	}
}
