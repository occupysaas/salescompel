package platform

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

const overAllowanceBody = `[{"errorCode":"REQUEST_LIMIT_EXCEEDED","message":"The organization has used up its API requests for today."}]` + "\n"

// allow gives the fixture's tenant a daily allowance of max with nothing used.
func (f readFixture) allow(max int) {
	f.t.Helper()
	f.sqlAs("UPDATE sc_catalog.settings SET daily_api_requests=$2 WHERE tenant_id=$1", f.tenant, max)
	f.sqlAs("DELETE FROM sc_setup.api_usage WHERE tenant_id=$1", f.tenant)
}

func (f readFixture) post(path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	return answer(f.h, r)
}

func (f readFixture) accounts() (n int) {
	f.t.Helper()
	f.sqlScan(&n, "SELECT count(*) FROM accounts WHERE tenant_id=$1", f.tenant)
	return n
}

// expect compares an answer's status and usage header; used 0 wants no header.
func expect(what string, w *httptest.ResponseRecorder, status, used, max int) error {
	header := ""
	if used > 0 {
		header = "api-usage=" + strconv.Itoa(used) + "/" + strconv.Itoa(max)
	}
	if w.Code != status || w.Header().Get("Sforce-Limit-Info") != header {
		return fmt.Errorf("%s: %d %q %s, want %d %q", what, w.Code, w.Header().Get("Sforce-Limit-Info"), w.Body, status, header)
	}
	return nil
}

func TestDailyAllowanceEnforced(t *testing.T) {
	f, other := newReadFixture(t), newReadFixture(t)
	withinOneDay(f, func() error {
		f.allow(3)
		for i := 1; i <= 3; i++ {
			if e := expect("within", f.bearer(apiBase+"limits"), 200, i, 3); e != nil {
				return e
			}
		}
		before := f.accounts()
		w := f.post(apiBase+"sobjects/Account", `{"Name":"Over the allowance"}`)
		if e := expect("create", w, 403, 4, 3); e != nil {
			return e
		}
		if w.Body.String() != overAllowanceBody || f.accounts() != before {
			return fmt.Errorf("refused create: %s, accounts %d -> %d", w.Body, before, f.accounts())
		}
		if e := expect("limits", f.bearer(apiBase+"limits"), 403, 5, 3); e != nil {
			return e
		}
		// What is not counted is not refused.
		if e := expect("userinfo", f.bearer("/services/oauth2/userinfo"), 200, 0, 0); e != nil {
			return e
		}
		if w := other.bearer(apiBase + "limits"); w.Code != 200 {
			return fmt.Errorf("another tenant: %d %s", w.Code, w.Body)
		}
		if e := f.s.SetOrgDefaults(context.Background(), f.tenant, metadata.OrgDefaults{DailyAPIRequests: 10}); e != nil {
			return e
		}
		return expect("after org set", f.bearer(apiBase+"limits"), 200, 6, 10)
	})
}

// A Batch is refused whole, before any subrequest runs.
func TestDailyAllowanceBatch(t *testing.T) {
	f := newReadFixture(t)
	withinOneDay(f, func() error {
		f.allow(4)
		if e := expect("first", f.bearer(apiBase+"limits"), 200, 1, 4); e != nil {
			return e
		}
		batch := batchJSON(accountItem("P48 batch"), accountItem("P48 batch"), accountItem("P48 batch"))
		before := f.accounts()
		if e := expect("batch that fits", f.post(apiBase+"composite/batch", batch), 200, 4, 4); e != nil {
			return e
		}
		if got := f.accounts(); got != before+3 {
			return fmt.Errorf("batch that fits: accounts %d -> %d", before, got)
		}
		f.allow(3)
		if e := expect("first", f.bearer(apiBase+"limits"), 200, 1, 3); e != nil {
			return e
		}
		w := f.post(apiBase+"composite/batch", batch)
		if e := expect("batch over", w, 403, 4, 3); e != nil {
			return e
		}
		if w.Body.String() != overAllowanceBody || f.accounts() != before+3 {
			return fmt.Errorf("batch over: %s, accounts %d -> %d", w.Body, before+3, f.accounts())
		}
		return nil
	})
}

// D48-06: the web app's requests are neither counted nor refused; /limits
// still shows it what the tenant has used.
func TestDailyAllowanceLeavesWebAppAlone(t *testing.T) {
	s, g, n := tokenFixture(t)
	h := NewHandler(s, "")
	api := readFixture{t: t, s: s, h: h, tenant: g.User.Tenant, user: g.User.ID, token: issueTest(t, s, g, n).Access}
	g.ClientID = WebClientID
	web := api
	web.token = issueTest(t, s, g, n).Access
	withinOneDay(api, func() error {
		api.allow(1)
		if e := expect("api", api.bearer(apiBase+"limits"), 200, 1, 1); e != nil {
			return e
		}
		for range 10 {
			if e := expect("web", web.bearer(apiBase+"sobjects"), 200, 0, 0); e != nil {
				return e
			}
		}
		if e := expect("web batch", web.post(apiBase+"composite/batch", batchJSON(accountItem("P48 web"), accountItem("P48 web"))), 200, 0, 0); e != nil {
			return e
		}
		w := web.bearer(apiBase + "limits")
		if e := expect("web limits", w, 200, 0, 0); e != nil {
			return e
		}
		d := decodeAny(t, w.Body.Bytes()).(map[string]any)["DailyApiRequests"].(map[string]any)
		if d["Max"] != float64(1) || d["Remaining"] != float64(0) {
			return fmt.Errorf("web limits: %v", d)
		}
		return expect("api again", api.bearer(apiBase+"limits"), 403, 2, 1)
	})
}

func soapNothing(f readFixture, path, ns string) *httptest.ResponseRecorder {
	return answer(f.h, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="`+ns+
		`"><soapenv:Header><urn:SessionHeader><urn:sessionId>`+f.token+`</urn:sessionId></urn:SessionHeader></soapenv:Header><soapenv:Body><urn:nothing/></soapenv:Body></soapenv:Envelope>`)))
}

var soapEntryPoints = map[string]string{"/services/Soap/u/65.0": partnerNS, "/services/Soap/m/65.0": "http://soap.sforce.com/2006/04/metadata"}

func TestDailyAllowanceSOAP(t *testing.T) {
	f := newReadFixture(t)
	for path, ns := range soapEntryPoints {
		withinOneDay(f, func() error {
			f.allow(1)
			w := soapNothing(f, path, ns)
			if e := expect(path, w, 500, 1, 1); e != nil || !strings.Contains(w.Body.String(), "not supported") {
				return fmt.Errorf("%s within: %v %s", path, e, w.Body)
			}
			w = soapNothing(f, path, ns)
			if e := expect(path, w, 500, 2, 1); e != nil || !strings.Contains(w.Body.String(), "<faultcode>sf:REQUEST_LIMIT_EXCEEDED</faultcode>") {
				return fmt.Errorf("%s over: %v %s", path, e, w.Body)
			}
			return nil
		})
	}
}

// D48-04: a request that cannot be counted is not served.
func TestUncountableRequestRefused(t *testing.T) {
	f := newReadFixture(t)
	withinOneDay(f, func() error {
		f.allow(100)
		// One more request overflows the counter, whichever row it lands in.
		f.sqlAs(`INSERT INTO sc_setup.api_usage(tenant_id,day,shard,requests)
			SELECT $1,(now() AT TIME ZONE 'utc')::date,n,9223372036854775807 FROM generate_series(0,15) n`, f.tenant)
		before := f.accounts()
		w := f.post(apiBase+"sobjects/Account", `{"Name":"Not counted"}`)
		if e := expect("create", w, 503, 0, 0); e != nil || !strings.Contains(w.Body.String(), `"SERVER_UNAVAILABLE"`) || f.accounts() != before {
			return fmt.Errorf("%v %s, accounts %d -> %d", e, w.Body, before, f.accounts())
		}
		for path, ns := range soapEntryPoints {
			if w := soapNothing(f, path, ns); !strings.Contains(w.Body.String(), "<faultcode>sf:SERVER_UNAVAILABLE</faultcode>") {
				return fmt.Errorf("%s: %s", path, w.Body)
			}
		}
		return nil
	})
}

// A user without API access is refused before the request is counted, so
// such a user can't use up the tenant's allowance (review of #127).
func TestAPIDisabledNotCharged(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Minimum Access")
	withinOneDay(f, func() error {
		f.allow(1)
		for range 3 {
			w := f.bearer(apiBase + "limits")
			if e := expect("REST", w, 403, 0, 1); e != nil || !strings.Contains(w.Body.String(), "API_CURRENTLY_DISABLED") {
				return fmt.Errorf("%v %s", e, w.Body)
			}
			for path, fault := range map[string]string{"/services/Soap/u/65.0": "API_CURRENTLY_DISABLED", "/services/Soap/m/65.0": "INSUFFICIENT_ACCESS"} {
				w = soapNothing(f, path, soapEntryPoints[path])
				if e := expect(path, w, 500, 0, 1); e != nil || !strings.Contains(w.Body.String(), fault) {
					return fmt.Errorf("%v %s", e, w.Body)
				}
			}
		}
		var used int
		f.sqlScan(&used, "SELECT coalesce(sum(requests),0)::int FROM sc_setup.api_usage WHERE tenant_id=$1", f.tenant)
		if used != 0 {
			return fmt.Errorf("%d requests counted", used)
		}
		return nil
	})
	// A user with API access is counted on the Metadata endpoint also when
	// the rest of its access check refuses.
	f.profile("Standard User")
	withinOneDay(f, func() error {
		f.allow(5)
		w := soapNothing(f, "/services/Soap/m/65.0", soapEntryPoints["/services/Soap/m/65.0"])
		if e := expect("metadata", w, 500, 1, 5); e != nil || !strings.Contains(w.Body.String(), "INSUFFICIENT_ACCESS") {
			return fmt.Errorf("%v %s", e, w.Body)
		}
		return nil
	})
}
