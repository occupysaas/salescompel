package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"salescompel/internal/ratelimit"
)

const throttledUserBody = `[{"errorCode":"REQUEST_LIMIT_EXCEEDED","message":"Too many requests from this user. Wait and try again."}]` + "\n"

// userThrottled gives the fixture a handler with a burst of 2 and one token
// per second, on a clock that only the test moves.
func userThrottled(f readFixture, at time.Time) (readFixture, *throttleClock) {
	clock := &throttleClock{at: at}
	f.h = NewHandlerWithOptions(f.s, "", Options{PublicURL: sessionOrigin, Now: clock.now, UserLimiter: ratelimit.New(1, 2, 100, clock.now)})
	return f, clock
}

func (f readFixture) bearer(path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("Authorization", "Bearer "+f.token)
	return answer(f.h, r)
}

// counted is the tenant's number of counted requests.
func (f readFixture) counted() int64 {
	f.t.Helper()
	var n int64
	if e := f.s.within(context.Background(), Principal{Tenant: f.tenant, User: f.user}, func(s *Store, _ Principal) error {
		return s.tx.QueryRow(context.Background(), "SELECT coalesce(sum(requests),0) FROM sc_setup.api_usage WHERE tenant_id=$1", f.tenant).Scan(&n)
	}); e != nil {
		f.t.Fatal(e)
	}
	return n
}

func TestUserThrottle(t *testing.T) {
	w := newWriteFixture(t)
	f, clock := userThrottled(w.readFixture, w.now)
	colleague := w.newUser("colleague", "Standard User")
	colleague.h = f.h
	other := newWriteFixture(t).readFixture
	other.h = f.h

	stranger := f
	stranger.token = "unknown"
	for range 5 {
		if got := stranger.bearer(apiBase + "limits"); got.Code != 401 {
			t.Fatal(got.Code, got.Body)
		}
	}
	for range 2 {
		if got := f.bearer(apiBase + "limits"); got.Code != 200 {
			t.Fatal(got.Code, got.Body)
		}
	}
	before := f.counted()
	for _, path := range []string{apiBase + "limits", "/services/oauth2/userinfo", "/id/" + orgID(f.tenant) + "/" + f.user} {
		got := f.bearer(path)
		if got.Code != 429 || got.Header().Get("Retry-After") != "1" || got.Body.String() != throttledUserBody || got.Header().Get("Sforce-Limit-Info") != "" {
			t.Fatalf("%s: %d %v %s", path, got.Code, got.Header(), got.Body)
		}
	}
	if after := f.counted(); before < 2 || after != before {
		t.Fatalf("counted requests: %d, then %d", before, after)
	}
	for name, served := range map[string]readFixture{"same tenant": colleague, "other tenant": other} {
		if got := served.bearer(apiBase + "limits"); got.Code != 200 {
			t.Fatalf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	clock.at = clock.at.Add(time.Second)
	if got := f.bearer(apiBase + "limits"); got.Code != 200 {
		t.Fatal(got.Code, got.Body)
	}
	if got := f.bearer(apiBase + "limits"); got.Code != 429 {
		t.Fatal(got.Code)
	}
}

// Both SOAP entry points draw on the bucket the REST requests use.
func TestUserThrottleSOAP(t *testing.T) {
	for path, envelope := range map[string]string{
		"/services/Soap/u/65.0": partnerNS,
		"/services/Soap/m/65.0": "http://soap.sforce.com/2006/04/metadata",
	} {
		w := newWriteFixture(t)
		f, _ := userThrottled(w.readFixture, w.now)
		if got := f.bearer(apiBase + "limits"); got.Code != 200 {
			t.Fatal(got.Code, got.Body)
		}
		call := func() *httptest.ResponseRecorder {
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`<?xml version="1.0" encoding="UTF-8"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="`+envelope+
				`"><soapenv:Header><urn:SessionHeader><urn:sessionId>`+f.token+`</urn:sessionId></urn:SessionHeader></soapenv:Header><soapenv:Body><urn:nothing/></soapenv:Body></soapenv:Envelope>`))
			r.Header.Set("Content-Type", "text/xml")
			return answer(f.h, r)
		}
		if got := call(); strings.Contains(got.Body.String(), "REQUEST_LIMIT_EXCEEDED") || !strings.Contains(got.Body.String(), "not supported") {
			t.Fatalf("%s within the burst: %d %s", path, got.Code, got.Body)
		}
		before := f.counted()
		got := call()
		if got.Code != 500 || got.Header().Get("Retry-After") != "1" || !strings.Contains(got.Body.String(), "<faultcode>sf:REQUEST_LIMIT_EXCEEDED</faultcode>") {
			t.Fatalf("%s: %d %v %s", path, got.Code, got.Header(), got.Body)
		}
		if after := f.counted(); after != before {
			t.Fatalf("%s: counted requests: %d, then %d", path, before, after)
		}
	}
}

// A token without the needed scope is held as well (D48-22), on every entry
// point.
func TestUserThrottleBeforeScope(t *testing.T) {
	s, g, n := tokenFixture(t)
	g.Scope, g.Refresh = "id", false
	caller := readFixture{t: t, s: s, tenant: g.User.Tenant, user: g.User.ID, token: issueTest(t, s, g, n).Access}
	soap := func(path, ns string) func(readFixture) *httptest.ResponseRecorder {
		return func(f readFixture) *httptest.ResponseRecorder {
			return answer(f.h, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="`+ns+
				`"><soapenv:Header><urn:SessionHeader><urn:sessionId>`+f.token+`</urn:sessionId></urn:SessionHeader></soapenv:Header><soapenv:Body><urn:nothing/></soapenv:Body></soapenv:Envelope>`)))
		}
	}
	for name, tc := range map[string]struct {
		call    func(readFixture) *httptest.ResponseRecorder
		refused string
	}{
		"REST":          {func(f readFixture) *httptest.ResponseRecorder { return f.bearer(apiBase + "limits") }, "INSUFFICIENT_ACCESS"},
		"partner SOAP":  {soap("/services/Soap/u/65.0", partnerNS), "INVALID_SESSION_ID"},
		"metadata SOAP": {soap("/services/Soap/m/65.0", "http://soap.sforce.com/2006/04/metadata"), "INVALID_SESSION_ID"},
	} {
		f, _ := userThrottled(caller, n)
		for i, want := range []string{tc.refused, tc.refused, "REQUEST_LIMIT_EXCEEDED"} {
			if got := tc.call(f); !strings.Contains(got.Body.String(), want) {
				t.Errorf("%s, call %d: %d %s, want %s", name, i+1, got.Code, got.Body, want)
			}
		}
	}
}
