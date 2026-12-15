package platform

import (
	"fmt"
	"strings"
	"testing"
)

// collectionsCreate posts Rd__c rows through Collections and returns each
// item's success.
func (f rollupHTTP) collectionsCreate(allOrNone bool, rows ...string) []bool {
	f.t.Helper()
	records := make([]string, len(rows))
	for i, row := range rows {
		records[i] = `{"attributes":{"type":"Rd__c"},` + strings.TrimPrefix(row, "{")
	}
	code, out := f.do("POST", "composite/sobjects", fmt.Sprintf(`{"allOrNone":%t,"records":[%s]}`, allOrNone, strings.Join(records, ",")), false)
	list, ok := out.([]any)
	if code != 200 || !ok || len(list) != len(rows) {
		f.t.Fatalf("collections: %d %v", code, out)
	}
	got := make([]bool, len(list))
	for i, item := range list {
		got[i] = item.(map[string]any)["success"] == true
	}
	return got
}

// bulkJob runs one closed ingest job and returns its final job info.
func (f rollupHTTP) bulkJob(job, csv string) map[string]any {
	f.t.Helper()
	id := f.closedIngest(job, csv)
	f.runBulkJob(id)
	return f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
}

func TestRollupPathsWrite(t *testing.T) {
	f := newRollupHTTP(t)
	m := f.master("Paths")
	f.want("new master", m, "0", "0")

	// REST create, update, delete and undelete.
	d1 := f.created("Rd__c", detailJSON(m, "10", "Open"))
	f.want("REST POST", m, "0", "1")
	if code, body := f.do("PATCH", "sobjects/Rd__c/"+d1, `{"Stage__c":"Won"}`, false); code != 204 {
		t.Fatalf("PATCH: %d %v", code, body)
	}
	f.want("REST PATCH", m, "10", "1")
	d2 := f.created("Rd__c", detailJSON(m, "5", "Won"))
	f.want("REST POST Won", m, "15", "2")
	if code, body := f.do("DELETE", "sobjects/Rd__c/"+d2, "", false); code != 204 {
		t.Fatalf("DELETE: %d %v", code, body)
	}
	f.want("REST DELETE", m, "10", "1")
	code, body := f.do("POST", "candidate/recyclebin/undelete", `{"ids":["`+d2+`"]}`, false)
	res, _ := body.(map[string]any)["results"].([]any)
	if code != 200 || len(res) != 1 || res[0].(map[string]any)["success"] != true {
		t.Fatalf("undelete: %d %v", code, body)
	}
	f.want("undelete", m, "15", "2")

	// Collections: all or none stores nothing; otherwise the good rows count.
	bad := fmt.Sprintf(`{"Name":"bad","Master__c":%q,"Bogus__c":1}`, m)
	if got := f.collectionsCreate(true, detailJSON(m, "100", "Won"), bad); got[0] || got[1] {
		t.Fatalf("all or none: %v", got)
	}
	f.want("Collections allOrNone true", m, "15", "2")
	if got := f.collectionsCreate(false, detailJSON(m, "20", "Won"), detailJSON(m, "1", "Open"), bad); !got[0] || !got[1] || got[2] {
		t.Fatalf("partial: %v", got)
	}
	f.want("Collections allOrNone false", m, "35", "4")

	// One Composite request.
	sub := func(ref, row string) string {
		return `{"method":"POST","url":"/services/data/v65.0/sobjects/Rd__c","referenceId":"` + ref + `","body":` + row + `}`
	}
	code, body = f.do("POST", "composite", compositeJSON(sub("c1", detailJSON(m, "3", "Won"))+","+sub("c2", detailJSON(m, "4", "Open"))), false)
	subs, _ := body.(map[string]any)["compositeResponse"].([]any)
	if code != 200 || len(subs) != 2 {
		t.Fatalf("composite: %d %v", code, body)
	}
	for _, s := range subs {
		if s.(map[string]any)["httpStatusCode"] != float64(201) {
			t.Fatalf("composite: %v", body)
		}
	}
	f.want("Composite", m, "38", "6")

	// One Bulk ingest job.
	job := f.bulkJob(`{"object":"Rd__c","operation":"insert"}`, "Name,Master__c,Amount__c,Stage__c\nb1,"+m+",7,Won\nb2,"+m+",2,Open\n")
	if job["state"] != "JobComplete" || job["numberRecordsFailed"] != float64(0) {
		t.Fatalf("bulk job: %v", job)
	}
	f.want("Bulk ingest", m, "45", "8")

	// Review Focus 5: a sum past Number(18,0) refuses the write and keeps
	// every value. 9e17 fits; 9e17 + 9e17 has 19 digits.
	f.addRollup("Big__c", "sum", "Amount__c")
	big := f.master("Overflow")
	f.created("Rd__c", detailJSON(big, "900000000000000000", ""))
	readBig := func() string {
		t.Helper()
		code, body := f.query("SELECT Big__c FROM Rm__c WHERE Id = '" + big + "'")
		list, _ := body.(map[string]any)["records"].([]any)
		if code != 200 || len(list) != 1 {
			t.Fatalf("Big__c: %d %v", code, body)
		}
		return numText(list[0].(map[string]any)["Big__c"])
	}
	if got := readBig(); got != "900000000000000000" {
		t.Fatalf("Big__c %s after the first row", got)
	}
	code, body = f.do("POST", "sobjects/Rd__c", detailJSON(big, "900000000000000000", ""), false)
	wantFailure(t, "overflow", code, body, 400, "NUMBER_OUTSIDE_VALID_RANGE")
	text := strings.ToLower(fmt.Sprint(body))
	for _, raw := range []string{"overflow", "sqlstate", "22003", "numeric", "pq:", "f_"} {
		if strings.Contains(text, raw) {
			t.Fatalf("overflow body carries %q: %v", raw, body)
		}
	}
	if got := readBig(); got != "900000000000000000" {
		t.Fatalf("Big__c %s after the refused row", got)
	}
	f.want("overflow", big, "0", "1")
	code, body = f.query("SELECT Id FROM Rd__c WHERE Master__c = '" + big + "'")
	if list, _ := body.(map[string]any)["records"].([]any); code != 200 || len(list) != 1 {
		t.Fatalf("detail rows after the refused row: %d %v", code, body)
	}
	f.want("other master untouched", m, "45", "8")
}

func TestRollupPathsRefuseWrite(t *testing.T) {
	f := newRollupHTTP(t)
	m := f.master("Refuse")
	f.created("Rd__c", detailJSON(m, "6", "Won"))
	f.want("before", m, "6", "1")
	refused := func(what string, code int, body any) {
		t.Helper()
		wantFailure(t, what, code, body, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
		f.want(what, m, "6", "1")
	}
	code, body := f.do("PATCH", "sobjects/Rm__c/"+m, `{"Total__c":5}`, false)
	refused("REST", code, body)

	code, body = f.do("PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"Rm__c"},"id":"`+m+`","Total__c":5}]}`, false)
	list, _ := body.([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("Collections: %d %v", code, body)
	}
	if item := list[0].(map[string]any); item["success"] != false || itemCode(item) != "INVALID_FIELD_FOR_INSERT_UPDATE" {
		t.Fatalf("Collections: %v", item)
	}
	f.want("Collections", m, "6", "1")

	job := f.bulkJob(`{"object":"Rm__c","operation":"update"}`, "Id,Total__c\n"+m+",5\n")
	if job["state"] != "JobComplete" || job["numberRecordsFailed"] != float64(1) {
		t.Fatalf("bulk job: %v", job)
	}
	failed := f.bulkJSON("GET", "jobs/ingest/"+job["id"].(string)+"/failedResults", "")
	if failed.Code != 200 || !strings.Contains(failed.Body.String(), `"INVALID_FIELD_FOR_INSERT_UPDATE:`) {
		t.Fatalf("bulk failedResults: %d %q", failed.Code, failed.Body.String())
	}
	f.want("Bulk", m, "6", "1")
}
