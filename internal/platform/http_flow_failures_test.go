package platform

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	flowFailuresPath   = "candidate/flowFailures"
	flowErrorEmailPath = "candidate/flowErrorEmail"
)

// addFailures logs n entries of the flow X, one second apart, oldest first.
// Their ids are prefix and a counter.
func (f errorMailFixture) addFailures(prefix, flowName string, n int, at time.Time, step time.Duration) {
	f.t.Helper()
	f.exec(`INSERT INTO sc_flow.interview_failures(tenant_id,id,definition_id,version_id,version_number,flow_name,element,element_kind,code,message,source,record_id,run_as,interview_guid,email_status,failed_at)
 SELECT $1,$2||lpad(g::text,15,'0'),$3,$4,1,$5,'Step','recordCreates','CODE','message '||g,'api',NULL,$6,'guid','queued',$7::timestamptz+(g-1)*$8::interval FROM generate_series(1,$9::int) g`,
		f.tenant, prefix, f.definition, f.version, flowName, f.user, at, step, n)
}

func (f errorMailFixture) failurePage(query string) (ids []string, more bool, items []any) {
	f.t.Helper()
	out := lvRequest(f.t, f.readFixture, "GET", flowFailuresPath+query, nil, 200).(map[string]any)
	items = out["items"].([]any)
	for _, it := range items {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	return ids, out["more"].(bool), items
}

func TestFlowFailuresList(t *testing.T) {
	f := newErrorMailFixture(t)
	if _, more, items := f.failurePage(""); more || len(items) != 0 {
		t.Fatal(items)
	}
	base := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	f.exec("UPDATE sc_setup.users SET first_name='Ada',last_name='Admin' WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	// 250 entries in groups that share a time, so paging has to break ties.
	f.addFailures("0IA", "X", 125, base, 0)
	f.addFailures("0IB", "X", 125, base.Add(time.Minute), 0)
	var want []string
	for _, p := range []string{"0IB", "0IA"} {
		for i := range 125 {
			want = append(want, fmt.Sprintf("%s%015d", p, i+1))
		}
	}
	var got []string
	before := ""
	for page := range 3 {
		ids, more, _ := f.failurePage(before)
		if more != (page < 2) {
			t.Fatal(page, more)
		}
		got = append(got, ids...)
		before = "?flow=X&before=" + ids[len(ids)-1]
	}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	f.addFailures("0IC", "OldName", 1, base.Add(time.Hour), 0)
	ids, more, items := f.failurePage("?flow=oldname")
	if len(ids) != 1 || more {
		t.Fatal(ids)
	}
	entry := map[string]any{"id": "0IC000000000000001", "flow": "OldName", "version": float64(1), "element": "Step", "elementKind": "recordCreates", "code": "CODE", "message": "message 1",
		"source": "api", "recordId": "", "runAs": f.user, "runAsName": "Ada Admin", "interviewGuid": "guid", "emailStatus": "queued", "failedAt": "2030-01-02T04:04:05Z"}
	if first := items[0].(map[string]any); len(first) != len(entry) || fmt.Sprint(first) != fmt.Sprint(entry) {
		t.Fatal(first)
	}
	one := lvRequest(t, f.readFixture, "GET", flowFailuresPath+"/0IC000000000000001", nil, 200).(map[string]any)
	if len(one) != len(entry) || fmt.Sprint(one) != fmt.Sprint(entry) {
		t.Fatal(one)
	}
	for _, q := range []string{"?flow=Nope", "?flow=%00"} {
		if ids, more, _ := f.failurePage(q); len(ids) != 0 || more {
			t.Fatal(q, ids)
		}
	}
	for _, id := range []string{"nope", "%00", "%ff"} {
		code, body := f.do("GET", flowFailuresPath+"?before="+id, "", false)
		wantFailure(t, "unknown before", code, body, 400, "INVALID_INPUT")
	}
}

func TestFlowFailuresAccess(t *testing.T) {
	f := newErrorMailFixture(t)
	other := newErrorMailFixture(t)
	now := time.Now()
	f.addFailures("0IA", "X", 2, now, time.Second)
	other.addFailures("0IZ", "X", 1, now, 0)
	viewer := flowViewUser(f.writeFixture, "failures-view-all", "Failures_View_All", "PermissionsViewAllData")
	for _, x := range [][2]string{{"GET", flowFailuresPath}, {"GET", flowFailuresPath + "/0IA000000000000001"}, {"DELETE", flowFailuresPath + "/0IA000000000000001"}, {"GET", flowErrorEmailPath}, {"PUT", flowErrorEmailPath}} {
		code, body := viewer.do(x[0], x[1], `{"recipients":[]}`, false)
		wantFailure(t, x[0]+" "+x[1], code, body, 403, "INSUFFICIENT_ACCESS")
	}
	for _, id := range []string{"0IZ000000000000001", "nope"} {
		for _, verb := range []string{"GET", "DELETE"} {
			code, body := f.do(verb, flowFailuresPath+"/"+id, "", false)
			wantFailure(t, verb+" "+id, code, body, 404, "NOT_FOUND")
			if !strings.Contains(fmt.Sprint(body), "Log entry not found") {
				t.Fatal(verb, id, body)
			}
		}
	}
	for _, id := range []string{"%00", "%ff"} {
		for _, verb := range []string{"GET", "DELETE"} {
			code, body := f.do(verb, flowFailuresPath+"/"+id, "", false)
			wantFailure(t, verb+" "+id, code, body, 400, "INVALID_FIELD")
		}
	}
	code, body := f.do("GET", flowFailuresPath+"?before=0IZ000000000000001", "", false)
	wantFailure(t, "another tenant's before", code, body, 400, "INVALID_INPUT")
	lvRequest(t, f.readFixture, "DELETE", flowFailuresPath+"/0IA000000000000001", nil, 204)
	lvRequest(t, f.readFixture, "DELETE", flowFailuresPath+"/0IA000000000000001", nil, 404)
	lvRequest(t, f.readFixture, "GET", flowFailuresPath+"/0IA000000000000001", nil, 404)
	if ids, _, _ := f.failurePage(""); !slices.Equal(ids, []string{"0IA000000000000002"}) {
		t.Fatal(ids)
	}
	if ids, _, _ := other.failurePage(""); len(ids) != 1 {
		t.Fatal(ids)
	}
	lvRequest(t, f.readFixture, "POST", flowFailuresPath, nil, 405)
	lvRequest(t, f.readFixture, "POST", flowFailuresPath+"/0IA000000000000002", nil, 405)
	lvRequest(t, f.readFixture, "GET", flowFailuresPath+"/a/b", nil, 404)
}

func TestFlowErrorEmailSetting(t *testing.T) {
	f := newErrorMailFixture(t)
	get := func() []any {
		t.Helper()
		return lvRequest(t, f.readFixture, "GET", flowErrorEmailPath, nil, 200).(map[string]any)["recipients"].([]any)
	}
	put := func(want int, list ...string) any {
		t.Helper()
		return lvRequest(t, f.readFixture, "PUT", flowErrorEmailPath, map[string]any{"recipients": list}, want)
	}
	if got := get(); len(got) != 0 {
		t.Fatal(got)
	}
	out := put(200, "ops@example.com", "OPS@example.com", "team@example.com")
	if got := get(); fmt.Sprint(got) != "[ops@example.com team@example.com]" || fmt.Sprint(out.(map[string]any)["recipients"]) != fmt.Sprint(got) {
		t.Fatal(got, out)
	}
	f.flush(f.failure(time.Now()))
	if got := f.errorMails(); len(got) != 1 || !slices.Equal(got[0].To, []string{"ops@example.com", "team@example.com"}) {
		t.Fatal(got)
	}
	var many []string
	for i := range 21 {
		many = append(many, fmt.Sprintf("a%d@example.com", i))
	}
	put(400, many...)
	for _, bad := range []string{"", "nope", "Ops <ops@example.com>", "a@example.com,b@example.com", "a@example.com\r\nBcc: b@example.com", " a@example.com"} {
		code := put(400, "ok@example.com", bad)
		if got, _ := failure(code); got != "INVALID_INPUT" {
			t.Fatalf("%q: %v", bad, code)
		}
	}
	for body, want := range map[string]string{`{}`: "INVALID_INPUT", `{"recipients":null}`: "INVALID_INPUT", `{"recipients":[null]}`: "INVALID_INPUT",
		`{"recipients":"a@example.com"}`: "JSON_PARSER_ERROR", `{"recipients":[],"more":1}`: "JSON_PARSER_ERROR", `[`: "JSON_PARSER_ERROR"} {
		code, out := f.do("PUT", flowErrorEmailPath, body, false)
		wantFailure(t, body, code, out, 400, want)
	}
	if got := get(); len(got) != 2 {
		t.Fatal("a refused change was saved", got)
	}
	put(200, many[:20]...)
	if got := get(); len(got) != 20 {
		t.Fatal(got)
	}
	put(200, []string{}...)
	if got := get(); len(got) != 0 {
		t.Fatal(got)
	}
	lvRequest(t, f.readFixture, "DELETE", flowErrorEmailPath, nil, 405)
	lvRequest(t, f.readFixture, "GET", flowErrorEmailPath+"/x", nil, 404)
	if strings.Contains(fmt.Sprint(f.statuses()), "no-recipient") {
		t.Fatal(f.statuses())
	}
}
