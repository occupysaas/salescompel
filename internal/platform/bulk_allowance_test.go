package platform

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bulk"
	"salescompel/internal/metadata"
)

const (
	overBatchesBody   = `[{"errorCode":"REQUEST_LIMIT_EXCEEDED","message":"The organization has used up its Bulk API batches for the last 24 hours."}]` + "\n"
	overQueryJobsBody = `[{"errorCode":"REQUEST_LIMIT_EXCEEDED","message":"The organization has used up its Bulk API query jobs for the last 24 hours."}]` + "\n"
	bulkQueryJob      = `{"operation":"query","query":"SELECT Id FROM Account"}`
	bulkIngestJob     = `{"object":"Account","operation":"insert"}`
)

func (f readFixture) bulkMaxima(batches, queryJobs int) {
	f.t.Helper()
	if e := f.s.SetOrgDefaults(context.Background(), f.tenant, metadata.OrgDefaults{DailyBulkBatches: batches, DailyBulkQueryJobs: queryJobs}); e != nil {
		f.t.Fatal(e)
	}
}

// limit compares one key of /limits.
func (f readFixture) limit(key string, max, remaining float64) {
	f.t.Helper()
	got := decodeAny(f.t, f.bearer(apiBase+"limits").Body.Bytes()).(map[string]any)[key].(map[string]any)
	if got["Max"] != max || got["Remaining"] != remaining {
		f.t.Fatalf("%s: %v, want Max %v Remaining %v", key, got, max, remaining)
	}
}

func (f readFixture) bulkJobs() (n int) {
	f.t.Helper()
	f.sqlScan(&n, "SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1", f.tenant)
	return n
}

func (f readFixture) refused(what string, w *httptest.ResponseRecorder, body string, jobs int) {
	f.t.Helper()
	if w.Code != 403 || w.Body.String() != body || w.Header().Get("Sforce-Limit-Info") == "" {
		f.t.Fatalf("%s: %d %q %s", what, w.Code, w.Header().Get("Sforce-Limit-Info"), w.Body)
	}
	if n := f.bulkJobs(); n != jobs {
		f.t.Fatalf("%s: %d jobs stored, want %d", what, n, jobs)
	}
}

// laterBulk moves the Bulk clock past the 24-hour window.
func (f readFixture) laterBulk() {
	svc := f.s.Bulk()
	svc.Clock = func() time.Time { return time.Now().Add(bulk.UsageWindow + time.Second) }
	f.t.Cleanup(func() { svc.Clock = nil })
}

func TestBulkQueryJobAllowance(t *testing.T) {
	f, other := newReadFixture(t), newReadFixture(t)
	f.limit("DailyBulkV2QueryJobs", 10000, 10000)
	f.bulkMaxima(0, 2)
	f.limit("DailyBulkV2QueryJobs", 2, 2)
	first := f.bulkMap(f.bulkJSON("POST", "jobs/query", bulkQueryJob), 200)["id"].(string)
	f.bulkMap(f.bulkJSON("POST", "jobs/query", bulkQueryJob), 200)
	f.limit("DailyBulkV2QueryJobs", 2, 0)
	f.refused("third query job", f.bulkJSON("POST", "jobs/query", bulkQueryJob), overQueryJobsBody, 2)
	f.limit("DailyBulkV2QueryJobs", 2, 0)
	// A job that would be refused anyway keeps its own error.
	if w := f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Nope__c FROM Account"}`); w.Code != 400 {
		t.Fatalf("invalid job: %d %s", w.Code, w.Body)
	}
	// Ingest jobs and other tenants have allowances of their own.
	f.newIngest("")
	other.bulkMap(other.bulkJSON("POST", "jobs/query", bulkQueryJob), 200)

	// An accepted job still runs.
	ctx, svc := context.Background(), f.s.Bulk()
	p := Principal{Tenant: f.tenant, User: f.user}
	j, e := svc.Get(ctx, p, bulk.KindQuery, first)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.ProcessQuery(ctx, &j, nil); e != nil {
		t.Fatal(e)
	}
	if j, e = svc.Get(ctx, p, bulk.KindQuery, first); e != nil || j.State != bulk.StateJobComplete {
		t.Fatalf("accepted job: %s %v", j.State, e)
	}

	f.laterBulk()
	f.bulkMap(f.bulkJSON("POST", "jobs/query", bulkQueryJob), 200)
	f.limit("DailyBulkV2QueryJobs", 2, 1)
}

func TestBulkBatchAllowance(t *testing.T) {
	f, other := newReadFixture(t), newReadFixture(t)
	f.limit("DailyBulkApiBatches", 15000, 15000)
	f.bulkMaxima(1, 0)
	f.limit("DailyBulkApiBatches", 1, 1)
	open := f.newIngest("") // an open job has used nothing yet
	f.closedIngest("", "Name\nP48 batch\n")
	f.limit("DailyBulkApiBatches", 1, 0)
	f.refused("JSON create", f.bulkJSON("POST", "jobs/ingest", bulkIngestJob), overBatchesBody, 2)
	multipart := "------B\r\nContent-Disposition: form-data; name=\"job\"\r\nContent-Type: application/json\r\n\r\n" + bulkIngestJob +
		"\r\n------B\r\nContent-Disposition: form-data; name=\"content\"; filename=\"content\"\r\nContent-Type: text/csv\r\n\r\nName\nP48 part\n\r\n------B--\r\n"
	f.refused("multipart create", f.bulkReq("POST", "jobs/ingest", "multipart/form-data; boundary=----B", strings.NewReader(multipart)), overBatchesBody, 2)
	// The job accepted before takes its upload and closes (a known overshoot).
	if w := f.bulkReq("PUT", "jobs/ingest/"+open+"/batches", "text/csv", strings.NewReader("Name\nP48 open\n")); w.Code != 201 {
		t.Fatalf("upload to the open job: %d %s", w.Code, w.Body)
	}
	f.bulkMap(f.bulkJSON("PATCH", "jobs/ingest/"+open, `{"state":"UploadComplete"}`), 200)
	f.limit("DailyBulkApiBatches", 1, 0)
	// Query jobs and other tenants have allowances of their own.
	f.bulkMap(f.bulkJSON("POST", "jobs/query", bulkQueryJob), 200)
	other.newIngest("")

	f.laterBulk()
	f.newIngest("")
	f.limit("DailyBulkApiBatches", 1, 1)
}

// A job whose allowance cannot be read is not accepted.
func TestBulkAllowanceUnreadable(t *testing.T) {
	f := newReadFixture(t)
	svc := f.s.Bulk()
	svc.Clock = func() time.Time { return time.Date(300000, 1, 1, 0, 0, 0, 0, time.UTC) } // past PostgreSQL's range
	t.Cleanup(func() { svc.Clock = nil })
	for path, body := range map[string]string{"jobs/query": bulkQueryJob, "jobs/ingest": bulkIngestJob} {
		if w := f.bulkJSON("POST", path, body); w.Code != 503 || !strings.Contains(w.Body.String(), `"SERVER_UNAVAILABLE"`) || f.bulkJobs() != 0 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := f.bearer(apiBase + "limits"); w.Code != 503 {
		t.Fatalf("limits: %d %s", w.Code, w.Body)
	}
	// Nor is one whose tenant transaction does not even start.
	svc.Clock = nil
	ctx, cancel := context.WithCancel(context.Background())
	p := Principal{Tenant: f.tenant, User: f.user}
	full := *svc
	full.Records = cancelAfterValidation{svc.Records, cancel}
	_, e := full.Create(ctx, p, bulk.JobSpec{Kind: bulk.KindIngest, Object: "Account", Operation: "insert"})
	var refusal *bulk.Error
	if !errors.As(e, &refusal) || refusal.Status != 503 || f.bulkJobs() != 0 {
		t.Fatalf("no transaction: %v", e)
	}
}

// cancelAfterValidation ends the request's context once the job's object is
// described, which is the last thing validation reads for an insert.
type cancelAfterValidation struct {
	bulk.Records
	cancel context.CancelFunc
}

func (r cancelAfterValidation) Describe(ctx context.Context, p Principal, object string) (metadata.Object, error) {
	o, e := r.Records.Describe(ctx, p, object)
	r.cancel()
	return o, e
}

// The web app's client is exempt from the API allowance only (D48-25).
func TestBulkAllowanceHoldsWebClient(t *testing.T) {
	s, g, n := tokenFixture(t)
	g.ClientID = WebClientID
	f := readFixture{t: t, s: s, h: NewHandler(s, ""), tenant: g.User.Tenant, user: g.User.ID, token: issueTest(t, s, g, n).Access}
	f.bulkMaxima(0, 1)
	f.bulkMap(f.bulkJSON("POST", "jobs/query", bulkQueryJob), 200)
	if w := f.bulkJSON("POST", "jobs/query", bulkQueryJob); w.Code != 403 || w.Body.String() != overQueryJobsBody {
		t.Fatalf("second job: %d %s", w.Code, w.Body)
	}
}

// SetOrgDefaults takes metadata.DefaultLimit for the two Bulk maxima only,
// and writes no value of the tenant's own for it.
func TestSetOrgDefaultsBulkReset(t *testing.T) {
	f := newReadFixture(t)
	ctx := context.Background()
	read := func() (s string) {
		f.sqlScan(&s, "SELECT concat_ws(' ',daily_api_requests,coalesce(daily_bulk_batches::text,'none'),coalesce(daily_bulk_query_jobs::text,'none')) FROM sc_catalog.settings WHERE tenant_id=$1", f.tenant)
		return s
	}
	if e := f.s.SetOrgDefaults(ctx, f.tenant, metadata.OrgDefaults{DailyAPIRequests: 7, DailyBulkBatches: 20, DailyBulkQueryJobs: 30}); e != nil || read() != "7 20 30" {
		t.Fatal(e, read())
	}
	for _, bad := range []metadata.OrgDefaults{{DailyAPIRequests: metadata.DefaultLimit}, {DailyBulkBatches: -2}, {DailyBulkQueryJobs: -2}} {
		if e := f.s.SetOrgDefaults(ctx, f.tenant, bad); e == nil || read() != "7 20 30" {
			t.Fatalf("%+v: %v %s", bad, e, read())
		}
	}
	if e := f.s.SetOrgDefaults(ctx, f.tenant, metadata.OrgDefaults{DailyBulkBatches: metadata.DefaultLimit, DailyBulkQueryJobs: metadata.DefaultLimit}); e != nil || read() != "7 none none" {
		t.Fatal(e, read())
	}
}
