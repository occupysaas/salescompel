package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

var limitInfoPattern = regexp.MustCompile(`^api-usage=(\d+)/(\d+)$`)

// get returns the status, the Sforce-Limit-Info header and the JSON body.
func (f readFixture) getWithHeader(path string) (int, string, any) {
	f.t.Helper()
	r := httptest.NewRequest("GET", apiBase+path, nil)
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Header().Get("Sforce-Limit-Info"), decodeAny(f.t, w.Body.Bytes())
}

func (f readFixture) remaining() (remaining, max float64) {
	f.t.Helper()
	code, _, body := f.getWithHeader("limits")
	if code != 200 {
		f.t.Fatal(code, body)
	}
	d := body.(map[string]any)["DailyApiRequests"].(map[string]any)
	return d["Remaining"].(float64), d["Max"].(float64)
}

func TestLimitsKeysMatchObservedFixture(t *testing.T) {
	f := newWriteFixture(t)
	code, _, body := f.getWithHeader("limits")
	want := fixtureJSON(t, "limits.json").(map[string]any)
	got, ok := body.(map[string]any)
	if code != 200 || !ok || len(got) != len(want) {
		t.Fatal(code, body)
	}
	for k, w := range want {
		g, ok := got[k].(map[string]any)
		if !ok {
			t.Fatalf("missing key %s", k)
		}
		for sub, wv := range w.(map[string]any) {
			if _, nested := wv.(map[string]any); nested {
				if _, ok := g[sub].(map[string]any); !ok {
					t.Fatalf("%s.%s shape", k, sub)
				}
			} else if _, ok := g[sub]; !ok {
				t.Fatalf("%s lacks %s", k, sub)
			}
		}
		if len(g) != len(w.(map[string]any)) {
			t.Fatalf("%s keys %v", k, g)
		}
		// SingleEmail is observed as 15 in a trial org; the candidate defaults to 5000 (D52-17).
		// MassEmail is observed as 10 there; a licensed org's 5000 is the default (D80-18).
		if k == "MassEmail" && (g["Max"] != float64(5000) || g["Remaining"] != float64(5000)) {
			t.Fatalf("%s = %v want 5000", k, g)
		}
		if k != "DailyApiRequests" && k != "PermissionSets" && k != "SingleEmail" && k != "MassEmail" && (g["Max"] != w.(map[string]any)["Max"] || g["Remaining"] != g["Max"]) {
			t.Fatalf("%s = %v want max %v", k, g, w.(map[string]any)["Max"])
		}
	}
}

func TestLimitsThreeRequestsLowerRemainingByThree(t *testing.T) {
	f := newWriteFixture(t)
	before, max := f.remaining()
	if max != 15000 {
		t.Fatal(max)
	}
	for range 3 {
		if code, _ := f.query("SELECT Id FROM Account"); code != 200 {
			t.Fatal(code)
		}
	}
	// The second /limits call counts itself, and the first one did too.
	after, _ := f.remaining()
	if before-after != 4 {
		t.Fatalf("remaining %v then %v", before, after)
	}
}

func TestLimitInfoHeaderOnSuccessAndErrors(t *testing.T) {
	f := newWriteFixture(t)
	last := -1
	for _, path := range []string{"query?q=" + "SELECT+Id+FROM+Account", "sobjects/Account/001000000000000AAA", "query?q=NOPE", "sobjects/Nope__c/describe"} {
		code, header, _ := f.getWithHeader(path)
		m := limitInfoPattern.FindStringSubmatch(header)
		if m == nil {
			t.Fatalf("%s %d header %q", path, code, header)
		}
		used, _ := strconv.Atoi(m[1])
		if used <= last || m[2] != "15000" {
			t.Fatalf("%s used %d after %d, max %s", path, used, last, m[2])
		}
		last = used
	}
}

func TestLimitInfoAbsentWithoutAuthentication(t *testing.T) {
	f := newWriteFixture(t)
	r := httptest.NewRequest("GET", apiBase+"limits", nil)
	r.Header.Set("Authorization", "Bearer nope")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 401 || w.Header().Get("Sforce-Limit-Info") != "" {
		t.Fatal(w.Code, w.Header())
	}
	var n int64
	f.sqlScan(&n, "SELECT coalesce(sum(requests),0) FROM sc_setup.api_usage WHERE tenant_id=$1", f.tenant)
	before, _ := f.remaining()
	if before != float64(15000-n-1) {
		t.Fatalf("remaining %v after %d counted", before, n)
	}
}

func TestLimitsCountTenantsSeparately(t *testing.T) {
	a, b := newWriteFixture(t), newWriteFixture(t)
	ra, _ := a.remaining()
	for range 5 {
		a.query("SELECT Id FROM Account")
	}
	rb, _ := b.remaining()
	ra2, _ := a.remaining()
	if ra-ra2 != 6 || rb < 14990 {
		t.Fatalf("a %v -> %v, b %v", ra, ra2, rb)
	}
}

func TestDailyApiRequestsSettingChangesMax(t *testing.T) {
	f := newWriteFixture(t)
	f.sqlAs("UPDATE sc_catalog.settings SET daily_api_requests=100 WHERE tenant_id=$1", f.tenant)
	remaining, max := f.remaining()
	if max != 100 || remaining > 99 || remaining < 90 {
		t.Fatal(remaining, max)
	}
	// Past the maximum the request is refused, /limits included (D48-23).
	withinOneDay(f.readFixture, func() error {
		f.sqlAs("UPDATE sc_catalog.settings SET daily_api_requests=1 WHERE tenant_id=$1", f.tenant)
		f.getWithHeader("limits")
		code, header, body := f.getWithHeader("limits")
		if code != 403 || !strings.HasSuffix(header, "/1") || !strings.Contains(stringJSON(body), "REQUEST_LIMIT_EXCEEDED") {
			return fmt.Errorf("%d %q %v", code, header, body)
		}
		return nil
	})
}

func TestCountRequestIsMonotonicAndPerDay(t *testing.T) {
	f := newWriteFixture(t)
	f.sqlAs("INSERT INTO sc_setup.api_usage(tenant_id,day,requests) VALUES($1,(now() AT TIME ZONE 'utc')::date-1,14000)", f.tenant)
	ctx := context.Background()
	u1, m, e := countRequest(ctx, f.s, f.tenant)
	if e != nil || m != 15000 {
		t.Fatal(u1, m, e)
	}
	u2, _, _ := countRequest(ctx, f.s, f.tenant)
	if u2 != u1+1 || u1 > 100 {
		t.Fatalf("yesterday leaked: %d %d", u1, u2)
	}
}

func decodeAny(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if len(b) > 0 {
		if e := json.Unmarshal(b, &v); e != nil {
			t.Fatalf("non-json response %s", b)
		}
	}
	return v
}

func (f readFixture) sqlScan(dst any, sql string, args ...any) {
	f.t.Helper()
	c, e := pgx.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		f.t.Fatal(e)
	}
	defer c.Close(context.Background())
	if e = c.QueryRow(context.Background(), sql, args...).Scan(dst); e != nil {
		f.t.Fatal(sql, e)
	}
}

// SOAP requests count like REST ones and carry the header (D30-27).
func TestSoapRequestsCountAndCarryLimitInfo(t *testing.T) {
	f := newWriteFixture(t)
	before, _ := f.remaining()
	body := `<?xml version="1.0" encoding="UTF-8"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:urn="` + partnerNS + `"><soapenv:Header><urn:SessionHeader><urn:sessionId>` +
		f.token + `</urn:sessionId></urn:SessionHeader></soapenv:Header><soapenv:Body><urn:undelete><urn:ids>001000000000000AAA</urn:ids></urn:undelete></soapenv:Body></soapenv:Envelope>`
	r := httptest.NewRequest("POST", "/services/Soap/u/65.0", strings.NewReader(body))
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if !limitInfoPattern.MatchString(w.Header().Get("Sforce-Limit-Info")) {
		t.Fatalf("header %q: %s", w.Header().Get("Sforce-Limit-Info"), w.Body.String())
	}
	after, _ := f.remaining()
	if before-after != 2 {
		t.Fatalf("remaining %v then %v", before, after)
	}
}

// The three Bulk keys report real usage (D32-27): a query job and one closed
// ingest job (one batch) lower Remaining; Max stays.
func TestLimitsBulkUsage(t *testing.T) {
	f := newWriteFixture(t).readFixture
	remaining := func(key string) float64 {
		t.Helper()
		_, _, body := f.getWithHeader("limits")
		return body.(map[string]any)[key].(map[string]any)["Remaining"].(float64)
	}
	beforeBatches, beforeJobs := remaining("DailyBulkApiBatches"), remaining("DailyBulkV2QueryJobs")
	f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Id FROM Account"}`), 200)
	f.closedIngest("", "Name\nLimits one\n")
	if got := beforeBatches - remaining("DailyBulkApiBatches"); got != 1 {
		t.Fatalf("batches used %v", got)
	}
	if got := beforeJobs - remaining("DailyBulkV2QueryJobs"); got != 1 {
		t.Fatalf("query jobs used %v", got)
	}
	_, _, body := f.getWithHeader("limits")
	if m := body.(map[string]any)["DailyBulkApiBatches"].(map[string]any)["Max"].(float64); m != 15000 {
		t.Fatal(m)
	}
}
